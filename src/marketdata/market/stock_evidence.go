package market

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/atomicfile"

	"golang.org/x/sync/singleflight"
)

const (
	cninfoStockDirectory = "https://www.cninfo.com.cn/new/data/szse_stock.json"
	cninfoDisclosureAPI  = "https://www.cninfo.com.cn/new/hisAnnouncement/query"
	cninfoPDFHost        = "https://static.cninfo.com.cn/"
	eastmoneyPDFHost     = "https://pdf.dfcfw.com/"
	cninfoPeriodic       = "category_ndbg_szsh;category_bndbg_szsh;category_yjdbg_szsh;category_sjdbg_szsh;"
)

var (
	cninfoPDFPath = regexp.MustCompile(`^finalpage/(\d{4}-\d{2}-\d{2}/[0-9]{6,20}\.[pP][dD][fF])$`)
	noticeID      = regexp.MustCompile(`^AN[0-9]{8,30}$`)
	researchID    = regexp.MustCompile(`^AP[0-9]{8,30}$`)
)

type StockEvidenceDocument struct {
	DocumentID string `json:"document_id,omitempty"`
	Title      string `json:"title"`
	Date       string `json:"published_date"`
	Source     string `json:"source"`
	URL        string `json:"url"`
	MatchedIn  string `json:"matched_in,omitempty"`
	ReadPage   int    `json:"read_page,omitempty"`
}

type StockEvidencePage struct {
	Documents []StockEvidenceDocument
	Total     int
	More      bool
}

type CNINFOStock struct {
	Code  string `json:"code"`
	OrgID string `json:"orgId"`
}

const cninfoStockDirectoryTTL = 24 * time.Hour

type cninfoDirectoryDisk struct {
	FetchedAt time.Time              `json:"fetched_at"`
	Stocks    map[string]CNINFOStock `json:"stocks"`
}

type cninfoDirectoryCache struct {
	mu                  sync.RWMutex
	stocks              map[string]CNINFOStock
	expires             time.Time
	refresh             singleflight.Group
	readPath, writePath string
}

var cninfoDirectory cninfoDirectoryCache

// ConfigureCNINFODirectoryCache enables the shared 24-hour directory disk cache.
func ConfigureCNINFODirectoryCache(path string) {
	cninfoDirectory.configure(path, true)
}

// ImportArchivedCNINFODirectory reads a directory alongside a read-only archive.
// Online refreshes stay in memory; neither the file nor its directory is written.
func ImportArchivedCNINFODirectory(path string) {
	cninfoDirectory.configure(path, false)
}

func (c *cninfoDirectoryCache) configure(path string, writable bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.readPath, c.writePath = strings.TrimSpace(path), ""
	if writable {
		c.writePath = c.readPath
	}
	c.stocks, c.expires = nil, time.Time{}
}

// ResolveCNINFOStock reuses the exchange-code-to-issuer-id directory used by
// the local cninfo_announcements provider. Guessed organization IDs can
// produce false empty responses, so unresolved identities are errors.
func ResolveCNINFOStock(ctx context.Context, client *http.Client, code string) (CNINFOStock, error) {
	code, err := DisclosureCode(code)
	if err != nil {
		return CNINFOStock{}, err
	}
	var stocks map[string]CNINFOStock
	if client == nil {
		stocks, err = cninfoDirectory.read(ctx, time.Now, func(ctx context.Context) (map[string]CNINFOStock, error) {
			return fetchCNINFODirectory(ctx, nil)
		})
	} else {
		stocks, err = fetchCNINFODirectory(ctx, client)
	}
	if err != nil {
		return CNINFOStock{}, fmt.Errorf("巨潮证券目录：%w", err)
	}
	if item, ok := stocks[code[2:]]; ok {
		return item, nil
	}
	return CNINFOStock{}, fmt.Errorf("巨潮证券目录未确认 %s", code)
}

func (c *cninfoDirectoryCache) read(ctx context.Context, now func() time.Time,
	fetch func(context.Context) (map[string]CNINFOStock, error)) (map[string]CNINFOStock, error) {
	cached := func() map[string]CNINFOStock {
		c.mu.Lock()
		defer c.mu.Unlock()
		at := now()
		if at.Before(c.expires) {
			return c.stocks
		}
		if c.readPath != "" {
			raw, err := os.ReadFile(c.readPath)
			var disk cninfoDirectoryDisk
			if err == nil && json.Unmarshal(raw, &disk) == nil && len(disk.Stocks) > 0 &&
				!disk.FetchedAt.After(at) && at.Before(disk.FetchedAt.Add(cninfoStockDirectoryTTL)) {
				for code, stock := range disk.Stocks {
					if _, err := DisclosureCode(code); err != nil || stock.Code != code || strings.TrimSpace(stock.OrgID) == "" {
						return nil
					}
				}
				c.stocks, c.expires = disk.Stocks, disk.FetchedAt.Add(cninfoStockDirectoryTTL)
				return c.stocks
			}
		}
		return nil
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if stocks := cached(); stocks != nil {
		return stocks, nil
	}
	result := c.refresh.DoChan("directory", func() (any, error) {
		if stocks := cached(); stocks != nil {
			return stocks, nil
		}
		// The shared download has its own timeout; one caller's cancellation
		// must not cancel the download for other callers.
		stocks, err := fetch(context.WithoutCancel(ctx))
		if err != nil {
			return nil, err
		}
		c.mu.Lock()
		at := now()
		c.stocks, c.expires = stocks, at.Add(cninfoStockDirectoryTTL)
		if c.writePath != "" {
			if raw, err := json.Marshal(cninfoDirectoryDisk{FetchedAt: at, Stocks: stocks}); err == nil {
				// A cache write failure must not hide a valid online directory.
				_ = atomicfile.Write(c.writePath, bytes.NewReader(raw), 0o600)
			}
		}
		c.mu.Unlock()
		return stocks, nil
	})
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case reply := <-result:
		if reply.Err != nil {
			return nil, reply.Err
		}
		return reply.Val.(map[string]CNINFOStock), nil
	}
}

func fetchCNINFODirectory(ctx context.Context, client *http.Client) (map[string]CNINFOStock, error) {
	var directory struct {
		Stocks []CNINFOStock `json:"stockList"`
	}
	data, err := stockPublicResponse(ctx, client, http.MethodGet, cninfoStockDirectory, "", 4<<20)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &directory); err != nil {
		return nil, err
	}
	stocks := make(map[string]CNINFOStock, len(directory.Stocks))
	for _, item := range directory.Stocks {
		if item.Code != "" && strings.TrimSpace(item.OrgID) != "" {
			if _, exists := stocks[item.Code]; !exists {
				stocks[item.Code] = item
			}
		}
	}
	if len(stocks) == 0 {
		return nil, fmt.Errorf("返回的证券目录为空")
	}
	return stocks, nil
}

func ReadCNINFOStockNotices(ctx context.Context, client *http.Client, code, startDate, endDate string) (StockEvidencePage, error) {
	stock, err := ResolveCNINFOStock(ctx, client, code)
	if err != nil {
		return StockEvidencePage{}, err
	}
	return ReadCNINFOStockEvidence(ctx, client, stock, startDate, endDate, "", false)
}

// ReadCNINFOStockEvidence requests the first page of announcements for the
// resolved issuer and verifies the returned stock code and publication date.
func ReadCNINFOStockEvidence(ctx context.Context, client *http.Client, stock CNINFOStock, startDate, endDate, keyword string, periodicOnly bool) (StockEvidencePage, error) {
	query := url.Values{
		"stock": {stock.Code + "," + stock.OrgID}, "tabName": {"fulltext"}, "pageSize": {"30"},
		"pageNum": {"1"}, "column": {""}, "plate": {""}, "seDate": {startDate + "~" + endDate},
		"searchkey": {keyword}, "secid": {""}, "sortName": {"time"}, "sortType": {"desc"},
		"category": {""}, "isHLtitle": {"true"},
	}
	if periodicOnly {
		query.Set("category", cninfoPeriodic)
	}
	data, err := stockPublicResponse(ctx, client, http.MethodPost, cninfoDisclosureAPI, query.Encode(), 2<<20)
	if err != nil {
		return StockEvidencePage{}, fmt.Errorf("巨潮公告查询：%w", err)
	}
	var raw struct {
		Total *int `json:"totalAnnouncement"`
		More  bool `json:"hasMore"`
		Rows  []struct {
			Code string `json:"secCode"`
			ID   string `json:"announcementId"`
			Name string `json:"announcementTitle"`
			Time int64  `json:"announcementTime"`
			File string `json:"adjunctUrl"`
		} `json:"announcements"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return StockEvidencePage{}, fmt.Errorf("巨潮公告：%w", err)
	}
	if raw.Total == nil || *raw.Total < len(raw.Rows) || *raw.Total > 0 && len(raw.Rows) == 0 {
		return StockEvidencePage{}, fmt.Errorf("巨潮公告未返回有效结果数")
	}
	page := StockEvidencePage{Documents: []StockEvidenceDocument{}, Total: *raw.Total, More: raw.More || *raw.Total > len(raw.Rows)}
	for _, item := range raw.Rows {
		if item.Code != stock.Code || item.Time <= 0 {
			return StockEvidencePage{}, fmt.Errorf("巨潮公告返回了未确认证券或披露日期的记录")
		}
		date := time.UnixMilli(item.Time).In(TradingLocation).Format(time.DateOnly)
		if date < startDate || date > endDate {
			return StockEvidencePage{}, fmt.Errorf("巨潮公告返回范围之外的披露日期")
		}
		title := html.UnescapeString(strings.NewReplacer("<em>", "", "</em>", "").Replace(item.Name))
		if title = strings.TrimSpace(title); title == "" {
			continue
		}
		doc := StockEvidenceDocument{Title: title, Date: date, Source: "巨潮资讯"}
		if match := cninfoPDFPath.FindStringSubmatch(item.File); match != nil {
			doc.DocumentID, doc.URL = "cninfo:"+match[1], cninfoPDFHost+item.File
		} else if _, err := strconv.ParseUint(item.ID, 10, 64); err == nil {
			doc.URL = "https://www.cninfo.com.cn/new/disclosure/detail?annoId=" + item.ID
		}
		page.Documents = append(page.Documents, doc)
	}
	return page, nil
}

func EastmoneyStockDocumentID(id string) string {
	if noticeID.MatchString(id) || researchID.MatchString(id) {
		return "eastmoney:" + id
	}
	return ""
}

func stockEvidencePDFURL(id string) (string, error) {
	provider, value, _ := strings.Cut(id, ":")
	switch provider {
	case "cninfo":
		if cninfoPDFPath.MatchString("finalpage/" + value) {
			if _, err := time.Parse(time.DateOnly, value[:10]); err == nil {
				return cninfoPDFHost + "finalpage/" + value, nil
			}
		}
	case "eastmoney":
		if noticeID.MatchString(value) {
			return eastmoneyPDFHost + "pdf/H2_" + value + "_1.pdf", nil
		}
		if researchID.MatchString(value) {
			return eastmoneyPDFHost + "pdf/H3_" + value + "_1.pdf", nil
		}
	}
	return "", fmt.Errorf("document_id 须使用搜索结果返回的公告或研报标识")
}

// ReadStockEvidencePages reads an allowlisted PDF into memory and extracts
// UTF-8 text with pdftotext. A zero last page requests the full text for search.
func ReadStockEvidencePages(ctx context.Context, client *http.Client, id string, first, last int) ([]string, string, error) {
	address, err := stockEvidencePDFURL(id)
	if err != nil {
		return nil, "", err
	}
	if first < 1 || first > 2000 || last != 0 && (last < first || last-first > 5) {
		return nil, address, fmt.Errorf("每次读取原文最多 6 页")
	}
	path, err := exec.LookPath("pdftotext")
	if err != nil {
		return nil, address, fmt.Errorf("未找到 pdftotext，无法读取 PDF；可打开原文链接")
	}
	ctx, cancel := context.WithTimeout(ctx, 22*time.Second)
	defer cancel()
	pdf, err := stockPublicResponse(ctx, client, http.MethodGet, address, "", 16<<20)
	if err != nil {
		return nil, address, err
	}
	if !bytes.HasPrefix(pdf, []byte("%PDF-")) {
		return nil, address, fmt.Errorf("来源未返回有效 PDF")
	}
	args := []string{"-q", "-enc", "UTF-8", "-f", strconv.Itoa(first)}
	if last != 0 {
		args = append(args, "-l", strconv.Itoa(last))
	}
	cmd := exec.CommandContext(ctx, path, append(args, "-", "-")...)
	cmd.Stdin = bytes.NewReader(pdf)
	var output stockTextBuffer
	cmd.Stdout = &output
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, address, ctx.Err()
		}
		return nil, address, fmt.Errorf("PDF 文本提取失败")
	}
	pages := strings.Split(strings.TrimSuffix(output.String(), "\f"), "\f")
	for i := range pages {
		pages[i] = strings.TrimSpace(pages[i])
	}
	return pages, address, nil
}

type stockTextBuffer struct{ bytes.Buffer }

func (b *stockTextBuffer) Write(p []byte) (int, error) {
	if b.Len()+len(p) > 2<<20 {
		return 0, fmt.Errorf("PDF 文本超过 2 MiB")
	}
	return b.Buffer.Write(p)
}

func stockPublicResponse(ctx context.Context, client *http.Client, method, address, form string, limit int64) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 18*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, address, strings.NewReader(form))
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", omUA)
	req.Header.Set("Referer", "https://www.cninfo.com.cn/new/disclosure")
	if req.URL.Hostname() == "pdf.dfcfw.com" {
		req.Header.Set("Referer", "https://data.eastmoney.com/report/")
	}
	if method == http.MethodPost {
		req.Header.Set("Origin", "https://www.cninfo.com.cn")
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if client == nil {
		base := *marketSourceClient.GetClient()
		base.Timeout = 0
		client = &base
	}
	safeClient := *client
	safeClient.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if len(via) >= 3 || next.URL.Scheme != "https" || next.URL.Host != req.URL.Host {
			return http.ErrUseLastResponse
		}
		return nil
	}
	resp, err := safeClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: HTTP %d", req.URL.Hostname(), resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > limit {
		return nil, fmt.Errorf("%s: 响应超过 %d 字节", req.URL.Hostname(), limit)
	}
	return bytes.TrimPrefix(body, []byte{0xef, 0xbb, 0xbf}), nil
}

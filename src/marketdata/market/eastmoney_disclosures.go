package market

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
)

const DefaultResearchDays = 7

const eastmoneyNoticesURL = "https://np-anotice-stock.eastmoney.com/api/security/ann"
const eastmoneyReportsURL = "https://reportapi.eastmoney.com/report/list2"

type DisclosurePage struct {
	OutsideWindow int
	Rows          []map[string]any
	Total         int
	Endpoint      string
	FetchedAt     time.Time
}

type ResearchWindow struct {
	StartDate string
	EndDate   string
}

// NewResearchWindow builds an inclusive range of Shanghai calendar dates.
func NewResearchWindow(now time.Time, endDate string, days int) (ResearchWindow, error) {
	today := now.In(TradingLocation).Format(time.DateOnly)
	if endDate == "" {
		endDate = today
	}
	end, err := time.Parse(time.DateOnly, endDate)
	if err != nil || end.Format(time.DateOnly) != endDate || endDate > today {
		return ResearchWindow{}, fmt.Errorf("end_date 须为不晚于上海今天的 YYYY-MM-DD 日期")
	}
	if days < 1 || days > 365 {
		return ResearchWindow{}, fmt.Errorf("days 须在 1 至 365 之间")
	}
	return ResearchWindow{StartDate: end.AddDate(0, 0, 1-days).Format(time.DateOnly), EndDate: endDate}, nil
}

// DisclosureCode maps a security identity to the six-digit key Eastmoney accepts.
// These endpoints cannot disambiguate an exchange-qualified index from a stock
// that shares its number, so only accept identities matching the stock code segments.
func DisclosureCode(raw string) (string, error) {
	code, ok := contract.NormalizeCode(raw)
	if ok {
		inferred, _ := contract.NormalizeCode(code[2:])
		if code == inferred {
			return code, nil
		}
	}
	return "", fmt.Errorf("请输入可由东财六位代码唯一识别的沪深北证券代码")
}

func ReadStockNotices(ctx context.Context, client *http.Client, rawCodes []string, page, size int) (DisclosurePage, error) {
	codes := make([]string, 0, len(rawCodes))
	for _, raw := range rawCodes {
		code, err := DisclosureCode(raw)
		if err != nil {
			return DisclosurePage{}, err
		}
		codes = append(codes, code[2:])
	}
	if len(codes) == 0 {
		return DisclosurePage{}, fmt.Errorf("缺少公告查询证券代码")
	}
	u := eastmoneyNoticesURL + "?" + url.Values{
		"page_size": {strconv.Itoa(size)}, "page_index": {strconv.Itoa(page)},
		"ann_type": {"SHA,CYB,SZA,BJA,INV"}, "client_source": {"web"}, "f_node": {"0"},
		"stock_list": {strings.Join(codes, ",")},
	}.Encode()
	var response struct {
		Success int `json:"success"`
		Data    struct {
			Rows  []map[string]any `json:"list"`
			Total *int             `json:"total_hits"`
			Page  int              `json:"page_index"`
		} `json:"data"`
	}
	at, err := fetchDisclosure(ctx, client, http.MethodGet, u, "https://data.eastmoney.com/notices/hsa/5.html", nil, &response)
	if err != nil {
		return DisclosurePage{}, err
	}
	if response.Success != 1 || response.Data.Page != page {
		return DisclosurePage{}, fmt.Errorf("东财公告响应未确认所请求的页")
	}
	return checkedDisclosurePage(response.Data.Rows, response.Data.Total, page, size, at, eastmoneyNoticesURL)
}

func ReadStockResearchReports(ctx context.Context, client *http.Client, rawCode string, window ResearchWindow, page, size int) (DisclosurePage, error) {
	code, err := DisclosureCode(rawCode)
	if err != nil {
		return DisclosurePage{}, err
	}
	body, err := json.Marshal(map[string]any{
		"beginTime": window.StartDate, "endTime": window.EndDate,
		"industryCode": "*", "code": code[2:], "pageSize": size,
		"pageNo": page, "p": page, "pageNum": page, "pageNumber": page,
	})
	if err != nil {
		return DisclosurePage{}, err
	}
	var response struct {
		Rows  []map[string]any `json:"data"`
		Total *int             `json:"hits"`
		Page  int              `json:"pageNo"`
	}
	at, err := fetchDisclosure(ctx, client, http.MethodPost, eastmoneyReportsURL, "https://data.eastmoney.com/report/stock.jshtml", body, &response)
	if err != nil {
		return DisclosurePage{}, err
	}
	if response.Page != page {
		return DisclosurePage{}, fmt.Errorf("东财研报响应未确认所请求的页")
	}
	result, err := checkedDisclosurePage(response.Rows, response.Total, page, size, at, eastmoneyReportsURL)
	if err != nil {
		return DisclosurePage{}, err
	}
	return filterResearchWindow(result, window), nil
}

func filterResearchWindow(page DisclosurePage, window ResearchWindow) DisclosurePage {
	rows := page.Rows[:0]
	for _, item := range page.Rows {
		raw, _ := item["publishDate"].(string)
		date, _, ok := DisclosurePublicationDate(raw, page.FetchedAt)
		if !ok || date < window.StartDate || date > window.EndDate {
			page.OutsideWindow++
			continue
		}
		rows = append(rows, item)
	}
	page.Rows = rows
	return page
}

// DisclosurePublicationDate preserves day precision because both endpoints
// use a display date. A midnight value does not establish a release time.
func DisclosurePublicationDate(raw string, fetchedAt time.Time) (string, contract.AsOfReason, bool) {
	date, reason, ok := contract.NormalizeAsOfDetail(raw, "", fetchedAt.Format(contract.AsOfDateTimeLayout))
	if !ok {
		return "", reason, false
	}
	return date[:len(contract.AsOfDateLayout)], "", true
}

// DisclosureDetailURL maps IDs to the corresponding Eastmoney detail page.
// An unfamiliar ID remains visible as evidence, without creating a link for it.
func DisclosureDetailURL(code, id string, research bool) string {
	prefix := "AN"
	if research {
		prefix = "AP"
	}
	if !strings.HasPrefix(id, prefix) || len(id) <= len(prefix) || len(id) > 32 {
		return ""
	}
	for _, ch := range id[len(prefix):] {
		if ch < '0' || ch > '9' {
			return ""
		}
	}
	if research {
		return "https://data.eastmoney.com/report/zw_stock.jshtml?infocode=" + id
	}
	canonical, err := DisclosureCode(code)
	if err != nil {
		return ""
	}
	return "https://data.eastmoney.com/notices/detail/" + canonical[2:] + "/" + id + ".html"
}

func checkedDisclosurePage(rows []map[string]any, total *int, page, size int, at time.Time, endpoint string) (DisclosurePage, error) {
	if rows == nil || total == nil || *total < 0 || len(rows) > size {
		return DisclosurePage{}, fmt.Errorf("东财响应缺失列表或有效总数")
	}
	want := min(size, max(0, *total-(page-1)*size))
	if len(rows) != want {
		return DisclosurePage{}, fmt.Errorf("东财响应行数 %d 与本页应有 %d 条不一致", len(rows), want)
	}
	return DisclosurePage{Rows: rows, Total: *total, FetchedAt: at, Endpoint: endpoint}, nil
}

func fetchDisclosure(ctx context.Context, client *http.Client, method, endpoint, referer string, body []byte, response any) (time.Time, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(body))
	if err != nil {
		return time.Time{}, err
	}
	req.Header.Set("Referer", referer)
	req.Header.Set("User-Agent", omUA)
	req.Header.Set("Accept", "application/json, text/plain, */*")
	if method == http.MethodPost {
		req.Header.Set("Origin", "https://data.eastmoney.com")
		req.Header.Set("Content-Type", "application/json")
	}
	if client == nil {
		client = MarketSourceClient().GetClient()
	}
	resp, err := client.Do(req)
	if err != nil {
		return time.Time{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return time.Time{}, fmt.Errorf("%s: HTTP %d", req.URL.Host, resp.StatusCode)
	}
	const maxBody = 4 << 20
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return time.Time{}, err
	}
	if len(raw) > maxBody {
		return time.Time{}, fmt.Errorf("%s: 响应超过 %d 字节", req.URL.Host, maxBody)
	}
	at := time.Now().In(TradingLocation)
	if err := json.Unmarshal(bytes.TrimPrefix(raw, []byte{0xef, 0xbb, 0xbf}), response); err != nil {
		return time.Time{}, fmt.Errorf("%s: 解析响应：%w", req.URL.Host, err)
	}
	return at, nil
}

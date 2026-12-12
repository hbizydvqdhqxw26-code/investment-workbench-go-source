package margin

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"

	"github.com/tidwall/gjson"
)

type Getter = market.JSONGetter

// margin_trading in a-stock-data-pro (L4 capital.py): RPTA_WEB_RZRQ_GGMX.
// 2026-11-24 实测按单日 DATE 过滤约 4,492 条（含 ETF），过滤 A 股后约 3,600+ 只，pageSize=500 需 9 页串行。
type eastmoneyProvider struct {
	get   Getter
	clock resolve.Clock
}

func (eastmoneyProvider) Name() string { return SourceEastmoney }

func (eastmoneyProvider) Supports(req resolve.Request) (resolve.Capability, bool) {
	return resolve.Capability{Priority: 1, Timeout: 45 * time.Second, Pace: time.Second, OfflineCache: true},
		req.Key.Subject == "" && req.Age >= 0 && req.Age <= 250
}

type rawPage struct {
	key  string
	body []byte
}

func (p eastmoneyProvider) Fetch(ctx context.Context, req resolve.Request) (DailySnapshot, resolve.Meta, error) {
	ctx, fetched := resolve.WithFetchRecord(ctx)
	raw := sources.Cache()
	raw.Now = p.clock.Now
	settled := req.Settlement == resolve.Settled

	snap, fresh, fromCache, err := p.fetchOnce(ctx, raw, req, settled)
	if err != nil && settled && fromCache && !resolve.Offline(ctx) {
		snap, fresh, _, err = p.fetchOnce(resolve.WithForceRefresh(ctx), raw, req, settled)
	}
	if err != nil {
		return snap, resolve.Meta{}, err
	}
	if settled && Spec().Validate(req, snap).Complete {
		for _, pg := range fresh {
			_ = raw.Keep(ctx, p.Name(), req.Key.Date, pg.key, pg.body)
		}
	}
	return snap, resolve.Meta{Provider: p.Name(), FetchedAt: fetched.Latest()}, nil
}

func (p eastmoneyProvider) fetchOnce(ctx context.Context, raw resolve.RawCache, req resolve.Request, settled bool) (DailySnapshot, []rawPage, bool, error) {
	clk := p.clock.ForContext(ctx)
	snap := DailySnapshot{
		Date:          req.Key.Date,
		AvailableDate: AvailableDateFor(req.Key.Date, clk),
		Rows:          []Row{},
		Provider:      p.Name(),
	}
	const pageSize = 500
	q := url.Values{
		"reportName":  {"RPTA_WEB_RZRQ_GGMX"},
		"columns":     {"SCODE,SECNAME,DATE,RZYE,RZJME,RZMRE,RZCHE"},
		"filter":      {fmt.Sprintf("(DATE='%s')", req.Key.Date)},
		"sortColumns": {"SCODE"},
		"sortTypes":   {"1"},
		"pageSize":    {strconv.Itoa(pageSize)},
	}

	expectedPages := 1
	expectedCount := 0
	totalRawRows := 0
	seenRawKeys := map[string]bool{}
	seenPageHashes := map[string]bool{}
	seenCodes := map[string]bool{}
	var fresh []rawPage
	anyFromCache := false

	for page := 1; page <= min(expectedPages, 15); page++ {
		if err := ctx.Err(); err != nil {
			return snap, nil, anyFromCache, err
		}
		q.Set("pageNumber", strconv.Itoa(page))
		endpoint := "https://datacenter-web.eastmoney.com/api/data/v1/get?" + q.Encode()
		body, fromCache, err := raw.GetVerified(ctx, p.Name(), req.Key.Date, endpoint, settled, func(ctx context.Context) ([]byte, error) {
			return p.get(ctx, endpoint, "https://data.eastmoney.com/rzrq/")
		})
		if err != nil {
			return snap, nil, anyFromCache, err
		}
		if fromCache {
			anyFromCache = true
		} else {
			fresh = append(fresh, rawPage{key: endpoint, body: body})
		}

		parsed, err := parseMarginPage(body, req.Key.Date, pageSize)
		if err != nil {
			return snap, nil, anyFromCache, err
		}
		if page == 1 {
			expectedPages = parsed.totalPages
			expectedCount = parsed.totalCount
		} else {
			if parsed.totalPages != expectedPages || parsed.totalCount != expectedCount {
				return snap, nil, anyFromCache, fmt.Errorf("eastmoney-margin pagination shifted at page %d", page)
			}
		}
		if parsed.rawCount == 0 {
			return snap, nil, anyFromCache, fmt.Errorf("eastmoney-margin empty page %d", page)
		}
		if page < expectedPages && parsed.rawCount < pageSize {
			return snap, nil, anyFromCache, fmt.Errorf("eastmoney-margin short page %d: got %d < %d", page, parsed.rawCount, pageSize)
		}
		if seenPageHashes[parsed.pageHash] {
			return snap, nil, anyFromCache, fmt.Errorf("eastmoney-margin duplicate page payload at page %d", page)
		}
		seenPageHashes[parsed.pageHash] = true

		for _, rk := range parsed.rawKeys {
			if seenRawKeys[rk] {
				return snap, nil, anyFromCache, fmt.Errorf("eastmoney-margin duplicate key %q at page %d", rk, page)
			}
			seenRawKeys[rk] = true
		}
		totalRawRows += parsed.rawCount

		for _, r := range parsed.rows {
			if !seenCodes[r.Code] {
				seenCodes[r.Code] = true
				snap.Rows = append(snap.Rows, r)
			}
		}
	}
	if expectedPages > 15 {
		return snap, nil, anyFromCache, fmt.Errorf("eastmoney-margin exceeds 15 pages: %d", expectedPages)
	}
	if totalRawRows != expectedCount {
		return snap, nil, anyFromCache, fmt.Errorf("eastmoney-margin count mismatch: got %d, expected %d", totalRawRows, expectedCount)
	}
	return snap, fresh, anyFromCache, nil
}

type marginPageResult struct {
	rows       []Row
	rawKeys    []string
	rawCount   int
	totalPages int
	totalCount int
	pageHash   string
}

func parseMarginPage(body []byte, day string, pageSize int) (marginPageResult, error) {
	if !gjson.ValidBytes(body) {
		return marginPageResult{}, fmt.Errorf("invalid eastmoney-margin json")
	}
	root := gjson.ParseBytes(body)
	data := root.Get("result.data")
	if !data.IsArray() || root.Get("success").Raw == "false" {
		return marginPageResult{}, fmt.Errorf("invalid eastmoney-margin response")
	}
	pagesRes := root.Get("result.pages")
	countRes := root.Get("result.count")
	if !pagesRes.Exists() || pagesRes.Type != gjson.Number || !countRes.Exists() || countRes.Type != gjson.Number {
		return marginPageResult{}, fmt.Errorf("eastmoney-margin missing result.pages or result.count metadata")
	}
	totalPages := int(pagesRes.Int())
	totalCount := int(countRes.Int())
	if totalPages <= 0 || totalCount <= 0 || totalPages != (totalCount+pageSize-1)/pageSize {
		return marginPageResult{}, fmt.Errorf("eastmoney-margin inconsistent pagination pages=%d count=%d pageSize=%d", totalPages, totalCount, pageSize)
	}
	items := data.Array()
	h := sha1.New()
	rows := make([]Row, 0, len(items))
	rawKeys := make([]string, 0, len(items))
	for _, item := range items {
		bare := strings.TrimSpace(item.Get("SCODE").String())
		date, _, _ := strings.Cut(item.Get("DATE").String(), " ")
		if date != day {
			return marginPageResult{}, fmt.Errorf("eastmoney-margin date %q, expected %s", date, day)
		}
		rk := bare + "|" + date
		rawKeys = append(rawKeys, rk)
		_, _ = h.Write([]byte(rk))
		_, _ = h.Write([]byte{'\n'})
		code, kind, ok := contract.ClassifyCode(bare)
		if !ok || kind != contract.KindStock {
			continue
		}
		buy := market.QuoteNumber(item.Get("RZMRE"))
		repay := market.QuoteNumber(item.Get("RZCHE"))
		netBuy := market.QuoteNumber(item.Get("RZJME"))
		if netBuy == nil && buy != nil && repay != nil {
			v := *buy - *repay
			netBuy = &v
		}
		rows = append(rows, Row{
			Code:          code,
			Name:          strings.TrimSpace(item.Get("SECNAME").String()),
			Date:          date,
			MarginBalance: market.QuoteNumber(item.Get("RZYE")),
			MarginNetBuy:  netBuy,
			MarginBuy:     buy,
			MarginRepay:   repay,
		})
	}
	return marginPageResult{
		rows:       rows,
		rawKeys:    rawKeys,
		rawCount:   len(items),
		totalPages: totalPages,
		totalCount: totalCount,
		pageHash:   hex.EncodeToString(h.Sum(nil)),
	}, nil
}

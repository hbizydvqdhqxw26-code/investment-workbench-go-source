package valuation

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

// Eastmoney RPT_VALUEANALYSIS_DET:
// 2026-11-24 实测全市场每日估值 5,581 条（覆盖沪深京与 3 年以上历史），pageSize=500 仅需 12 页串行。
// 严格只拉取 req.Key.Date 当日截面：单页失败直接报错，绝不回退 T-1 冒充 T 日定稿。
type eastmoneyProvider struct {
	get   Getter
	clock resolve.Clock
}

func (eastmoneyProvider) Name() string { return SourceEastmoney }

func (eastmoneyProvider) Supports(req resolve.Request) (resolve.Capability, bool) {
	return resolve.Capability{Priority: 1, Timeout: 85 * time.Second, Pace: time.Second, OfflineCache: true},
		req.Key.Subject == "" && req.Age >= 0 && req.Age <= 1200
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
	day := req.Key.Date
	snap := DailySnapshot{Date: day, Rows: []Row{}, Provider: p.Name()}
	const pageSize, maxPages = 500, 24
	q := url.Values{
		"reportName":  {"RPT_VALUEANALYSIS_DET"},
		"columns":     {"SECURITY_CODE,SECURITY_NAME_ABBR,TRADE_DATE,PE_TTM,PE_LAR,PB_MRQ"},
		"filter":      {fmt.Sprintf("(TRADE_DATE='%s')", day)},
		"sortColumns": {"SECURITY_CODE"},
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

	for page := 1; page <= expectedPages; page++ {
		if err := ctx.Err(); err != nil {
			return snap, nil, anyFromCache, err
		}
		q.Set("pageNumber", strconv.Itoa(page))
		endpoint := "https://datacenter-web.eastmoney.com/api/data/v1/get?" + q.Encode()
		body, fromCache, err := raw.GetVerified(ctx, p.Name(), day, endpoint, settled, func(ctx context.Context) ([]byte, error) {
			return p.get(ctx, endpoint, "https://data.eastmoney.com/")
		})
		if err != nil {
			return snap, nil, anyFromCache, err
		}
		if fromCache {
			anyFromCache = true
		} else {
			fresh = append(fresh, rawPage{key: endpoint, body: body})
		}

		parsed, err := parseValuationPage(body, day, pageSize)
		if err != nil {
			return snap, nil, anyFromCache, err
		}
		if page == 1 {
			if parsed.confirmedEmpty {
				return snap, nil, anyFromCache, fmt.Errorf("eastmoney-valuation no rows for %s", day)
			}
			expectedPages = parsed.totalPages
			expectedCount = parsed.totalCount
			if expectedPages > maxPages {
				return snap, nil, anyFromCache, fmt.Errorf("eastmoney-valuation exceeds %d pages: %d", maxPages, expectedPages)
			}
		} else {
			if parsed.confirmedEmpty || parsed.totalPages != expectedPages || parsed.totalCount != expectedCount {
				return snap, nil, anyFromCache, fmt.Errorf("eastmoney-valuation pagination shifted at page %d", page)
			}
		}
		if parsed.rawCount == 0 {
			return snap, nil, anyFromCache, fmt.Errorf("eastmoney-valuation empty page %d on %s", page, day)
		}
		if page < expectedPages && parsed.rawCount < pageSize {
			return snap, nil, anyFromCache, fmt.Errorf("eastmoney-valuation short page %d: got %d < %d", page, parsed.rawCount, pageSize)
		}
		if seenPageHashes[parsed.pageHash] {
			return snap, nil, anyFromCache, fmt.Errorf("eastmoney-valuation duplicate page payload at page %d", page)
		}
		seenPageHashes[parsed.pageHash] = true

		for _, rk := range parsed.rawKeys {
			if seenRawKeys[rk] {
				return snap, nil, anyFromCache, fmt.Errorf("eastmoney-valuation duplicate key %q at page %d", rk, page)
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
	if totalRawRows != expectedCount {
		return snap, nil, anyFromCache, fmt.Errorf("eastmoney-valuation count mismatch: got %d, expected %d", totalRawRows, expectedCount)
	}
	return snap, fresh, anyFromCache, nil
}

type valuationPageResult struct {
	rows           []Row
	rawKeys        []string
	rawCount       int
	totalPages     int
	totalCount     int
	confirmedEmpty bool
	pageHash       string
}

func parseValuationPage(body []byte, day string, pageSize int) (valuationPageResult, error) {
	if !gjson.ValidBytes(body) {
		return valuationPageResult{}, fmt.Errorf("invalid eastmoney-valuation json")
	}
	root := gjson.ParseBytes(body)
	if root.Get("success").Raw == "false" {
		if strings.Contains(root.Get("message").String(), "为空") {
			return valuationPageResult{confirmedEmpty: true}, nil
		}
		return valuationPageResult{}, fmt.Errorf("eastmoney-valuation error: %s", root.Get("message").String())
	}
	if root.Get("success").Raw != "true" {
		return valuationPageResult{}, fmt.Errorf("invalid eastmoney-valuation success=%q", root.Get("success").Raw)
	}
	data := root.Get("result.data")
	if !data.IsArray() {
		return valuationPageResult{}, fmt.Errorf("invalid eastmoney-valuation response")
	}
	items := data.Array()
	pagesRes := root.Get("result.pages")
	countRes := root.Get("result.count")
	if !countRes.Exists() || countRes.Type != gjson.Number {
		return valuationPageResult{}, fmt.Errorf("eastmoney-valuation missing numeric result.count")
	}
	totalCount := int(countRes.Int())
	if totalCount == 0 && len(items) == 0 && (!pagesRes.Exists() || (pagesRes.Type == gjson.Number && pagesRes.Int() == 0)) {
		return valuationPageResult{confirmedEmpty: true}, nil
	}
	if !pagesRes.Exists() || pagesRes.Type != gjson.Number {
		return valuationPageResult{}, fmt.Errorf("eastmoney-valuation missing numeric result.pages")
	}
	totalPages := int(pagesRes.Int())
	if totalCount <= 0 || totalPages <= 0 || totalPages != (totalCount+pageSize-1)/pageSize {
		return valuationPageResult{}, fmt.Errorf("eastmoney-valuation inconsistent pagination pages=%d count=%d pageSize=%d", totalPages, totalCount, pageSize)
	}
	h := sha1.New()
	rows := make([]Row, 0, len(items))
	rawKeys := make([]string, 0, len(items))
	for _, item := range items {
		bare := strings.TrimSpace(item.Get("SECURITY_CODE").String())
		d, _, _ := strings.Cut(item.Get("TRADE_DATE").String(), " ")
		if d != day {
			return valuationPageResult{}, fmt.Errorf("eastmoney-valuation date %q, expected %s", d, day)
		}
		rk := bare + "|" + d
		rawKeys = append(rawKeys, rk)
		_, _ = h.Write([]byte(rk))
		_, _ = h.Write([]byte{'\n'})
		code, kind, ok := contract.ClassifyCode(bare)
		if !ok || kind != contract.KindStock {
			continue
		}
		rows = append(rows, Row{
			Code:     code,
			Name:     strings.TrimSpace(item.Get("SECURITY_NAME_ABBR").String()),
			Date:     d,
			PETTM:    market.QuoteNumber(item.Get("PE_TTM")),
			PEStatic: market.QuoteNumber(item.Get("PE_LAR")),
			PB:       market.QuoteNumber(item.Get("PB_MRQ")),
		})
	}
	return valuationPageResult{
		rows:       rows,
		rawKeys:    rawKeys,
		rawCount:   len(items),
		totalPages: totalPages,
		totalCount: totalCount,
		pageHash:   hex.EncodeToString(h.Sum(nil)),
	}, nil
}

package northbound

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

// Eastmoney RPT_MUTUAL_HOLDSTOCKNORTH_STA + RPT_MUTUAL_DEAL_HISTORY:
// 2024-08-19 起港交所改为季末后第 5 个北向交易日公开持股。
// 披露日严格由 RPT_MUTUAL_DEAL_HISTORY（MUTUAL_TYPE="001" 沪股通实际开市成交日序列）确定，
// 绝不用 A 股日历或自然日近似推算，自动规避香港复活节/佛诞/回归日/重阳节等差异假期。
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
	source, day, key string
	body             []byte
}

func (p eastmoneyProvider) Fetch(ctx context.Context, req resolve.Request) (Snapshot, resolve.Meta, error) {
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
			_ = raw.Keep(ctx, pg.source, pg.day, pg.key, pg.body)
		}
	}
	return snap, resolve.Meta{Provider: p.Name(), FetchedAt: fetched.Latest()}, nil
}

// resolveDisclosureDate queries RPT_MUTUAL_DEAL_HISTORY (MUTUAL_TYPE="001") for actual Northbound
// trading dates strictly after holdDate and returns the 5th Northbound trading day (or 1st prior to 2024-08-19).
// If fewer than required Northbound trading days have elapsed yet, returns ("", false, nil) meaning not yet disclosed.
func (p eastmoneyProvider) resolveDisclosureDate(ctx context.Context, raw resolve.RawCache, holdDate string, settled bool) (availDate string, pg *rawPage, fromCache bool, err error) {
	needSteps := 1
	if holdDate >= quarterlyReformDate {
		needSteps = 5
	}
	calQ := url.Values{
		"reportName":  {"RPT_MUTUAL_DEAL_HISTORY"},
		"columns":     {"TRADE_DATE,MUTUAL_TYPE"},
		"filter":      {fmt.Sprintf(`(MUTUAL_TYPE="001")(TRADE_DATE>'%s')`, holdDate)},
		"sortColumns": {"TRADE_DATE"},
		"sortTypes":   {"1"},
		"pageSize":    {strconv.Itoa(needSteps)},
		"pageNumber":  {"1"},
	}
	calURL := "https://datacenter-web.eastmoney.com/api/data/v1/get?" + calQ.Encode()
	// 仅在已经满 needSteps 个北向交易日后该结果才不可变，因此 settled 缓存只在取满 needSteps 后由调用方 Keep。
	body, cached, err := raw.GetVerified(ctx, p.Name()+"-nbcal", holdDate, calURL, settled, func(ctx context.Context) ([]byte, error) {
		return p.get(ctx, calURL, "https://data.eastmoney.com/hsgt/")
	})
	if err != nil {
		return "", nil, cached, err
	}
	dates, err := parseNorthboundCalendarDates(body, holdDate)
	if err != nil {
		return "", nil, cached, err
	}
	if len(dates) < needSteps {
		return "", nil, cached, nil
	}
	var freshPg *rawPage
	if !cached {
		freshPg = &rawPage{source: p.Name() + "-nbcal", day: holdDate, key: calURL, body: body}
	}
	return dates[needSteps-1], freshPg, cached, nil
}

func parseNorthboundCalendarDates(body []byte, afterDate string) ([]string, error) {
	if !gjson.ValidBytes(body) {
		return nil, fmt.Errorf("invalid eastmoney-northbound calendar json")
	}
	root := gjson.ParseBytes(body)
	if root.Get("success").Raw == "false" {
		if strings.Contains(root.Get("message").String(), "为空") {
			return nil, nil
		}
		return nil, fmt.Errorf("eastmoney-northbound calendar error: %s", root.Get("message").String())
	}
	data := root.Get("result.data")
	if !data.IsArray() {
		return nil, fmt.Errorf("eastmoney-northbound calendar missing result.data")
	}
	var out []string
	prev := afterDate
	for _, item := range data.Array() {
		d, _, _ := strings.Cut(strings.TrimSpace(item.Get("TRADE_DATE").String()), " ")
		if len(d) != 10 || d <= prev {
			return nil, fmt.Errorf("eastmoney-northbound calendar non-ascending date %q after %q", d, prev)
		}
		out = append(out, d)
		prev = d
	}
	return out, nil
}

func (p eastmoneyProvider) fetchOnce(ctx context.Context, raw resolve.RawCache, req resolve.Request, settled bool) (Snapshot, []rawPage, bool, error) {
	snap := Snapshot{AsOf: req.Key.Date, Rows: []Row{}, Provider: p.Name(), CoveredMarkets: []string{"sh", "sz"}}
	var fresh []rawPage
	anyFromCache := false

	// 1. 探测披露可用日（真实第 5 个北向交易日）<= req.Key.Date 的最新统计日（严防香港特有假期导致提前命中）。
	upperBound := req.Key.Date
	var holdDate, availDate string
	for step := 0; step < 5; step++ {
		if err := ctx.Err(); err != nil {
			return snap, nil, anyFromCache, err
		}
		op := "<="
		if step > 0 {
			op = "<"
		}
		probeQ := url.Values{
			"reportName":  {"RPT_MUTUAL_HOLDSTOCKNORTH_STA"},
			"columns":     {"TRADE_DATE,SECURITY_CODE"},
			"filter":      {fmt.Sprintf("(TRADE_DATE%s'%s')", op, upperBound)},
			"sortColumns": {"TRADE_DATE"},
			"sortTypes":   {"-1"},
			"pageSize":    {"1"},
			"pageNumber":  {"1"},
		}
		probeURL := "https://datacenter-web.eastmoney.com/api/data/v1/get?" + probeQ.Encode()
		probeBody, fromCache, err := raw.GetVerified(ctx, p.Name()+"-probe", req.Key.Date, probeURL, settled, func(ctx context.Context) ([]byte, error) {
			return p.get(ctx, probeURL, "https://data.eastmoney.com/hsgt/")
		})
		if err != nil {
			return snap, nil, anyFromCache, err
		}
		if fromCache {
			anyFromCache = true
		} else {
			fresh = append(fresh, rawPage{source: p.Name() + "-probe", day: req.Key.Date, key: probeURL, body: probeBody})
		}
		if !gjson.ValidBytes(probeBody) {
			return snap, nil, anyFromCache, fmt.Errorf("invalid eastmoney-northbound probe json")
		}
		cand, _, _ := strings.Cut(gjson.GetBytes(probeBody, "result.data.0.TRADE_DATE").String(), " ")
		if len(cand) != 10 || cand > req.Key.Date {
			return snap, nil, anyFromCache, fmt.Errorf("eastmoney-northbound invalid hold_date %q for %s", cand, req.Key.Date)
		}
		avail, calPg, calCached, err := p.resolveDisclosureDate(ctx, raw, cand, true)
		if calCached {
			anyFromCache = true
		}
		if err != nil {
			return snap, nil, anyFromCache, err
		}
		if calPg != nil {
			fresh = append(fresh, *calPg)
		}
		if avail != "" && avail <= req.Key.Date {
			holdDate = cand
			availDate = avail
			break
		}
		upperBound = cand
	}
	if holdDate == "" || availDate == "" {
		return snap, nil, anyFromCache, fmt.Errorf("eastmoney-northbound no disclosed snapshot available by %s", req.Key.Date)
	}
	snap.HoldDate = holdDate
	snap.AvailableDate = availDate

	// 2. 按唯一统计日串行拉取全市场，严格校验分页元数据 pages/count 与去重。
	const pageSize = 500
	q := url.Values{
		"reportName":  {"RPT_MUTUAL_HOLDSTOCKNORTH_STA"},
		"columns":     {"SECURITY_CODE,SECURITY_NAME,TRADE_DATE,HOLD_SHARES,HOLD_MARKET_CAP,A_SHARES_RATIO"},
		"filter":      {fmt.Sprintf("(TRADE_DATE='%s')", holdDate)},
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
	for page := 1; page <= min(expectedPages, 12); page++ {
		if err := ctx.Err(); err != nil {
			return snap, nil, anyFromCache, err
		}
		q.Set("pageNumber", strconv.Itoa(page))
		endpoint := "https://datacenter-web.eastmoney.com/api/data/v1/get?" + q.Encode()
		body, fromCache, err := raw.GetVerified(ctx, p.Name()+"-stat", holdDate, endpoint, true, func(ctx context.Context) ([]byte, error) {
			return p.get(ctx, endpoint, "https://data.eastmoney.com/hsgt/")
		})
		if err != nil {
			return snap, nil, anyFromCache, err
		}
		if fromCache {
			anyFromCache = true
		} else {
			fresh = append(fresh, rawPage{source: p.Name() + "-stat", day: holdDate, key: endpoint, body: body})
		}

		parsed, err := parseNorthboundPage(body, holdDate, pageSize)
		if err != nil {
			return snap, nil, anyFromCache, err
		}
		if page == 1 {
			expectedPages = parsed.totalPages
			expectedCount = parsed.totalCount
		} else {
			if parsed.totalPages != expectedPages || parsed.totalCount != expectedCount {
				return snap, nil, anyFromCache, fmt.Errorf("eastmoney-northbound pagination shifted at page %d", page)
			}
		}
		if parsed.rawCount == 0 {
			return snap, nil, anyFromCache, fmt.Errorf("eastmoney-northbound empty page %d", page)
		}
		if page < expectedPages && parsed.rawCount < pageSize {
			return snap, nil, anyFromCache, fmt.Errorf("eastmoney-northbound short page %d: got %d < %d", page, parsed.rawCount, pageSize)
		}
		if seenPageHashes[parsed.pageHash] {
			return snap, nil, anyFromCache, fmt.Errorf("eastmoney-northbound duplicate page payload at page %d", page)
		}
		seenPageHashes[parsed.pageHash] = true

		for _, rk := range parsed.rawKeys {
			if seenRawKeys[rk] {
				return snap, nil, anyFromCache, fmt.Errorf("eastmoney-northbound duplicate key %q at page %d", rk, page)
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
	if expectedPages > 12 {
		return snap, nil, anyFromCache, fmt.Errorf("eastmoney-northbound exceeds 12 pages: %d", expectedPages)
	}
	if totalRawRows != expectedCount {
		return snap, nil, anyFromCache, fmt.Errorf("eastmoney-northbound count mismatch: got %d, expected %d", totalRawRows, expectedCount)
	}
	// 与 Spec().Validate 完整阈值严格对齐：有效沪深股数不足 minCompleteRows 时绝不置 Complete=true。
	snap.Complete = len(snap.Rows) >= minCompleteRows
	return snap, fresh, anyFromCache, nil
}

type northboundPageResult struct {
	rows       []Row
	rawKeys    []string
	rawCount   int
	totalPages int
	totalCount int
	pageHash   string
}

func parseNorthboundPage(body []byte, holdDate string, pageSize int) (northboundPageResult, error) {
	if !gjson.ValidBytes(body) {
		return northboundPageResult{}, fmt.Errorf("invalid eastmoney-northbound json")
	}
	root := gjson.ParseBytes(body)
	data := root.Get("result.data")
	if !data.IsArray() || root.Get("success").Raw == "false" {
		return northboundPageResult{}, fmt.Errorf("invalid eastmoney-northbound response")
	}
	pagesRes := root.Get("result.pages")
	countRes := root.Get("result.count")
	if !pagesRes.Exists() || pagesRes.Type != gjson.Number || !countRes.Exists() || countRes.Type != gjson.Number {
		return northboundPageResult{}, fmt.Errorf("eastmoney-northbound missing result.pages or result.count metadata")
	}
	totalPages := int(pagesRes.Int())
	totalCount := int(countRes.Int())
	if totalPages <= 0 || totalCount <= 0 || totalPages != (totalCount+pageSize-1)/pageSize {
		return northboundPageResult{}, fmt.Errorf("eastmoney-northbound inconsistent pagination pages=%d count=%d pageSize=%d", totalPages, totalCount, pageSize)
	}
	items := data.Array()
	h := sha1.New()
	rows := make([]Row, 0, len(items))
	rawKeys := make([]string, 0, len(items))
	for _, item := range items {
		bare := strings.TrimSpace(item.Get("SECURITY_CODE").String())
		d, _, _ := strings.Cut(item.Get("TRADE_DATE").String(), " ")
		if d != holdDate {
			return northboundPageResult{}, fmt.Errorf("eastmoney-northbound date %q, expected %s", d, holdDate)
		}
		rk := bare + "|" + d
		rawKeys = append(rawKeys, rk)
		_, _ = h.Write([]byte(rk))
		_, _ = h.Write([]byte{'\n'})
		code, kind, ok := contract.ClassifyCode(bare)
		if !ok || kind != contract.KindStock || strings.HasPrefix(code, "bj") {
			continue
		}
		// 严格只读取占 A 股总股本比例 A_SHARES_RATIO，严禁回退到不同分母的 FREE_SHARES_RATIO。
		ratio := market.QuoteNumber(item.Get("A_SHARES_RATIO"))
		rows = append(rows, Row{
			Code:            code,
			Name:            strings.TrimSpace(item.Get("SECURITY_NAME").String()),
			HoldDate:        d,
			NorthboundRatio: ratio,
			HoldShares:      market.QuoteNumber(item.Get("HOLD_SHARES")),
			HoldMarketCap:   market.QuoteNumber(item.Get("HOLD_MARKET_CAP")),
		})
	}
	return northboundPageResult{
		rows:       rows,
		rawKeys:    rawKeys,
		rawCount:   len(items),
		totalPages: totalPages,
		totalCount: totalCount,
		pageHash:   hex.EncodeToString(h.Sum(nil)),
	}, nil
}

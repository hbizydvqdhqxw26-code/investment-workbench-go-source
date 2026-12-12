package events

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"net/url"
	"sort"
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

const eastmoneyDCURL = "https://datacenter-web.eastmoney.com/api/data/v1/get"
const eastmoneyDCRef = "https://data.eastmoney.com/"

type rawPage struct {
	source, day, key string
	body             []byte
}

func shiftDateDays(day string, deltaDays int) (string, error) {
	t, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return "", err
	}
	return t.AddDate(0, 0, deltaDays).Format(time.DateOnly), nil
}

func diffCalendarDays(fromDay, toDay string) (int, bool) {
	t0, err0 := time.Parse(time.DateOnly, fromDay)
	t1, err1 := time.Parse(time.DateOnly, toDay)
	if err0 != nil || err1 != nil {
		return 0, false
	}
	return int(t1.Sub(t0).Hours() / 24), true
}

func validDCEnvelope(body []byte, pageSize int) (data gjson.Result, totalPages, totalCount int, confirmedEmpty bool, err error) {
	if !gjson.ValidBytes(body) {
		return gjson.Result{}, 0, 0, false, fmt.Errorf("invalid eastmoney datacenter json")
	}
	root := gjson.ParseBytes(body)
	if root.Get("success").Raw == "false" {
		// 东财筛选结果 0 行时返回 success=false + message="返回数据为空"，属合法空集
		msg := strings.TrimSpace(root.Get("message").String())
		if strings.Contains(msg, "为空") {
			return gjson.Parse("[]"), 0, 0, true, nil
		}
		return gjson.Result{}, 0, 0, false, fmt.Errorf("eastmoney datacenter error: %s", msg)
	}
	if root.Get("success").Raw != "true" {
		return gjson.Result{}, 0, 0, false, fmt.Errorf("eastmoney datacenter unexpected success=%q", root.Get("success").Raw)
	}
	data = root.Get("result.data")
	if !data.IsArray() {
		return gjson.Result{}, 0, 0, false, fmt.Errorf("eastmoney datacenter missing result.data array")
	}
	items := data.Array()
	pagesRes := root.Get("result.pages")
	countRes := root.Get("result.count")
	if !countRes.Exists() || countRes.Type != gjson.Number {
		return gjson.Result{}, 0, 0, false, fmt.Errorf("eastmoney datacenter missing numeric result.count")
	}
	totalCount = int(countRes.Int())
	if totalCount == 0 && len(items) == 0 && (!pagesRes.Exists() || (pagesRes.Type == gjson.Number && pagesRes.Int() == 0)) {
		return data, 0, 0, true, nil
	}
	if !pagesRes.Exists() || pagesRes.Type != gjson.Number {
		return gjson.Result{}, 0, 0, false, fmt.Errorf("eastmoney datacenter missing numeric result.pages")
	}
	totalPages = int(pagesRes.Int())
	if totalCount <= 0 || totalPages <= 0 || totalPages != (totalCount+pageSize-1)/pageSize {
		return gjson.Result{}, 0, 0, false, fmt.Errorf("eastmoney datacenter inconsistent pagination pages=%d count=%d pageSize=%d", totalPages, totalCount, pageSize)
	}
	return data, totalPages, totalCount, false, nil
}

// fetchDCSerialPages serially fetches all pages of an Eastmoney DataCenter report using
// verified-only raw caching (no mid-loop persistence), checks pagination metadata consistency,
// detects duplicate pages and cross-page duplicate row keys, and verifies total row count.
func fetchDCSerialPages(
	ctx context.Context,
	raw resolve.RawCache,
	source, cacheDay string,
	settled bool,
	get Getter,
	q url.Values,
	maxPages int,
	rowKey func(item gjson.Result) string,
	strictUnique bool,
	onItem func(item gjson.Result) error,
) ([]rawPage, bool, error) {
	pageSize, _ := strconv.Atoi(q.Get("pageSize"))
	if pageSize <= 0 {
		pageSize = 500
	}
	expectedPages := 1
	expectedCount := 0
	totalRawRows := 0
	seenPageHashes := map[string]bool{}
	seenPrevKeys := map[string]bool{}
	var fresh []rawPage
	anyFromCache := false

	for page := 1; page <= expectedPages; page++ {
		if err := ctx.Err(); err != nil {
			return nil, anyFromCache, err
		}
		q.Set("pageNumber", strconv.Itoa(page))
		endpoint := eastmoneyDCURL + "?" + q.Encode()
		body, fromCache, err := raw.GetVerified(ctx, source, cacheDay, endpoint, settled, func(ctx context.Context) ([]byte, error) {
			return get(ctx, endpoint, eastmoneyDCRef)
		})
		if err != nil {
			return nil, anyFromCache, err
		}
		if fromCache {
			anyFromCache = true
		} else {
			fresh = append(fresh, rawPage{source: source, day: cacheDay, key: endpoint, body: body})
		}

		data, totalPages, totalCount, confirmedEmpty, err := validDCEnvelope(body, pageSize)
		if err != nil {
			return nil, anyFromCache, err
		}
		if page == 1 {
			if confirmedEmpty {
				return fresh, anyFromCache, nil
			}
			expectedPages = totalPages
			expectedCount = totalCount
			if expectedPages > maxPages {
				return nil, anyFromCache, fmt.Errorf("eastmoney %s exceeds %d pages: %d", q.Get("reportName"), maxPages, expectedPages)
			}
		} else {
			if confirmedEmpty || totalPages != expectedPages || totalCount != expectedCount {
				return nil, anyFromCache, fmt.Errorf("eastmoney %s pagination shifted at page %d (pages %d->%d, count %d->%d)",
					q.Get("reportName"), page, expectedPages, totalPages, expectedCount, totalCount)
			}
		}
		items := data.Array()
		if len(items) == 0 {
			return nil, anyFromCache, fmt.Errorf("eastmoney %s empty page %d", q.Get("reportName"), page)
		}
		if page < expectedPages && len(items) < pageSize {
			return nil, anyFromCache, fmt.Errorf("eastmoney %s short page %d: got %d < %d", q.Get("reportName"), page, len(items), pageSize)
		}

		h := sha1.New()
		pageKeys := make(map[string]bool, len(items))
		for _, item := range items {
			rk := rowKey(item)
			_, _ = h.Write([]byte(rk))
			_, _ = h.Write([]byte{'\n'})
			if strictUnique && (seenPrevKeys[rk] || pageKeys[rk]) {
				return nil, anyFromCache, fmt.Errorf("eastmoney %s duplicate row key %q at page %d", q.Get("reportName"), rk, page)
			}
			if !strictUnique && page > 1 && seenPrevKeys[rk] {
				return nil, anyFromCache, fmt.Errorf("eastmoney %s cross-page duplicate row key %q at page %d", q.Get("reportName"), rk, page)
			}
			pageKeys[rk] = true
		}
		pageHash := hex.EncodeToString(h.Sum(nil))
		if seenPageHashes[pageHash] {
			return nil, anyFromCache, fmt.Errorf("eastmoney %s duplicate page payload at page %d", q.Get("reportName"), page)
		}
		seenPageHashes[pageHash] = true
		for rk := range pageKeys {
			seenPrevKeys[rk] = true
		}
		totalRawRows += len(items)

		for _, item := range items {
			if err := onItem(item); err != nil {
				return nil, anyFromCache, err
			}
		}
	}
	if totalRawRows != expectedCount {
		return nil, anyFromCache, fmt.Errorf("eastmoney %s count mismatch: got %d, expected %d", q.Get("reportName"), totalRawRows, expectedCount)
	}
	return fresh, anyFromCache, nil
}

func keepRawPages(ctx context.Context, raw resolve.RawCache, pages []rawPage) {
	for _, pg := range pages {
		_ = raw.Keep(ctx, pg.source, pg.day, pg.key, pg.body)
	}
}

// ---------- 1. 业绩预告 (earnings_forecast in a-stock-data-pro: RPT_PUBLIC_OP_NEWPREDICT) ----------

type forecastProvider struct {
	get   Getter
	clock resolve.Clock
}

func (forecastProvider) Name() string { return SourceEastmoneyForecast }
func (forecastProvider) Supports(req resolve.Request) (resolve.Capability, bool) {
	return resolve.Capability{Priority: 1, Timeout: 35 * time.Second, Pace: time.Second, OfflineCache: true},
		req.Key.Subject == "" && req.Age >= 0 && req.Age <= 250
}

func (p forecastProvider) Fetch(ctx context.Context, req resolve.Request) (ForecastSnapshot, resolve.Meta, error) {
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
	if settled && ForecastSpec().Validate(req, snap).Complete {
		keepRawPages(ctx, raw, fresh)
	}
	return snap, resolve.Meta{Provider: p.Name(), FetchedAt: fetched.Latest()}, nil
}

func (p forecastProvider) fetchOnce(ctx context.Context, raw resolve.RawCache, req resolve.Request, settled bool) (ForecastSnapshot, []rawPage, bool, error) {
	snap := ForecastSnapshot{AsOf: req.Key.Date, Rows: []ForecastRow{}, Provider: p.Name()}
	startDay, err := shiftDateDays(req.Key.Date, -180)
	if err != nil {
		return snap, nil, false, err
	}
	q := url.Values{
		"reportName":  {"RPT_PUBLIC_OP_NEWPREDICT"},
		"columns":     {"SECURITY_CODE,SECURITY_NAME_ABBR,NOTICE_DATE,REPORT_DATE,PREDICT_TYPE,INCREASE_JZ,ADD_AMP_LOWER,ADD_AMP_UPPER"},
		"filter":      {fmt.Sprintf(`(PREDICT_FINANCE_CODE="004")(NOTICE_DATE>='%s')(NOTICE_DATE<='%s')`, startDay, req.Key.Date)},
		"sortColumns": {"NOTICE_DATE,SECURITY_CODE,REPORT_DATE"},
		"sortTypes":   {"-1,1,-1"},
		"pageSize":    {"500"},
	}

	byCode := map[string]ForecastRow{}
	rowKey := func(item gjson.Result) string {
		return strings.Join([]string{
			strings.TrimSpace(item.Get("SECURITY_CODE").String()),
			strings.TrimSpace(item.Get("NOTICE_DATE").String()),
			strings.TrimSpace(item.Get("REPORT_DATE").String()),
			strings.TrimSpace(item.Get("PREDICT_TYPE").String()),
			strings.TrimSpace(item.Get("INCREASE_JZ").Raw),
			strings.TrimSpace(item.Get("ADD_AMP_LOWER").Raw),
			strings.TrimSpace(item.Get("ADD_AMP_UPPER").Raw),
		}, "|")
	}
	fresh, fromCache, err := fetchDCSerialPages(ctx, raw, p.Name(), req.Key.Date, settled, p.get, q, 10, rowKey, false, func(item gjson.Result) error {
		bare := strings.TrimSpace(item.Get("SECURITY_CODE").String())
		code, kind, ok := contract.ClassifyCode(bare)
		if !ok || kind != contract.KindStock {
			return nil
		}
		noticeDate, _, _ := strings.Cut(item.Get("NOTICE_DATE").String(), " ")
		if noticeDate == "" || noticeDate > req.Key.Date {
			return nil
		}
		reportDate, _, _ := strings.Cut(item.Get("REPORT_DATE").String(), " ")
		yoy := market.QuoteNumber(item.Get("INCREASE_JZ"))
		if yoy == nil {
			lo := market.QuoteNumber(item.Get("ADD_AMP_LOWER"))
			hi := market.QuoteNumber(item.Get("ADD_AMP_UPPER"))
			switch {
			case lo != nil && hi != nil:
				mid := (*lo + *hi) / 2
				yoy = &mid
			case lo != nil:
				yoy = lo
			case hi != nil:
				yoy = hi
			}
		}
		row := ForecastRow{
			Code:         code,
			Name:         strings.TrimSpace(item.Get("SECURITY_NAME_ABBR").String()),
			NoticeDate:   noticeDate,
			ReportDate:   reportDate,
			ForecastType: strings.TrimSpace(item.Get("PREDICT_TYPE").String()),
			ProfitYoY:    yoy,
		}
		if prev, exists := byCode[code]; !exists || row.ReportDate > prev.ReportDate || (row.ReportDate == prev.ReportDate && row.NoticeDate > prev.NoticeDate) {
			byCode[code] = row
		}
		return nil
	})
	if err != nil {
		return snap, nil, fromCache, err
	}
	snap.Complete = true
	snap.Rows = mapToSortedSlice(byCode, func(a, b ForecastRow) bool { return a.Code < b.Code })
	return snap, fresh, fromCache, nil
}

// ---------- 2. 限售解禁 (lockup_expiry in a-stock-data-pro: RPT_LIFT_STAGE) ----------

type unlockProvider struct {
	get   Getter
	clock resolve.Clock
}

func (unlockProvider) Name() string { return SourceEastmoneyUnlock }
func (unlockProvider) Supports(req resolve.Request) (resolve.Capability, bool) {
	// RPT_LIFT_STAGE 仅暴露 FREE_DATE 而无公告版本/公告日字段：
	// 历史日期只读留存快照；最新会话跨自然日时由解析器限定为预览。
	return resolve.Capability{Priority: 1, Timeout: 40 * time.Second, Pace: time.Second, OfflineCache: true},
		req.Key.Subject == "" && req.LatestSession
}

func (p unlockProvider) Fetch(ctx context.Context, req resolve.Request) (UnlockSnapshot, resolve.Meta, error) {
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
	if settled && UnlockSpec().Validate(req, snap).Complete {
		keepRawPages(ctx, raw, fresh)
	}
	return snap, resolve.Meta{Provider: p.Name(), FetchedAt: fetched.Latest()}, nil
}

func (p unlockProvider) fetchOnce(ctx context.Context, raw resolve.RawCache, req resolve.Request, settled bool) (UnlockSnapshot, []rawPage, bool, error) {
	snap := UnlockSnapshot{AsOf: req.Key.Date, WindowDays: UnlockWindowDays, Rows: []UnlockRow{}, Provider: p.Name()}
	endDay, err := shiftDateDays(req.Key.Date, UnlockWindowDays)
	if err != nil {
		return snap, nil, false, err
	}
	q := url.Values{
		"reportName":  {"RPT_LIFT_STAGE"},
		"columns":     {"SECURITY_CODE,SECURITY_NAME_ABBR,FREE_DATE,FREE_SHARES,FREE_RATIO"},
		"filter":      {fmt.Sprintf("(FREE_DATE>='%s')(FREE_DATE<='%s')", req.Key.Date, endDay)},
		"sortColumns": {"FREE_DATE,SECURITY_CODE,FREE_SHARES"},
		"sortTypes":   {"1,1,1"},
		"pageSize":    {"500"},
	}
	byCode := map[string]UnlockRow{}
	rowKey := func(item gjson.Result) string {
		return strings.Join([]string{
			strings.TrimSpace(item.Get("SECURITY_CODE").String()),
			strings.TrimSpace(item.Get("FREE_DATE").String()),
			strings.TrimSpace(item.Get("FREE_SHARES").Raw),
			strings.TrimSpace(item.Get("FREE_RATIO").Raw),
		}, "|")
	}
	fresh, fromCache, err := fetchDCSerialPages(ctx, raw, p.Name(), req.Key.Date, settled, p.get, q, 12, rowKey, false, func(item gjson.Result) error {
		bare := strings.TrimSpace(item.Get("SECURITY_CODE").String())
		code, kind, ok := contract.ClassifyCode(bare)
		if !ok || kind != contract.KindStock {
			return nil
		}
		freeDate, _, _ := strings.Cut(item.Get("FREE_DATE").String(), " ")
		days, ok := diffCalendarDays(req.Key.Date, freeDate)
		if !ok || days < 0 || days > UnlockWindowDays {
			return nil
		}
		row := UnlockRow{
			Code:       code,
			Name:       strings.TrimSpace(item.Get("SECURITY_NAME_ABBR").String()),
			UnlockDate: freeDate,
			UnlockDays: days,
		}
		if prev, exists := byCode[code]; !exists || row.UnlockDays < prev.UnlockDays {
			byCode[code] = row
		}
		return nil
	})
	if err != nil {
		return snap, nil, fromCache, err
	}
	snap.Complete = true
	snap.Rows = mapToSortedSlice(byCode, func(a, b UnlockRow) bool { return a.Code < b.Code })
	return snap, fresh, fromCache, nil
}

// ---------- 3. 近期减持计划 (holder_trades in a-stock-data-pro: RPT_SHARE_HOLDER_INCREASE) ----------

type reduceProvider struct {
	get   Getter
	clock resolve.Clock
}

func (reduceProvider) Name() string { return SourceEastmoneyReduce }
func (reduceProvider) Supports(req resolve.Request) (resolve.Capability, bool) {
	return resolve.Capability{Priority: 1, Timeout: 25 * time.Second, Pace: time.Second, OfflineCache: true},
		req.Key.Subject == "" && req.Age >= 0 && req.Age <= 250
}

func (p reduceProvider) Fetch(ctx context.Context, req resolve.Request) (ReduceSnapshot, resolve.Meta, error) {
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
	if settled && ReduceSpec().Validate(req, snap).Complete {
		keepRawPages(ctx, raw, fresh)
	}
	return snap, resolve.Meta{Provider: p.Name(), FetchedAt: fetched.Latest()}, nil
}

func (p reduceProvider) fetchOnce(ctx context.Context, raw resolve.RawCache, req resolve.Request, settled bool) (ReduceSnapshot, []rawPage, bool, error) {
	snap := ReduceSnapshot{AsOf: req.Key.Date, WindowDays: ReduceWindowDays, Rows: []ReduceRow{}, Provider: p.Name()}
	startDay, err := shiftDateDays(req.Key.Date, -ReduceWindowDays)
	if err != nil {
		return snap, nil, false, err
	}
	q := url.Values{
		"reportName":  {"RPT_SHARE_HOLDER_INCREASE"},
		"columns":     {"SECURITY_CODE,SECURITY_NAME_ABBR,NOTICE_DATE,DIRECTION,HOLDER_NAME,END_DATE,CHANGE_NUM"},
		"filter":      {fmt.Sprintf(`(DIRECTION="减持")(NOTICE_DATE>='%s')(NOTICE_DATE<='%s')`, startDay, req.Key.Date)},
		"sortColumns": {"NOTICE_DATE,SECURITY_CODE,END_DATE"},
		"sortTypes":   {"-1,1,-1"},
		"pageSize":    {"500"},
	}
	byCode := map[string]ReduceRow{}
	rowKey := func(item gjson.Result) string {
		return strings.Join([]string{
			strings.TrimSpace(item.Get("SECURITY_CODE").String()),
			strings.TrimSpace(item.Get("NOTICE_DATE").String()),
			strings.TrimSpace(item.Get("HOLDER_NAME").String()),
			strings.TrimSpace(item.Get("END_DATE").String()),
			strings.TrimSpace(item.Get("CHANGE_NUM").Raw),
		}, "|")
	}
	fresh, fromCache, err := fetchDCSerialPages(ctx, raw, p.Name(), req.Key.Date, settled, p.get, q, 6, rowKey, false, func(item gjson.Result) error {
		bare := strings.TrimSpace(item.Get("SECURITY_CODE").String())
		code, kind, ok := contract.ClassifyCode(bare)
		if !ok || kind != contract.KindStock {
			return nil
		}
		if strings.TrimSpace(item.Get("DIRECTION").String()) != "减持" {
			return nil
		}
		noticeDate, _, _ := strings.Cut(item.Get("NOTICE_DATE").String(), " ")
		if noticeDate == "" || noticeDate > req.Key.Date || noticeDate < startDay {
			return nil
		}
		cur := byCode[code]
		cur.Code = code
		if cur.Name == "" {
			cur.Name = strings.TrimSpace(item.Get("SECURITY_NAME_ABBR").String())
		}
		cur.Count++
		if noticeDate > cur.LatestNoticeDate {
			cur.LatestNoticeDate = noticeDate
		}
		byCode[code] = cur
		return nil
	})
	if err != nil {
		return snap, nil, fromCache, err
	}
	snap.Complete = true
	snap.Rows = mapToSortedSlice(byCode, func(a, b ReduceRow) bool { return a.Code < b.Code })
	return snap, fresh, fromCache, nil
}

// ---------- 4. 正在回购 (share_buyback in a-stock-data-pro: RPTA_WEB_GETHGLIST_NEW) ----------

var buybackProgressLabel = map[string]string{
	"001": "董事会预案",
	"002": "股东大会通过",
	"004": "实施中",
}

type buybackProvider struct {
	get   Getter
	clock resolve.Clock
}

func (buybackProvider) Name() string { return SourceEastmoneyBuyback }
func (buybackProvider) Supports(req resolve.Request) (resolve.Capability, bool) {
	// RPTA_WEB_GETHGLIST_NEW 仅暴露当前最新回购进度（无历史进度版本流水）：
	// 历史日期只读留存快照；最新会话跨自然日时由解析器限定为预览。
	return resolve.Capability{Priority: 1, Timeout: 55 * time.Second, Pace: time.Second, OfflineCache: true},
		req.Key.Subject == "" && req.LatestSession
}

func (p buybackProvider) Fetch(ctx context.Context, req resolve.Request) (BuybackSnapshot, resolve.Meta, error) {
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
	if settled && BuybackSpec().Validate(req, snap).Complete {
		keepRawPages(ctx, raw, fresh)
	}
	return snap, resolve.Meta{Provider: p.Name(), FetchedAt: fetched.Latest()}, nil
}

func (p buybackProvider) fetchOnce(ctx context.Context, raw resolve.RawCache, req resolve.Request, settled bool) (BuybackSnapshot, []rawPage, bool, error) {
	snap := BuybackSnapshot{AsOf: req.Key.Date, Rows: []BuybackRow{}, Provider: p.Name()}
	q := url.Values{
		"reportName":  {"RPTA_WEB_GETHGLIST_NEW"},
		"columns":     {"DIM_SCODE,SECURITYSHORTNAME,REPURPROGRESS,UPDATEDATE,REPURSTARTDATE,REPURENDDATE,REPURCODE"},
		"filter":      {`(REPURPROGRESS in ("001","002","004"))`},
		"sortColumns": {"UPD,DIM_SCODE,REPURCODE"},
		"sortTypes":   {"-1,1,1"},
		"pageSize":    {"500"},
	}
	byCode := map[string]BuybackRow{}
	rowKey := func(item gjson.Result) string {
		return strings.TrimSpace(item.Get("DIM_SCODE").String()) + "|" + strings.TrimSpace(item.Get("REPURCODE").String())
	}
	fresh, fromCache, err := fetchDCSerialPages(ctx, raw, p.Name(), req.Key.Date, settled, p.get, q, 24, rowKey, true, func(item gjson.Result) error {
		bare := strings.TrimSpace(item.Get("DIM_SCODE").String())
		code, kind, ok := contract.ClassifyCode(bare)
		if !ok || kind != contract.KindStock {
			return nil
		}
		progCode := strings.TrimSpace(item.Get("REPURPROGRESS").String())
		progLabel, active := buybackProgressLabel[progCode]
		if !active {
			return nil
		}
		noticeDate, _, _ := strings.Cut(item.Get("UPDATEDATE").String(), " ")
		planStart, _, _ := strings.Cut(item.Get("REPURSTARTDATE").String(), " ")
		planEnd, _, _ := strings.Cut(item.Get("REPURENDDATE").String(), " ")
		if planStart != "" && planStart > req.Key.Date {
			return nil
		}
		if noticeDate != "" && noticeDate > req.Key.Date {
			return nil
		}
		if planEnd != "" && planEnd < req.Key.Date {
			return nil
		}
		row := BuybackRow{
			Code:         code,
			Name:         strings.TrimSpace(item.Get("SECURITYSHORTNAME").String()),
			Progress:     progLabel,
			ProgressCode: progCode,
			LatestNotice: noticeDate,
			PlanStart:    planStart,
			PlanEnd:      planEnd,
		}
		if prev, exists := byCode[code]; !exists || row.LatestNotice > prev.LatestNotice {
			byCode[code] = row
		}
		return nil
	})
	if err != nil {
		return snap, nil, fromCache, err
	}
	snap.Complete = true
	snap.Rows = mapToSortedSlice(byCode, func(a, b BuybackRow) bool { return a.Code < b.Code })
	return snap, fresh, fromCache, nil
}

// ---------- 5. 股权质押比例 (equity_pledge in a-stock-data-pro: RPT_CSDC_LIST) ----------

type pledgeProvider struct {
	get   Getter
	clock resolve.Clock
}

func (pledgeProvider) Name() string { return SourceEastmoneyPledge }
func (pledgeProvider) Supports(req resolve.Request) (resolve.Capability, bool) {
	return resolve.Capability{Priority: 1, Timeout: 35 * time.Second, Pace: time.Second, OfflineCache: true},
		req.Key.Subject == "" && req.Age >= 0 && req.Age <= 250
}

func (p pledgeProvider) Fetch(ctx context.Context, req resolve.Request) (PledgeSnapshot, resolve.Meta, error) {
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
	if settled && PledgeSpec().Validate(req, snap).Complete {
		keepRawPages(ctx, raw, fresh)
	}
	return snap, resolve.Meta{Provider: p.Name(), FetchedAt: fetched.Latest()}, nil
}

func (p pledgeProvider) fetchOnce(ctx context.Context, raw resolve.RawCache, req resolve.Request, settled bool) (PledgeSnapshot, []rawPage, bool, error) {
	clk := p.clock.ForContext(ctx)
	snap := PledgeSnapshot{AsOf: req.Key.Date, Rows: []PledgeRow{}, Provider: p.Name(), CoveredMarkets: []string{"sh", "sz"}}
	var fresh []rawPage
	anyFromCache := false

	// 1. 探测披露可用日 AvailableDate <= req.Key.Date 的最近中登周频统计日（周五统计于次交易日开市前可用）。
	upperBound := req.Key.Date
	var statDate, availDate string
	for step := 0; step < 5; step++ {
		if err := ctx.Err(); err != nil {
			return snap, nil, anyFromCache, err
		}
		op := "<="
		if step > 0 {
			op = "<"
		}
		probeQ := url.Values{
			"reportName":  {"RPT_CSDC_LIST"},
			"columns":     {"TRADE_DATE,SECURITY_CODE"},
			"filter":      {fmt.Sprintf("(TRADE_DATE%s'%s')", op, upperBound)},
			"sortColumns": {"TRADE_DATE"},
			"sortTypes":   {"-1"},
			"pageSize":    {"1"},
			"pageNumber":  {"1"},
		}
		probeURL := eastmoneyDCURL + "?" + probeQ.Encode()
		probeBody, fromCache, err := raw.GetVerified(ctx, p.Name()+"-probe", req.Key.Date, probeURL, settled, func(ctx context.Context) ([]byte, error) {
			return p.get(ctx, probeURL, eastmoneyDCRef)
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
			return snap, nil, anyFromCache, fmt.Errorf("invalid eastmoney-pledge probe json")
		}
		cand, _, _ := strings.Cut(gjson.GetBytes(probeBody, "result.data.0.TRADE_DATE").String(), " ")
		if len(cand) != 10 || cand > req.Key.Date {
			return snap, nil, anyFromCache, fmt.Errorf("eastmoney-pledge invalid stat_date %q for %s", cand, req.Key.Date)
		}
		avail := PledgeAvailableDateFor(cand, clk)
		if avail != "" && avail <= req.Key.Date {
			statDate = cand
			availDate = avail
			break
		}
		upperBound = cand
	}
	if statDate == "" || availDate == "" {
		return snap, nil, anyFromCache, fmt.Errorf("eastmoney-pledge no disclosed snapshot available by %s", req.Key.Date)
	}
	snap.StatDate = statDate
	snap.AvailableDate = availDate

	// 2. 按统计日串行拉全市场，整轮分页去重校验通过后才写入 RawVerified 缓存。
	q := url.Values{
		"reportName":  {"RPT_CSDC_LIST"},
		"columns":     {"SECURITY_CODE,SECURITY_NAME_ABBR,TRADE_DATE,PLEDGE_RATIO"},
		"filter":      {fmt.Sprintf("(TRADE_DATE='%s')", statDate)},
		"sortColumns": {"SECURITY_CODE"},
		"sortTypes":   {"1"},
		"pageSize":    {"500"},
	}
	byCode := map[string]PledgeRow{}
	rowKey := func(item gjson.Result) string {
		d, _, _ := strings.Cut(item.Get("TRADE_DATE").String(), " ")
		return strings.TrimSpace(item.Get("SECURITY_CODE").String()) + "|" + d
	}
	statFresh, statFromCache, err := fetchDCSerialPages(ctx, raw, p.Name()+"-stat", statDate, true, p.get, q, 10, rowKey, true, func(item gjson.Result) error {
		bare := strings.TrimSpace(item.Get("SECURITY_CODE").String())
		code, kind, ok := contract.ClassifyCode(bare)
		if !ok || kind != contract.KindStock || strings.HasPrefix(code, "bj") {
			return nil
		}
		d, _, _ := strings.Cut(item.Get("TRADE_DATE").String(), " ")
		if d != statDate {
			return fmt.Errorf("eastmoney-pledge date %q, expected %s", d, statDate)
		}
		byCode[code] = PledgeRow{
			Code:        code,
			Name:        strings.TrimSpace(item.Get("SECURITY_NAME_ABBR").String()),
			StatDate:    d,
			PledgeRatio: market.QuoteNumber(item.Get("PLEDGE_RATIO")),
		}
		return nil
	})
	if statFromCache {
		anyFromCache = true
	}
	if err != nil {
		return snap, nil, anyFromCache, err
	}
	fresh = append(fresh, statFresh...)
	snap.Rows = mapToSortedSlice(byCode, func(a, b PledgeRow) bool { return a.Code < b.Code })
	// 与 PledgeSpec().Validate 完整阈值对齐：有效沪深股数不足 minPledgeCompleteRows 时绝不置 Complete=true
	snap.Complete = len(snap.Rows) >= minPledgeCompleteRows
	return snap, fresh, anyFromCache, nil
}

// ---------- 6. 近30日机构调研次数 (institution_survey in a-stock-data-pro: RPT_ORG_SURVEYNEW) ----------

type surveyProvider struct {
	get   Getter
	clock resolve.Clock
}

func (surveyProvider) Name() string { return SourceEastmoneySurvey }
func (surveyProvider) Supports(req resolve.Request) (resolve.Capability, bool) {
	return resolve.Capability{Priority: 1, Timeout: 35 * time.Second, Pace: time.Second, OfflineCache: true},
		req.Key.Subject == "" && req.Age >= 0 && req.Age <= 250
}

func (p surveyProvider) Fetch(ctx context.Context, req resolve.Request) (SurveySnapshot, resolve.Meta, error) {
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
	if settled && SurveySpec().Validate(req, snap).Complete {
		keepRawPages(ctx, raw, fresh)
	}
	return snap, resolve.Meta{Provider: p.Name(), FetchedAt: fetched.Latest()}, nil
}

func (p surveyProvider) fetchOnce(ctx context.Context, raw resolve.RawCache, req resolve.Request, settled bool) (SurveySnapshot, []rawPage, bool, error) {
	snap := SurveySnapshot{AsOf: req.Key.Date, WindowDays: SurveyWindowDays, Rows: []SurveyRow{}, Provider: p.Name()}
	startDay, err := shiftDateDays(req.Key.Date, -SurveyWindowDays)
	if err != nil {
		return snap, nil, false, err
	}
	q := url.Values{
		"reportName":  {"RPT_ORG_SURVEYNEW"},
		"columns":     {"SECURITY_CODE,SECURITY_NAME_ABBR,NOTICE_DATE,RECEIVE_START_DATE,RECEIVE_END_DATE,RECEIVE_WAY,RECEIVE_PLACE"},
		"filter":      {fmt.Sprintf(`(IS_SOURCE="1")(NUMBERNEW="1")(NOTICE_DATE>='%s')(NOTICE_DATE<='%s')`, startDay, req.Key.Date)},
		"sortColumns": {"NOTICE_DATE,SECURITY_CODE,RECEIVE_START_DATE,RECEIVE_END_DATE"},
		"sortTypes":   {"-1,1,-1,-1"},
		"pageSize":    {"500"},
	}
	byCode := map[string]SurveyRow{}
	rowKey := func(item gjson.Result) string {
		return strings.Join([]string{
			strings.TrimSpace(item.Get("SECURITY_CODE").String()),
			strings.TrimSpace(item.Get("NOTICE_DATE").String()),
			strings.TrimSpace(item.Get("RECEIVE_START_DATE").String()),
			strings.TrimSpace(item.Get("RECEIVE_END_DATE").String()),
			strings.TrimSpace(item.Get("RECEIVE_WAY").String()),
			strings.TrimSpace(item.Get("RECEIVE_PLACE").String()),
		}, "|")
	}
	fresh, fromCache, err := fetchDCSerialPages(ctx, raw, p.Name(), req.Key.Date, settled, p.get, q, 10, rowKey, false, func(item gjson.Result) error {
		bare := strings.TrimSpace(item.Get("SECURITY_CODE").String())
		code, kind, ok := contract.ClassifyCode(bare)
		if !ok || kind != contract.KindStock {
			return nil
		}
		noticeDate, _, _ := strings.Cut(item.Get("NOTICE_DATE").String(), " ")
		if noticeDate == "" || noticeDate > req.Key.Date || noticeDate < startDay {
			return nil
		}
		cur := byCode[code]
		cur.Code = code
		if cur.Name == "" {
			cur.Name = strings.TrimSpace(item.Get("SECURITY_NAME_ABBR").String())
		}
		cur.SurveyCount30D++
		if noticeDate > cur.LatestNoticeDate {
			cur.LatestNoticeDate = noticeDate
		}
		byCode[code] = cur
		return nil
	})
	if err != nil {
		return snap, nil, fromCache, err
	}
	snap.Complete = true
	snap.Rows = mapToSortedSlice(byCode, func(a, b SurveyRow) bool { return a.Code < b.Code })
	return snap, fresh, fromCache, nil
}

func mapToSortedSlice[T any](m map[string]T, less func(a, b T) bool) []T {
	out := make([]T, 0, len(m))
	for _, v := range m {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return less(out[i], out[j]) })
	return out
}

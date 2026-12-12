package market

// 全市场实时快照与榜单：工作台看盘组件的共同数据底座。
//
// 设计（2026-11-05）：
//   - 代码表（全 A 股）来自通达信标准行情接口 GetAllStockList，一次调用覆盖沪深京，
//     按代码前缀过滤掉 ETF/基金（00/30/60/68/92 开头的才是 A 股），缓存 30 分钟。
//     东财 clist 分页在本机被限流（连接被重置），只保留 ulist 做行情。
//   - 通用行情优先按 400 只一批使用腾讯（沪深）与新浪（北交所）；失败后以东财 ulist.np 兜底。
//     15 秒缓存；多个榜单/温度组件共用一轮。
//   - 组件不各自取数，只调 GetMarketRank（大盘宽度也从这份快照派生）。
//   - 桌面/采集服务把最新快照写入本地缓存；过期先返回旧快照并后台刷新。
//   - 取不到就是 nil，前端显示「—」，不写 0、不沿用上次的单字段值；
//     整轮刷新失败时保留上一轮快照，由 AsOf/Stale/Error 说明是旧数据。

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"

	"github.com/tidwall/gjson"
)

const (
	msUniverseTTL        = 30 * time.Minute
	msUniverseBackoff    = 5 * time.Second
	msQuoteTTL           = 25 * time.Second
	msPrimaryQuoteBudget = 6 * time.Second
	msQuoteFields        = "f2,f3,f5,f6,f7,f8,f9,f10,f12,f14,f15,f16,f17,f18,f20,f21,f22,f23,f26,f62,f100,f114,f115,f124,f184"
)

// msRefreshBudget 一次刷新的总预算（自定，WB-MARKET-OVERVIEW-BUDGET-GO）：代码表、全市场行情、
// 批内重试与退避全部算在这份预算里。超了按「本轮刷新失败」处理：有上一轮快照就继续用它（Stale），
// 没有就报错；不把一次等待叠成几分钟。无预算时冷缓存、全源挂起的最坏耗时是
// ⌈15/4⌉ 轮 ×（3×20s 超时 + 0.7s 退避）≈ 4 分钟，加代码表与指数约 5 分钟（2026-11-10 09:41 实测 5m22.872s）。
var msRefreshBudget = 45 * time.Second

var msCST = time.FixedZone("CST", 8*3600)

// MarketSnapshotRow 一只股票的全市场快照行。指针字段 nil = 该字段确实取不到。
type MarketSnapshotRow struct {
	Code          string   `json:"code"` // 带交易所前缀：sh600519 / sz000001 / bj920007
	Name          string   `json:"name"`
	Price         *float64 `json:"price,omitempty"`
	Open          *float64 `json:"open,omitempty"` // 今日开盘
	OpenPct       *float64 `json:"open_pct,omitempty"`
	PreClose      *float64 `json:"pre_close,omitempty"`
	High          *float64 `json:"high,omitempty"`           // 今日最高
	Low           *float64 `json:"low,omitempty"`            // 今日最低
	LimitUp       *float64 `json:"limit_up,omitempty"`       // 涨停价（来源给了才有）
	LimitDown     *float64 `json:"limit_down,omitempty"`     // 跌停价
	Amplitude     *float64 `json:"amplitude,omitempty"`      // 振幅（%）
	PE            *float64 `json:"pe_ttm,omitempty"`         // 市盈率（TTM/动态）
	PEStatic      *float64 `json:"pe_static,omitempty"`      // 市盈率（静）
	PB            *float64 `json:"pb,omitempty"`             // 市净率
	DividendYield *float64 `json:"dividend_yield,omitempty"` // 股息率（TTM，%）
	ListDate      string   `json:"list_date,omitempty"`      // 上市日期 YYYY-MM-DD
	Suspended     bool     `json:"suspended,omitempty"`      // 停牌标记
	ChangePct     *float64 `json:"change_pct,omitempty"`
	Speed         *float64 `json:"speed,omitempty"` // 5 分钟涨速 %
	Volume        *float64 `json:"volume,omitempty"`
	Amount        *float64 `json:"amount,omitempty"` // 元
	Turnover      *float64 `json:"turnover,omitempty"`
	VolumeRatio   *float64 `json:"volume_ratio,omitempty"`
	TotalMV       *float64 `json:"total_mv,omitempty"`
	FloatMV       *float64 `json:"float_mv,omitempty"`
	MainNet       *float64 `json:"main_net,omitempty"`     // 元
	MainNetPct    *float64 `json:"main_net_pct,omitempty"` // %
	Industry      string   `json:"industry,omitempty"`
	Board         string   `json:"board,omitempty"` // 主板/创业板/科创板/北交所
	IsST          bool     `json:"is_st,omitempty"`
	AsOf          string   `json:"as_of,omitempty"` // 该行行情时点

	ts int64 // f124 原始时间戳（秒），只在进程内用来算快照时点
}

// MarketRankRequest 榜单请求。Field 见 msFieldValue；Boards 为空表示全部。
type MarketRankRequest struct {
	Field     string   `json:"field"`
	Asc       bool     `json:"asc"`
	Limit     int      `json:"limit"`
	Boards    []string `json:"boards,omitempty"`
	ExcludeST bool     `json:"exclude_st,omitempty"`
}

// MarketRankResult 榜单结果。Rows 已按 Field 排序并截断到 Limit。
type MarketRankResult struct {
	Provider   string              `json:"provider,omitempty"`
	Rows       []MarketSnapshotRow `json:"rows"`
	Field      string              `json:"field"`
	Asc        bool                `json:"asc"`
	Universe   int                 `json:"universe"`              // 代码表数量
	Quoted     int                 `json:"quoted"`                // 本轮取到行情的数量
	EmptyCount int                 `json:"empty_count,omitempty"` // 来源明确确认无报价的证券数
	Matched    int                 `json:"matched"`               // 过滤后参与排序的数量
	AsOf       string              `json:"as_of"`                 // 行情时点（f124 最新）
	FetchedAt  string              `json:"fetched_at"`
	Stale      bool                `json:"stale"` // 刷新失败或快照过期，沿用内存/本地快照
	Error      string              `json:"error,omitempty"`
}

type msUniverseRow struct {
	code   string
	name   string
	market string
}

// msOnlineGet 外网取数的可注入出口（测试用慢源替换）。默认走共享 HTTP 客户端，
// 请求受 ctx 截止约束：预算用尽时立刻放弃，不再等满 20 秒客户端超时，也不按批叠加。
var msOnlineGet = func(ctx context.Context, url string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, marketRequestTimeout)
	defer cancel()
	return marketJSONGet(ctx, url, omRef)
}

// MarketSnapshotBundle 全市场快照的完整副本（不截断，供选股筛选器与动态板块本地求值复用）。
type MarketSnapshotBundle struct {
	Provider  string              `json:"provider,omitempty"`
	Rows      []MarketSnapshotRow `json:"rows"`
	Universe  int                 `json:"universe"`
	Quoted    int                 `json:"quoted"`
	AsOf      string              `json:"as_of"`
	FetchedAt string              `json:"fetched_at"`
	Partial   bool                `json:"partial,omitempty"`
	Stale     bool                `json:"stale"`
	Error     string              `json:"error,omitempty"`
}

type UniverseSecurity struct {
	Code   string `json:"code"`
	Name   string `json:"name"`
	Market string `json:"market"`
	// Ignore=true 的代码保留在名单文件里（旧代码仍可查历史K线），但不参与全市场报价与覆盖统计。
	Ignore bool `json:"ignore,omitempty"`
}

type UniverseValidation struct {
	ValidCount int
	Complete   bool
	Note       string
}

// ValidateUniverse checks the same coverage and instrument rules as the online universe fetch.
func ValidateUniverse(list []UniverseSecurity) UniverseValidation {
	universe := collectMarketUniverse(list, false)
	return universe.validation()
}

func collectMarketUniverse(list []UniverseSecurity, mixedTDXCodeTable bool) marketUniverseBuilder {
	universe := marketUniverseBuilder{mixedTDXCodeTable: mixedTDXCodeTable}
	for _, row := range list {
		if !row.Ignore {
			universe.add(row.Code, row.Name, row.Market)
		}
	}
	return universe
}

// marketUniverseRows 名单转成取行情用的行（去重、核对代码与市场），不检查是否齐全。
func marketUniverseRows(list []UniverseSecurity) []msUniverseRow {
	return collectMarketUniverse(list, false).rows
}

func buildMarketUniverse(list []UniverseSecurity, source string) ([]msUniverseRow, error) {
	// The TDX code table deliberately supplies both stocks and ETFs.
	// ETFs from that source are excluded before validating the stock universe.
	universe := collectMarketUniverse(list, source == UniverseSourceTDX)
	if v := universe.validation(); !v.Complete {
		return nil, fmt.Errorf("%s%s", source, v.Note)
	}
	return universe.rows, nil
}

// marketUniverseBuilder 同时校验代码与源市场，避免单市场失败后误把剩余的几千只股票当作全市场。
type marketUniverseBuilder struct {
	rows              []msUniverseRow
	seen              map[string]bool
	markets           map[string]bool
	nonStock          bool
	mixedTDXCodeTable bool
}

func (u *marketUniverseBuilder) add(code, name, market string) {
	market = strings.ToLower(strings.TrimSpace(market))
	code = strings.TrimSpace(code)
	normalized, kind, ok := contract.ClassifyCode(market + code)
	if ok && kind != contract.KindStock {
		u.nonStock = u.nonStock || !(u.mixedTDXCodeTable && kind == contract.KindETF)
		return
	}
	if len(code) != 6 || (market != "sh" && market != "sz" && market != "bj") {
		return
	}
	if !ok || u.seen[normalized] {
		return
	}
	if u.seen == nil {
		u.seen = make(map[string]bool)
		u.markets = make(map[string]bool)
	}
	u.seen[normalized] = true
	u.markets[normalized[:2]] = true
	u.rows = append(u.rows, msUniverseRow{code: normalized[2:], name: name, market: normalized[:2]})
}

func (u *marketUniverseBuilder) validation() UniverseValidation {
	var missing []string
	for _, market := range []struct{ key, name string }{
		{"sh", "沪市"}, {"sz", "深市"}, {"bj", "北交所"},
	} {
		if !u.markets[market.key] {
			missing = append(missing, market.name)
		}
	}
	v := UniverseValidation{ValidCount: len(u.rows), Complete: len(missing) == 0 && len(u.rows) >= 4000 && !u.nonStock}
	if v.Complete {
		return v
	}
	details := []string{fmt.Sprintf("%d 只有效 A 股", v.ValidCount)}
	if len(missing) > 0 {
		details = append(details, "缺少"+strings.Join(missing, "、"))
	}
	if u.nonStock {
		details = append(details, "含非股票标的")
	}
	v.Note = "证券名单不完整（" + strings.Join(details, "，") + "）"
	return v
}

// fetchMarketQuotesCtx returns usable batches even when the full market
// snapshot is incomplete. The caller surfaces the error alongside those rows.
func fetchMarketQuotesCtx(ctx context.Context, uni []msUniverseRow) ([]MarketSnapshotRow, string, error) {
	byCode := make(map[string]msUniverseRow, len(uni))
	codes := make([]string, 0, len(uni))
	for _, u := range uni {
		byCode[u.code] = u
		codes = append(codes, u.code)
	}

	n := (len(codes) + omBatchMax - 1) / omBatchMax
	parts := make([]map[string]*MarketSnapshotRow, n)
	var mu sync.Mutex
	var errs []string
	done := 0
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		start, end := i*omBatchMax, (i+1)*omBatchMax
		if end > len(codes) {
			end = len(codes)
		}
		chunk := append([]string(nil), codes[start:end]...)
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
			continue // 预算用尽：后面的批次不再发起，按未完成计
		}
		wg.Add(1)
		go func(i int, chunk []string) {
			defer wg.Done()
			defer func() { <-sem }()
			var part map[string]*MarketSnapshotRow
			var err error
			for attempt := 0; attempt < 2; attempt++ {
				if ctx.Err() != nil {
					err = ctx.Err()
					break
				}
				part, err = fetchQuoteChunk(ctx, byCode, chunk)
				if err == nil || attempt == 1 {
					break
				}
				select { // 退避也算在预算里：预算用尽就立刻停，不再睡满 200/500ms
				case <-time.After(time.Duration(200+attempt*300) * time.Millisecond):
				case <-ctx.Done():
					err = ctx.Err()
				}
				if ctx.Err() != nil {
					break
				}
			}
			if err != nil {
				mu.Lock()
				errs = append(errs, err.Error())
				mu.Unlock()
				return
			}
			parts[i] = part
			mu.Lock()
			done++
			mu.Unlock()
		}(i, chunk)
	}
	wg.Wait()
	var problem error
	if ctx.Err() != nil {
		problem = fmt.Errorf("行情刷新超出本轮预算（%s）：%d/%d 批已完成", msRefreshBudget.String(), done, n)
	} else if len(errs) > 0 {
		problem = fmt.Errorf("%d/%d 批失败（%s）", len(errs), n, errs[0])
	}

	merged := make(map[string]*MarketSnapshotRow, len(codes))
	for _, part := range parts {
		for code, r := range part {
			merged[code] = r
		}
	}
	out := make([]MarketSnapshotRow, 0, len(uni))
	var maxTS int64
	for _, u := range uni {
		r, ok := merged[u.code]
		if !ok {
			continue
		}
		out = append(out, *r)
		if r.ts > maxTS {
			maxTS = r.ts
		}
	}
	if !hasMarketPricedSample(out) {
		if problem != nil {
			return nil, "", problem
		}
		return nil, "", fmt.Errorf("行情响应没有可参与涨跌计算的有效样本（返回 %d 行）", len(out))
	}
	if problem == nil && len(out) < len(uni) {
		problem = fmt.Errorf("行情覆盖 %d/%d 只", len(out), len(uni))
	}
	return out, msFmtQuoteTS(maxTS), problem
}

func hasMarketPricedSample(rows []MarketSnapshotRow) bool {
	for i := range rows {
		r := &rows[i]
		if r.Price != nil && *r.Price > 0 && r.ChangePct != nil {
			return true
		}
	}
	return false
}

func joinMarketProblems(values ...string) string {
	parts := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		for _, seg := range strings.Split(value, "；") {
			text := strings.TrimSpace(seg)
			if text == "" {
				continue
			}
			if _, ok := seen[text]; ok {
				continue
			}
			seen[text] = struct{}{}
			parts = append(parts, text)
		}
	}
	return strings.Join(parts, "；")
}

// 腾讯/新浪一次请求的批量。实测 Go 客户端 400 只能完整返回 400 条；
// 800 会触发腾讯 HTTP/2 GOAWAY（ENHANCE_YOUR_CALM），整批失败后才走新浪兜底。
// 5,921 只全市场用 400 一批是 15 次请求，比原来的 75 次少，也不触发限流。
const tencentMarketBatch = 400

type tencentChunkResult struct {
	rows  []MarketSnapshotRow
	empty []string
	err   error
}

func fetchTencentMarketQuotesCtx(ctx context.Context, uni []msUniverseRow) ([]MarketSnapshotRow, int, string, string, error) {
	if len(uni) == 0 {
		return nil, 0, "", "", fmt.Errorf("证券名单为空")
	}
	n := (len(uni) + tencentMarketBatch - 1) / tencentMarketBatch
	results := make([]tencentChunkResult, n)
	problems := make([]string, n)
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
			problems[i] = ctx.Err().Error()
			continue
		}
		wg.Go(func() {
			defer func() { <-sem }()
			start, end := i*tencentMarketBatch, min((i+1)*tencentMarketBatch, len(uni))
			chunk := uni[start:end]
			codes := make([]string, len(chunk))
			for j, row := range chunk {
				codes[j] = row.market + row.code
			}
			res := readTencentMarketQuoteChunk(ctx, codes)
			results[i] = res
			if res.err != nil {
				problems[i] = res.err.Error()
			}
		})
	}
	wg.Wait()
	out := make([]MarketSnapshotRow, 0, len(uni))
	quotedSet := make(map[string]struct{}, len(uni))
	emptySet := make(map[string]struct{})
	latest := ""
	for _, part := range results {
		for _, row := range part.rows {
			out = append(out, row)
			if key := canonicalQuoteCode(row.Code); key != "" {
				quotedSet[key] = struct{}{}
			}
			if row.AsOf > latest {
				latest = row.AsOf
			}
		}
		for _, code := range part.empty {
			if key := canonicalQuoteCode(code); key != "" {
				emptySet[key] = struct{}{}
			}
		}
	}
	if !hasMarketPricedSample(out) {
		firstRows := 0
		if len(results) > 0 {
			firstRows = len(results[0].rows)
		}
		return nil, 0, "", "", fmt.Errorf("腾讯/新浪响应没有可参与涨跌计算的有效样本（名单 %d，批次 %d，首批 %d，返回 %d 行）：%s", len(uni), n, firstRows, len(out), joinMarketProblems(problems...))
	}
	// 按请求代码逐只对账：只有每条缺失都得到上游显式 Empty 确认、且无批次错误/未确认代码，
	// 且空报价比例极小（<=0.2%）时，才允许不阻塞定稿。
	matched := 0
	confirmedEmpty := 0
	for _, u := range uni {
		key := canonicalQuoteCode(u.market + u.code)
		if _, ok := quotedSet[key]; ok {
			matched++
		} else if _, ok := emptySet[key]; ok {
			confirmedEmpty++
		}
	}
	unconfirmed := len(uni) - matched - confirmedEmpty
	warnings := make([]string, 0, n+2)
	seenWarn := make(map[string]struct{}, n+2)
	addWarn := func(msg string) {
		for _, seg := range strings.Split(msg, "；") {
			text := strings.TrimSpace(seg)
			if text == "" {
				continue
			}
			if _, ok := seenWarn[text]; ok {
				continue
			}
			seenWarn[text] = struct{}{}
			warnings = append(warnings, text)
		}
	}
	hasBatchError := false
	for _, problem := range problems {
		if problem != "" {
			hasBatchError = true
			addWarn(problem)
		}
	}
	withinEmptyTolerance := !hasBatchError && unconfirmed == 0 && confirmedEmpty > 0 && confirmedEmpty*500 <= len(uni)
	if unconfirmed > 0 {
		addWarn(fmt.Sprintf("腾讯/新浪行情覆盖 %d/%d 只（未确认 %d 只）", matched, len(uni), unconfirmed))
	} else if confirmedEmpty > 0 && !withinEmptyTolerance {
		addWarn(fmt.Sprintf("腾讯/新浪行情覆盖 %d/%d 只（来源确认无报价 %d 只）", matched, len(uni), confirmedEmpty))
	}
	return out, confirmedEmpty, latest, strings.Join(warnings, "；"), nil
}

func marketQuoteProvider(uni []msUniverseRow) string {
	for _, row := range uni {
		if row.market == "bj" {
			return QuoteProviderTencent + "/" + QuoteProviderSina + "全市场行情"
		}
	}
	return QuoteProviderTencent + "全市场行情"
}

func readTencentMarketQuoteChunk(ctx context.Context, codes []string) tencentChunkResult {
	batch := ReadSecurityQuotes(ctx, marketSourceClient, codes)
	rows := make([]MarketSnapshotRow, 0, len(batch.Rows))
	for _, quote := range batch.Rows {
		rows = append(rows, tencentMarketSnapshotRow(quote))
	}
	empty := make([]string, 0, len(batch.Empty))
	for code := range batch.Empty {
		empty = append(empty, code)
	}
	sort.Strings(empty)
	if len(batch.Errors) > 0 {
		missing := make([]string, 0, len(batch.Errors))
		for code := range batch.Errors {
			missing = append(missing, code)
		}
		sort.Strings(missing)
		detail := strings.Join(missing[:min(len(missing), 8)], "、")
		if len(missing) > 8 {
			detail += " 等"
		}
		return tencentChunkResult{
			rows:  rows,
			empty: empty,
			err:   fmt.Errorf("腾讯/新浪 %d/%d 只未取得有效报价：%s", len(missing), len(codes), detail),
		}
	}
	return tencentChunkResult{rows: rows, empty: empty}
}

func tencentMarketSnapshotRow(quote SecurityQuote) MarketSnapshotRow {
	row := securityQuoteSnapshotFields(quote)
	derived, ok := contract.DeriveQuoteRow(row.Code, row.Suspended, row.Price, row.Open, row.PreClose, row.High, row.Low, row.LimitUp)
	if ok {
		row.Code = derived.Code
	}
	row.ChangePct, row.OpenPct = derived.ChangePct, derived.OpenPct
	if row.Suspended || derived.Amplitude != nil || (row.Amplitude != nil && *row.Amplitude < 0) {
		row.Amplitude = derived.Amplitude
	}
	return row
}

func securityQuoteSnapshotFields(quote SecurityQuote) MarketSnapshotRow {
	fields := quote.Fields
	code := strings.ToLower(strings.TrimSpace(fields["股票代码"]))
	name := strings.TrimSpace(fields["股票名称"])
	price := marketQuoteField(fields, "当前价格")
	preClose := marketQuoteField(fields, "昨日收盘价")
	if price != nil && *price <= 0 {
		price = nil
	}
	if preClose != nil && *preClose <= 0 {
		preClose = nil
	}
	row := MarketSnapshotRow{
		Code: code, Name: name, Price: price, PreClose: preClose,
		Open:          positiveMarketQuoteField(fields, "今日开盘价"),
		High:          positiveMarketQuoteField(fields, "今日最高价"),
		Low:           positiveMarketQuoteField(fields, "今日最低价"),
		LimitUp:       marketQuoteField(fields, "涨停价"),
		LimitDown:     positiveMarketQuoteField(fields, "跌停价"),
		Amplitude:     marketQuoteField(fields, "振幅"),
		PE:            marketQuoteField(fields, "市盈率TTM"),
		PEStatic:      marketQuoteField(fields, "市盈率静"),
		PB:            marketQuoteField(fields, "市净率"),
		DividendYield: marketQuoteField(fields, "股息率TTM"),
		Amount:        marketQuoteField(fields, "成交金额"),
		Turnover:      marketQuoteField(fields, "换手率"),
		VolumeRatio:   marketQuoteField(fields, "量比"),
		FloatMV:       marketQuoteField(fields, "流通市值"),
		TotalMV:       marketQuoteField(fields, "总市值"),
		Board:         contract.BoardForCode(code),
		IsST:          strings.Contains(strings.ToUpper(name), "ST"),
	}
	if shares := marketQuoteField(fields, "成交的股票数"); shares != nil {
		volume := *shares / 100
		row.Volume = &volume
	}
	rawTime := strings.TrimSpace(fields["日期"] + " " + fields["时间"])
	if at, ok := contract.NormalizeAsOf(rawTime, fields["日期"], ""); ok {
		row.AsOf = at
		if parsed, err := time.ParseInLocation(time.DateTime, at, TradingLocation); err == nil {
			row.ts = parsed.Unix()
		}
	}
	if state := strings.TrimSpace(fields["交易状态"]); state != "" {
		row.Suspended = state != "00"
	} else {
		row.Suspended = SnapshotRowSuspended(row.Open, row.High, row.Low, row.PreClose, row.Volume, row.AsOf)
	}
	return row
}

// SnapshotRowSuspended uses the source clock and shared session boundary.
func SnapshotRowSuspended(open, high, low, preClose, volume *float64, asOf string) bool {
	if preClose == nil || open != nil || high != nil || low != nil || (volume != nil && *volume != 0) {
		return false
	}
	at, err := time.ParseInLocation(time.DateTime, asOf, TradingLocation)
	return err == nil && at.Hour()*60+at.Minute() >= TradingSessionBounds().Open
}

func formatCompactDate(raw string) string {
	day, err := time.Parse("20060102", strings.TrimSpace(raw))
	if err != nil || day.Year() <= 0 {
		return ""
	}
	return day.Format(time.DateOnly)
}

func positiveQuoteNumber(v gjson.Result) *float64 {
	n := QuoteNumber(v)
	if n == nil || *n <= 0 {
		return nil
	}
	return n
}

func marketQuoteField(fields map[string]string, name string) *float64 {
	value, ok := contract.Num(fields[name])
	if !ok {
		return nil
	}
	return &value
}

func fetchQuoteChunk(ctx context.Context, byCode map[string]msUniverseRow, codes []string) (map[string]*MarketSnapshotRow, error) {
	secids := make([]string, 0, len(codes))
	for _, c := range codes {
		u := byCode[c]
		secids = append(secids, contract.EastmoneySecID(u.market+u.code))
	}
	url := "https://push2.eastmoney.com/api/qt/ulist.np/get?fltt=2&invt=2&fields=" + msQuoteFields +
		"&secids=" + strings.Join(secids, ",")
	body, err := recordedFetch(ctx, "quotes.eastmoney", url, func(ctx context.Context) ([]byte, error) { return msOnlineGet(ctx, url) })
	if err != nil {
		return nil, err
	}
	diff := gjson.GetBytes(body, "data.diff")
	if !diff.Exists() || !diff.IsArray() {
		return nil, fmt.Errorf("行情返回没有 data.diff")
	}
	out := make(map[string]*MarketSnapshotRow, len(codes))
	diff.ForEach(func(_, v gjson.Result) bool {
		code := v.Get("f12").String()
		u, ok := byCode[code]
		if !ok {
			return true
		}
		r := eastmoneySnapshotRow(v, u)
		out[code] = r
		return true
	})
	if len(out) == 0 {
		return nil, fmt.Errorf("行情空批")
	}
	return out, nil
}

// msFmtQuoteTS 把源行情时间戳写为带日期的上海时间。
func msFmtQuoteTS(sec int64) string {
	if sec <= 0 {
		return ""
	}
	return time.Unix(sec, 0).In(msCST).Format("2006-01-02 15:04:05")
}

// IsMarketRankField reports whether the shared snapshot can sort by field.
func IsMarketRankField(field string) bool {
	switch field {
	case "price", "change_pct", "speed", "turnover", "volume_ratio", "amount",
		"main_net", "main_net_pct", "volume", "float_mv", "total_mv", "amplitude", "pe_ttm", "pe_static", "pb":
		return true
	}
	return false
}

func msFieldValue(r *MarketSnapshotRow, field string) *float64 {
	switch field {
	case "amplitude":
		return r.Amplitude
	case "pe_ttm":
		return r.PE
	case "pe_static":
		return r.PEStatic
	case "pb":
		return r.PB
	case "price":
		return r.Price
	case "change_pct":
		return r.ChangePct
	case "speed":
		return r.Speed
	case "turnover":
		return r.Turnover
	case "volume_ratio":
		return r.VolumeRatio
	case "amount":
		return r.Amount
	case "main_net":
		return r.MainNet
	case "main_net_pct":
		return r.MainNetPct
	case "volume":
		return r.Volume
	case "float_mv":
		return r.FloatMV
	case "total_mv":
		return r.TotalMV
	}
	return nil
}

func msBoardWanted(board string, want []string) bool {
	for _, w := range want {
		if board == w {
			return true
		}
	}
	return false
}

// eastmoneySnapshotRow shares the identical clist / ulist field units and derivation.
func eastmoneySnapshotRow(v gjson.Result, u msUniverseRow) *MarketSnapshotRow {
	code := u.code
	r := &MarketSnapshotRow{
		Code:        u.market + code,
		Name:        v.Get("f14").String(),
		Price:       positiveQuoteNumber(v.Get("f2")),
		Open:        positiveQuoteNumber(v.Get("f17")),
		High:        positiveQuoteNumber(v.Get("f15")),
		Low:         positiveQuoteNumber(v.Get("f16")),
		PreClose:    positiveQuoteNumber(v.Get("f18")),
		Amplitude:   QuoteNumber(v.Get("f7")),
		PE:          QuoteNumber(v.Get(EastmoneyFieldPETTM)),
		PEStatic:    QuoteNumber(v.Get(EastmoneyFieldPEStatic)),
		PB:          QuoteNumber(v.Get("f23")),
		ListDate:    formatCompactDate(v.Get("f26").String()),
		Speed:       QuoteNumber(v.Get("f22")),
		Volume:      QuoteNumber(v.Get("f5")),
		Amount:      QuoteNumber(v.Get("f6")),
		Turnover:    QuoteNumber(v.Get("f8")),
		VolumeRatio: QuoteNumber(v.Get("f10")),
		TotalMV:     QuoteNumber(v.Get("f20")),
		FloatMV:     QuoteNumber(v.Get("f21")),
		MainNet:     QuoteNumber(v.Get("f62")),
		MainNetPct:  QuoteNumber(v.Get("f184")),
		Industry:    v.Get("f100").String(),
		Board:       contract.BoardForCode(u.market + code),
	}
	if r.Name == "" {
		r.Name = u.name
	}
	r.IsST = strings.Contains(strings.ToUpper(r.Name), "ST")
	r.ts = v.Get("f124").Int()
	r.AsOf = msFmtQuoteTS(r.ts)
	r.deriveQuoteFields()
	return r
}

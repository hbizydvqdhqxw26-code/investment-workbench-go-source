package pools

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"

	"github.com/tidwall/gjson"
)

// Getter 读一个公开行情 JSON 接口（生产用 market.SourceJSONGet，测试注入假数据）。
type Getter = market.JSONGetter

// 来源名（Provider.Name）。东财 + 同花顺补充字段时 Meta.Provider 细化为 market.ProviderBoth。
const (
	SourceEastmoney = market.ProviderEastmoney
	SourceTHS       = "ths-datacenter"
	SourceTHSTDX    = SourceTHS + "+tdx-daily-package"
	SourceTHSLive   = SourceTHS + "+quotes.market" // 盘中昨涨停的今价取自全市场行情数据集
)

// 能力边界（2026-11 实测，见 docs/数据源索引 与 a-stock-data-pro 技能）：
const (
	eastmoneyDepth = 14 // push2ex 只回溯约 15 个交易日（今天=0）
	eastmoneyPace  = 1200 * time.Millisecond
	// 同花顺数据中心四池的回溯深度 = 实测边界 − 人为余量。两个数分开写，维护时不要把 thsDepth 当成上游边界。
	// 实测（2026-11-20，guanlan-data pools-probe --force）：最后可用 2025-11-06 = trading_age 252；2025-11-05（253）起 status_code=-1。
	// 重新实测后只改 thsMeasuredLastAge；余量用于边界每天往前滚动、实测日之后的漂移。
	thsMeasuredLastAge = 252
	thsDepthMargin     = 2
	thsDepth           = thsMeasuredLastAge - thsDepthMargin
)

// HistoryDepth 定稿四池能在线回溯的交易日数（同花顺实测边界减余量；今天=0）。采集回补窗口以此为界：
// 更早的日子同花顺已不再提供，缺了也补不回来，不能让它们挡住水位。
func HistoryDepth() int { return thsDepth }

// ---------------------------------------------------------------- 东财 push2ex 四池 + 同花顺涨停原因

// eastmoneyProvider 盘中主源；也覆盖近 15 个交易日的历史（含昨涨停池，同花顺没有）。
type eastmoneyProvider struct {
	get   Getter
	clock resolve.Clock
}

func (eastmoneyProvider) Name() string { return SourceEastmoney }

func (p eastmoneyProvider) Supports(req resolve.Request) (resolve.Capability, bool) {
	if req.Age > eastmoneyDepth {
		return resolve.Capability{}, false
	}
	priority := 3
	if req.Settlement == resolve.Live {
		priority = 2 // 盘中备用：名单由实时行情计算（quotesProvider），其次同花顺
	}
	// 东财 WAF：四池串行节流 ≥1.2s/次（经代理冷建连或单池重试可达 15–22s），与并行同花顺增补共用 28s 预算（低于 Lead=32s）。
	return resolve.Capability{Priority: priority, Timeout: 28 * time.Second, Pace: eastmoneyPace}, true
}

func (p eastmoneyProvider) Fetch(ctx context.Context, req resolve.Request) (market.PoolSnapshot, resolve.Meta, error) {
	// 抓取逻辑只有 market.FetchPoolsForDate 一份；这里只把结果翻成 Meta。
	get := cachedGet("em.pools", req, p.get) // 收盘日的东财 / 同花顺原始返回留在本地，下次读直接现算
	ctx, fetched := resolve.WithFetchRecord(ctx)
	snap, err := market.FetchPoolsForDate(ctx, get, compact(req.Key.Date), p.clock.Now())
	if err != nil {
		return market.PoolSnapshot{}, resolve.Meta{}, err
	}
	if at := fetched.Latest(); at != "" {
		snap.FetchedAt = at // 原始返回实际取到的时刻，不是这次现算的时刻
	}
	if req.Settlement == resolve.Settled {
		snap.SettledFallback = true
	}
	meta := resolve.Meta{Provider: snap.Provider, FetchedAt: snap.FetchedAt}
	if snap.Errors["THS"] != "" {
		meta.Issues = append(meta.Issues, contract.Issue{Code: "enrichment_missing", Severity: contract.SeverityWarn,
			Detail: "同花顺涨停原因未取到（不影响四池计数）"})
	}
	return snap, meta, nil
}

// ---------------------------------------------------------------- 同花顺数据中心四池（约 240 个交易日）

// thsProvider uses ths_pool/ths_limit_up_pool and derives YZT with
// tdx_daily_package for settled days or the full-market quotes dataset while live.
type thsProvider struct {
	get        Getter
	clock      resolve.Clock
	fetchTDX   func(context.Context, string) ([]market.TDXDailyRow, error)
	liveQuotes func(context.Context) ([]market.MarketSnapshotRow, bool, error) // 全市场行情（datasets/quotes）
}

func (thsProvider) Name() string { return SourceTHS }

func (p thsProvider) Supports(req resolve.Request) (resolve.Capability, bool) {
	if req.Age > thsDepth {
		return resolve.Capability{}, false
	}
	if req.Settlement == resolve.Settled {
		return resolve.Capability{Priority: 1, Timeout: settledPoolsTimeout, Pace: 2 * time.Second, OfflineCache: true}, true
	}
	return resolve.Capability{Priority: 1, Timeout: 12 * time.Second, Pace: 500 * time.Millisecond}, true
}

// thsHeights 连板高度：continuous_limit_up 的 data 是按高度分组的数组。
func thsHeights(ctx context.Context, get Getter, ymd string) (map[string]int, error) {
	url := fmt.Sprintf("%scontinuous_limit_up?page=1&limit=%d&date=%s", market.THSDataCenterBase, market.THSPageSize, ymd)
	body, err := get(ctx, url, "https://data.10jqka.com.cn/limit_up/")
	if err != nil {
		return nil, err
	}
	if code := gjson.GetBytes(body, "status_code"); !code.Exists() || code.Int() != 0 {
		return nil, fmt.Errorf("同花顺 continuous_limit_up status_code=%s", code.String())
	}
	groups := gjson.GetBytes(body, "data")
	if groups.IsObject() {
		for _, k := range []string{"info", "list"} {
			if v := groups.Get(k); v.IsArray() {
				groups = v
				break
			}
		}
	}
	if !groups.IsArray() {
		return nil, fmt.Errorf("同花顺 continuous_limit_up 结构无法识别")
	}
	out := map[string]int{}
	for _, g := range groups.Array() {
		h := int(g.Get("height").Int())
		for _, c := range g.Get("code_list").Array() {
			if code := c.Get("code").String(); code != "" && h > 0 {
				out[code] = h
			}
		}
	}
	return out, nil
}

var thsDaysBoards = regexp.MustCompile(`^(\d+)天(\d+)板$`)
var thsLianBan = regexp.MustCompile(`^(\d+)连板$`)

// boardsFromHighDays 「首板」「3连板」「5天4板」→ 连板数；认不出返回 0。
func boardsFromHighDays(s string) (days, boards, consecutive int) {
	s = strings.TrimSpace(s)
	switch {
	case s == "首板":
		return 1, 1, 1
	case thsLianBan.MatchString(s):
		n, _ := strconv.Atoi(thsLianBan.FindStringSubmatch(s)[1])
		return n, n, n
	case thsDaysBoards.MatchString(s):
		m := thsDaysBoards.FindStringSubmatch(s)
		d, _ := strconv.Atoi(m[1])
		b, _ := strconv.Atoi(m[2])
		if d == b {
			return d, b, b
		}
		return d, b, 1
	}
	return 0, 0, 0
}

func fnum(r gjson.Result) *float64 { return market.QuoteNumber(r) }

func ptrInt(n int) *int { return &n }

func thsTime(v gjson.Result) string {
	sec := v.Int()
	if sec <= 0 {
		return ""
	}
	return time.Unix(sec, 0).In(market.TradingLocation).Format("15:04:05")
}

func thsStock(r gjson.Result) market.PoolStock {
	s := market.PoolStock{
		Code: r.Get("code").String(), Name: strings.TrimSpace(r.Get("name").String()),
		Price: fnum(r.Get("latest")), ChangePct: fnum(r.Get("change_rate")),
		Turnover: fnum(r.Get("turnover_rate")), FloatMV: fnum(r.Get("currency_value")),
		FirstSeal: thsTime(r.Get("first_limit_up_time")), LastSeal: thsTime(r.Get("last_limit_up_time")),
	}
	if !r.Get("first_limit_up_time").Exists() {
		s.FirstSeal = thsTime(r.Get("first_limit_down_time"))
	}
	if !r.Get("last_limit_up_time").Exists() {
		s.LastSeal = thsTime(r.Get("last_limit_down_time"))
	}
	if v := r.Get("open_num"); v.Exists() && v.Type == gjson.Number {
		s.SealBreaks = ptrInt(int(v.Int()))
	}
	if v := fnum(r.Get("order_amount")); v != nil {
		s.SealFund = v
	}
	return s
}

func thsLimitStocks(rows []gjson.Result, heights map[string]int, minHeight int) []market.PoolStock {
	stocks := make([]market.PoolStock, 0, len(rows))
	for _, r := range rows {
		s := thsStock(r)
		days, boards, consecutive := boardsFromHighDays(r.Get("high_days").String())
		if h, ok := heights[s.Code]; ok {
			consecutive = h
		}
		if h := max(consecutive, minHeight); h > 0 {
			s.BoardCount = ptrInt(h)
		}
		if days > 0 {
			s.Days, s.Boards = ptrInt(days), ptrInt(boards)
		}
		s.Reason = strings.TrimSpace(r.Get("reason_type").String())
		s.BoardType = strings.TrimSpace(r.Get("limit_up_type").String())
		if v := fnum(r.Get("limit_up_suc_rate")); v != nil {
			pct := *v * 100
			s.SucRate = &pct
		}
		if v := r.Get("is_again_limit"); v.Exists() && (v.Int() == 0 || v.Int() == 1) {
			b := v.Int() == 1
			s.Again = &b
		}
		stocks = append(stocks, s)
	}
	return stocks
}

func (p thsProvider) Fetch(ctx context.Context, req resolve.Request) (market.PoolSnapshot, resolve.Meta, error) {
	get := cachedGet("ths.pools", req, p.get) // 收盘日的同花顺原始返回留在本地
	ctx, fetched := resolve.WithFetchRecord(ctx)
	ymd := compact(req.Key.Date)
	snap, have, heightErr := thsLists(ctx, get, ymd)
	if len(have) == 0 {
		return market.PoolSnapshot{}, resolve.Meta{}, fmt.Errorf("同花顺四池均不可用：%v", snap.Errors)
	}
	meta := resolve.Meta{Provider: SourceTHS, FetchedAt: p.clock.Now().In(p.clock.Location).Format(contract.AsOfDateTimeLayout)}
	if have["ZT"] && heightErr != nil {
		meta.Issues = append(meta.Issues, contract.Issue{Code: "ladder_from_high_days", Severity: contract.SeverityInfo,
			Detail: "连板高度按 high_days 推算（continuous_limit_up 未取到）"})
	}
	dayQuotes, liveStale, quotesSource, quotesErr := p.loadDayQuotes(ctx, req)
	if liveStale {
		// 盘中只能拿到过期行情时，不得拿旧价补齐当前三池现价或冒充实时晋级率；标为缺口并返回 partial。
		dayQuotes = nil
		quotesErr = fmt.Errorf("盘中全市场行情暂未更新（陈旧快照），无法核对当前现价与昨涨停晋级状态")
		meta.Issues = append(meta.Issues, contract.Issue{Code: "live_quotes_stale", Severity: contract.SeverityWarn,
			Detail: quotesErr.Error()})
	} else if quotesErr == nil && len(dayQuotes) > 0 {
		enrichPoolRowsFromQuotes(snap.ZT, dayQuotes)
		enrichPoolRowsFromQuotes(snap.ZB, dayQuotes)
		enrichPoolRowsFromQuotes(snap.DT, dayQuotes)
		if quotesSource != "" {
			snap.Provider, meta.Provider = quotesSource, quotesSource
		}
	}
	rows, provider, suspended, err := p.yesterdayPool(ctx, req, snap.ZT, dayQuotes, quotesSource, quotesErr)
	snap.YZT = rows
	missingHeight := 0
	for _, row := range rows {
		if row.PrevBoard == nil {
			missingHeight++
		}
	}
	if missingHeight > 0 {
		meta.Issues = append(meta.Issues, contract.Issue{Code: "yzt_prior_height", Severity: contract.SeverityWarn,
			Detail: fmt.Sprintf("昨涨停 %d 只连板高度未知，按高度分组仅统计已知成员", missingHeight)})
	}
	if len(suspended) > 0 {
		meta.Issues = append(meta.Issues, contract.Issue{Code: "yzt_suspended", Severity: contract.SeverityInfo,
			Detail: fmt.Sprintf("昨涨停 %d 只今日无成交（停牌），不计入昨涨停池与晋级率：%s", len(suspended), strings.Join(suspended, "、"))})
	}
	if provider != "" {
		snap.Provider, meta.Provider = provider, provider
	}
	if err != nil {
		snap.Errors["YZT"] = err.Error()
	} else if quotesErr != nil && req.Settlement == resolve.Settled && len(snap.ZT)+len(snap.ZB)+len(snap.DT) > 0 {
		snap.Errors["YZT"] = quotesErr.Error()
	} else {
		have["YZT"] = true
	}
	if at := fetched.Latest(); at != "" {
		meta.FetchedAt = at // 用到的原始返回（含前一日名单、盘后包）里最晚的取到时刻
	}
	if req.Settlement == resolve.Settled && snap.Provider != SourceTHSTDX {
		snap.SettledFallback = true
	}
	snap.FetchedAt = meta.FetchedAt
	market.FinishPoolSnapshot(&snap, have)
	return snap, meta, nil
}

// thsLists 同花顺三池（涨停含连板高度、炸板、跌停）。have 记取到的池，heightErr 为连板高度接口的错误。
func thsLists(ctx context.Context, get Getter, ymd string) (market.PoolSnapshot, map[string]bool, error) {
	snap := market.PoolSnapshot{Date: ymd, Provider: SourceTHS, Errors: map[string]string{}}
	type result struct {
		kind string
		rows []gjson.Result
		err  error
	}
	ch := make(chan result, 3)
	for kind, ep := range map[string]string{"ZB": "open_limit_pool", "DT": "lower_limit_pool"} {
		go func() {
			fields := "199112,9002,48,1968584,19,3475914,9003,10,9004,330323,330324"
			if kind == "DT" {
				fields = "199112,10,330333,330334,1968584,3475914,9004"
			}
			rows, err := market.FetchTHSPoolPages(ctx, get, ep, ymd, "&field="+fields+"&filter=HS,GEM2STAR")
			ch <- result{kind, rows, err}
		}()
	}
	go func() {
		rows, err := market.FetchTHSLimitUpRows(ctx, get, ymd)
		ch <- result{"ZT", rows, err}
	}()
	heights, heightErr := thsHeights(ctx, get, ymd)
	have := map[string]bool{}
	for i := 0; i < 3; i++ {
		res := <-ch
		if res.err != nil {
			snap.Errors[res.kind] = res.err.Error()
			continue
		}
		have[res.kind] = true
		if res.kind == "ZT" {
			snap.ZT = thsLimitStocks(res.rows, heights, 1)
			continue
		}
		stocks := make([]market.PoolStock, 0, len(res.rows))
		for _, r := range res.rows {
			stocks = append(stocks, thsStock(r))
		}
		switch res.kind {
		case "ZB":
			snap.ZB = stocks
		case "DT":
			snap.DT = stocks
		}
	}
	return snap, have, heightErr
}

func compact(iso string) string { return strings.ReplaceAll(iso, "-", "") }

// cachedGet 收盘日的在线原始返回经 sources 缓存（只留请求那天的成功返回，见 okResponseFor）；
// 盘中照常直取。离线模式（历史读取）未命中返回 resolve.ErrNotCached。
func cachedGet(source string, req resolve.Request, get Getter) Getter {
	return sources.Cache().Getter(source, req.Key.Date, req.Settlement == resolve.Settled, get, okResponseFor(req.Key.Date))
}

// okResponseFor 成功（同花顺 status_code=0、东财 rc=0）且是请求那天的才算：返回里带日期（东财 data.qdate、
// 同花顺 data.date）却不是 day 时不存——上游可能成功地回了前一交易日，存了就把错的那天锁进本地。
func okResponseFor(day string) func([]byte) bool {
	want := compact(day)
	return func(body []byte) bool {
		if code := gjson.GetBytes(body, "status_code"); code.Exists() {
			if code.Int() != 0 {
				return false
			}
		} else if rc := gjson.GetBytes(body, "rc"); !rc.Exists() || rc.Int() != 0 {
			return false
		}
		for _, field := range []string{"data.qdate", "data.date"} {
			if d := gjson.GetBytes(body, field); d.Exists() && market.PoolDate(d.String()) != want {
				return false
			}
		}
		return true
	}
}

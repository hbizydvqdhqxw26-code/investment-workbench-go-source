// Package minute 是「当日分时」数据集：指数、个股、ETF 和同花顺板块共用。
// 来源只登记在本包，由解析器按能力、健康和优先级选择。
// 收盘定稿日把原始返回存进输入列（sources.Cache），公式改了可对旧日零联网重算并保留原始取数时刻；
// 大盘温度的五条指数曲线、两市成交额、自选小分时都只读这里，不再各写一套来源顺序与缓存。
package minute

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

const (
	DatasetID = "minute.day"
	Basis     = "近 3 个交易日的分钟价格、该分钟成交量（手）与成交额（元）；连续竞价段无缺段，收盘定稿与对照日均含收盘点，昨收为最新一日的昨收"

	SourceTencent   = "tencent-minute"    // 技能 tencent 分时（day/query）
	SourceEastmoney = "eastmoney-trends2" // 技能 eastmoney trends2

	days            = 3 // 今日、前一交易日同一分钟、再前一日收盘（前一日的昨收）
	finalizeAfter   = 10 * time.Minute
	providerTimeout = 10 * time.Second // TCP 主线路与现有直连重试共享单源预算
	maxMinuteLag    = 3                // 交易分钟；午休不计入
	issueMinuteLag  = "minute_behind"
)

// Spec 盘中 25 秒内复用同一份；主源 3.5 秒没回就并行启动备源；收盘定稿后存库，断网重启也能读。
func Spec(clock resolve.Clock) resolve.DatasetSpec[market.MinuteSeries] {
	return resolve.DatasetSpec[market.MinuteSeries]{
		ID: DatasetID, Basis: Basis,
		FinalizeAfter: finalizeAfter,
		LiveTTL:       func(resolve.Phase) time.Duration { return 25 * time.Second },
		Budget:        15 * time.Second,
		Lead:          3500 * time.Millisecond,
		Validate: func(req resolve.Request, s market.MinuteSeries) resolve.Verdict {
			verdict := validate(clock, req, s)
			if verdict.Usable && req.Settlement == resolve.Live {
				if detail := liveMinuteDelay(clock, s, req.Key.Date); detail != "" {
					verdict.Complete = false
					verdict.Issues = append(verdict.Issues, contract.Issue{Code: issueMinuteLag, Severity: contract.SeverityWarn, Detail: detail})
				}
			}
			return verdict
		},
		Prefer: func(req resolve.Request, candidate, current market.MinuteSeries) bool {
			return req.Settlement == resolve.Live && latestAsOf(candidate) > latestAsOf(current)
		},
	}
}

func liveMinuteDelay(clock resolve.Clock, s market.MinuteSeries, day string) string {
	now := clock.Now().In(clock.Location)
	if now.Format(time.DateOnly) != day {
		return ""
	}
	last := s.Rows[len(s.Rows)-1].Time
	lastAt, err := time.Parse("15:04", last)
	if err != nil {
		return ""
	}
	session := market.TradingSessionBounds()
	tradingMinutes := func(minute int) int {
		morning := max(0, min(minute, session.MorningClose)-session.Open)
		afternoon := max(0, min(minute, session.Close)-session.AfternoonOpen)
		return morning + afternoon
	}
	lag := tradingMinutes(now.Hour()*60+now.Minute()) - tradingMinutes(lastAt.Hour()*60+lastAt.Minute())
	if lag <= maxMinuteLag {
		return ""
	}
	return fmt.Sprintf("分时截至 %s，落后 %d 个交易分钟", last, lag)
}

func isTurnoverIndex(code string) bool {
	return code == market.ShanghaiCode || code == market.ShenzhenCompositeCode
}

func isTrendIndex(code string) bool {
	return slices.Contains(market.TrendIndexCodes(), code)
}

func validate(clock resolve.Clock, req resolve.Request, s market.MinuteSeries) resolve.Verdict {
	if s.Code != req.Key.Subject || s.LatestDay() != req.Key.Date {
		return resolve.Verdict{Issues: []contract.Issue{{Code: "minute_wrong_day", Severity: contract.SeverityError,
			Detail: fmt.Sprintf("%s 分时最新交易日 %s 不是请求的 %s", s.Code, s.LatestDay(), req.Key.Date)}}}
	}
	latestRows := s.DayRows(req.Key.Date)
	if len(latestRows) == 0 {
		return resolve.Verdict{Issues: []contract.Issue{{Code: "minute_wrong_day", Severity: contract.SeverityError,
			Detail: fmt.Sprintf("%s 缺少 %s 的分时行", s.Code, req.Key.Date)}}}
	}

	var issues []contract.Issue
	if s.PreClose <= 0 {
		issues = append(issues, contract.Issue{Code: "minute_partial", Severity: contract.SeverityWarn,
			Detail: fmt.Sprintf("%s 分时缺少有效昨收", s.Code)})
	}

	needAmount := isTurnoverIndex(req.Key.Subject)
	minDays := 1 // 个股 / 次新股小分时只需当日完整即可收盘定稿
	if needAmount {
		minDays = 2
	}
	if isTrendIndex(req.Key.Subject) {
		minDays = days
	}

	settled := req.Settlement == resolve.Settled
	_, isBKBoard := contract.NormalizeBoardCode(req.Key.Subject)
	if complete, reason := market.MinuteDayCompleteWithStart(latestRows, isBKBoard, settled, needAmount); !complete {
		issues = append(issues, contract.Issue{Code: "minute_incomplete", Severity: contract.SeverityWarn,
			Detail: fmt.Sprintf("%s %s %s", s.Code, req.Key.Date, reason)})
	}

	if minDays >= 2 {
		required, err := clock.TradingDaysBack(req.Key.Date, minDays)
		switch {
		case err != nil || len(required) < minDays || required[0] != req.Key.Date:
			issues = append(issues, contract.Issue{Code: "minute_calendar", Severity: contract.SeverityWarn,
				Detail: fmt.Sprintf("%s 分时对照日未能从交易日历确认", s.Code)})
		default:
			prevDay := required[1]
			if ok, reason := market.MinuteDayComplete(s.DayRows(prevDay), true, needAmount); !ok {
				issues = append(issues, contract.Issue{Code: "minute_partial", Severity: contract.SeverityWarn,
					Detail: fmt.Sprintf("%s 前一交易日 %s %s", s.Code, prevDay, reason)})
			}
			if minDays >= 3 {
				beforeDay := required[2]
				if _, ok := market.MinuteDayClosePrice(s.DayRows(beforeDay)); !ok {
					issues = append(issues, contract.Issue{Code: "minute_partial", Severity: contract.SeverityWarn,
						Detail: fmt.Sprintf("%s %s 缺少收盘分钟基准", s.Code, beforeDay)})
				}
			}
		}
	}

	return resolve.Verdict{Usable: true, Complete: len(issues) == 0, Issues: issues}
}

type provider struct {
	name  string
	prio  int
	clock resolve.Clock
	fetch func(context.Context, string, int) (market.MinuteSeries, error)
}

func (p provider) Name() string { return p.name }

// Supports 实时与近两日可在线取；更早的已定稿日仍放行，进入 Fetch 后仅读本地原始返回做离线重算（不发网络请求）。
// OfflineCache=true：已定稿日若本地有完整原始返回，即使该源在线熔断打开也能零联网重算。
func (p provider) Supports(req resolve.Request) (resolve.Capability, bool) {
	supported := market.IsSparkCode(req.Key.Subject)
	return resolve.Capability{Priority: p.prio, Timeout: providerTimeout, OfflineCache: true}, supported && (req.Age <= 1 || req.Settlement == resolve.Settled)
}

type rawResponse struct {
	source, key string
	body        []byte
}

func (p provider) Fetch(ctx context.Context, req resolve.Request) (market.MinuteSeries, resolve.Meta, error) {
	settled := req.Settlement == resolve.Settled
	if req.Age > 1 {
		// 分时接口不接受指定旧日参数：超过两天前的已定稿日只读本地原始缓存重算，不打在线接口。
		ctx = resolve.WithOffline(ctx)
	}
	baseCtx := ctx
	ctx, fetched := resolve.WithFetchRecord(baseCtx)
	s, fresh, fromCache, err := p.fetchOnce(ctx, req, settled)
	if settled && fromCache && !resolve.Offline(baseCtx) && (err != nil || !validate(p.clock, req, s).Complete) {
		// 本地旧原始返回损坏或不完整时跳过缓存联网重取并替换，同时丢弃坏缓存记录的旧取数时刻。
		ctx, fetched = resolve.WithFetchRecord(baseCtx)
		s, fresh, _, err = p.fetchOnce(ctx, req, false)
	}
	if err != nil {
		return s, resolve.Meta{}, err
	}
	if settled && validate(p.clock, req, s).Complete {
		rc := sources.Cache()
		if rc.Now == nil {
			rc.Now = p.clock.Now
		}
		for _, r := range fresh {
			_ = rc.Keep(ctx, r.source, req.Key.Date, r.key, r.body)
		}
	}
	at := fetched.Latest()
	if at == "" {
		at = p.clock.Now().In(p.clock.Location).Format(time.DateTime)
	}
	return s, resolve.Meta{Provider: p.name, AsOf: latestAsOf(s), FetchedAt: at}, nil
}

func (p provider) fetchOnce(ctx context.Context, req resolve.Request, useStored bool) (market.MinuteSeries, []rawResponse, bool, error) {
	var (
		mu        sync.Mutex
		fresh     []rawResponse
		fromCache bool
	)
	rc := sources.Cache()
	if rc.Now == nil {
		rc.Now = p.clock.Now
	}
	collect := func(source, key string, fetch func(context.Context) ([]byte, error)) func(context.Context) ([]byte, error) {
		return func(ctx context.Context) ([]byte, error) {
			body, err := fetch(ctx)
			if err == nil && req.Settlement == resolve.Settled {
				mu.Lock()
				fresh = append(fresh, rawResponse{source, key, body})
				mu.Unlock()
			}
			return body, err
		}
	}
	ctx = market.WithRawRecorder(ctx, func(ctx context.Context, source, key string, fetch func(context.Context) ([]byte, error)) ([]byte, error) {
		if !useStored {
			return collect(source, key, fetch)(ctx)
		}
		fetched := false
		body, err := rc.Get(ctx, source, req.Key.Date, key, true, func(ctx context.Context) ([]byte, error) {
			fetched = true
			return collect(source, key, fetch)(ctx)
		}, func([]byte) bool { return false })
		if err == nil && !fetched {
			mu.Lock()
			fromCache = true
			mu.Unlock()
		}
		return body, err
	})
	s, err := p.fetch(ctx, req.Key.Subject, days)
	return s, fresh, fromCache, err
}

func latestAsOf(s market.MinuteSeries) string {
	if len(s.Rows) == 0 {
		return ""
	}
	last := s.Rows[len(s.Rows)-1]
	if at, ok := contract.NormalizeAsOf(last.Time+":00", last.Date, ""); ok {
		return at
	}
	return last.Date
}

// NewResolver 为分时注册各来源。
func NewResolver(clock resolve.Clock, store resolve.Store,
	tencent, eastmoney func(context.Context, string, int) (market.MinuteSeries, error),
	extra ...resolve.Provider[market.MinuteSeries]) *resolve.Resolver[market.MinuteSeries] {
	providers := []resolve.Provider[market.MinuteSeries]{
		provider{name: SourceTencent, prio: 1, clock: clock, fetch: tencent},
		provider{name: SourceEastmoney, prio: 3, clock: clock, fetch: eastmoney},
	}
	return resolve.New(Spec(clock), clock, store, 0, append(providers, extra...)...)
}

var (
	mu      sync.Mutex
	current *resolve.Resolver[market.MinuteSeries]
)

func defaultResolver() *resolve.Resolver[market.MinuteSeries] {
	mu.Lock()
	defer mu.Unlock()
	if current == nil {
		clock := resolve.SystemClock()
		current = NewResolver(clock, sources.Cache().Store, market.FetchTencentMinutes, market.FetchEastmoneyMinutes,
			newTickFlowProvider(clock), newTHSBoardProvider(clock), newBKBoardProvider(clock))
	}
	return current
}

// Use 替换当前解析器（测试用），返回还原函数。
func Use(r *resolve.Resolver[market.MinuteSeries]) func() {
	mu.Lock()
	old := current
	current = r
	mu.Unlock()
	return func() { mu.Lock(); current = old; mu.Unlock() }
}

// SessionDay 最近一个有分时的交易日：盘中是今天，开盘前 / 非交易日是前一交易日。
func SessionDay(clock resolve.Clock) string { return clock.SessionDay(finalizeAfter) }

// Get 取一个明确标的在 day 的分时信封。
func Get(ctx context.Context, code, day string) resolve.Envelope[market.MinuteSeries] {
	r := defaultResolver()
	if resolve.Offline(ctx) && sources.Cache().Store != nil {
		r = resolve.New(Spec(r.Clock), r.Clock, sources.Cache().Store, 0)
	}
	key := resolve.Key{Subject: minuteSubject(code), Date: day}
	if resolve.Offline(ctx) {
		stored, _ := r.StoredSubject(ctx, key.Subject, []string{day})
		if env, ok := stored[day]; ok {
			return env
		}
		return resolve.Envelope[market.MinuteSeries]{Key: key, Status: contract.StatusUnavailable}
	}
	return r.Resolve(ctx, key)
}

func minuteSubject(code string) string {
	if board, ok := contract.ParseTHSBoardCode(code); ok {
		return board
	}
	if bk, ok := contract.NormalizeBoardCode(code); ok {
		return bk
	}
	return strings.ToLower(strings.TrimSpace(code))
}

func sourceName(provider string) string {
	switch provider {
	case SourceEastmoney, SourceBKBoard:
		return market.TrendProviderEastmoney
	case SourceTencent:
		return market.TrendProviderTencent
	case SourceTickFlow:
		return "TickFlow"
	case SourceTHSBoard:
		return "同花顺"
	default:
		return provider
	}
}

var errUnavailable = errors.New("分时来源暂不可用")

func minuteError(env resolve.Envelope[market.MinuteSeries]) error {
	var details []string
	var seen []string
	for _, attempt := range env.Tried {
		if attempt.Detail == "" {
			continue
		}
		details = append(details, fmt.Sprintf("%s %s", sourceName(attempt.Provider), attempt.Detail))
		seen = append(seen, attempt.Detail)
	}
	for _, issue := range env.Issues {
		detail := resolve.IssueText([]contract.Issue{issue})
		if detail != "" && !slices.Contains(seen, detail) {
			details = append(details, detail)
		}
	}
	if len(details) == 0 {
		return errUnavailable
	}
	return errors.New(strings.Join(details, "；"))
}

func minuteUsable(env resolve.Envelope[market.MinuteSeries]) (usable, stale bool, err error) {
	switch env.Status {
	case contract.StatusOK:
		return len(env.Value.Rows) > 0, false, nil
	case contract.StatusPartial:
		if len(env.Value.Rows) > 0 {
			behind := slices.ContainsFunc(env.Issues, func(issue contract.Issue) bool { return issue.Code == issueMinuteLag })
			return true, behind, nil
		}
		return false, false, minuteError(env)
	case contract.StatusStale:
		if len(env.Value.Rows) > 0 {
			return true, true, nil
		}
		return false, false, errUnavailable
	default:
		return false, false, errUnavailable
	}
}

func incompleteIssueText(env resolve.Envelope[market.MinuteSeries]) string {
	if env.Status != contract.StatusPartial {
		return ""
	}
	var parts []string
	for _, iss := range env.Issues {
		if iss.Code == "minute_incomplete" && iss.Detail != "" {
			parts = append(parts, iss.Detail)
		}
	}
	return strings.Join(parts, "；")
}

// TwoMarketAmount 两市成交额：只取上证 sh000001、深证综指 sz399106 两条分时，同一交易日、同一分钟才累加。
// 概览、大盘温度、MCP（state / process / full 各视图）都用这一份；err 为 market.ErrTrendPreviousIncomplete 时只缺前一日。
func TwoMarketAmount(ctx context.Context) (market.AmountTrend, error) {
	amt, _, _, err := twoMarketAmountState(ctx, SessionDay(defaultResolver().Clock))
	return amt, err
}

func twoMarketAmountState(ctx context.Context, day string) (market.AmountTrend, bool, string, error) {
	var sh, sz resolve.Envelope[market.MinuteSeries]
	var wg sync.WaitGroup
	wg.Go(func() { sh = Get(ctx, market.ShanghaiCode, day) })
	wg.Go(func() { sz = Get(ctx, market.ShenzhenCompositeCode, day) })
	wg.Wait()
	shOK, shStale, shErr := minuteUsable(sh)
	szOK, szStale, szErr := minuteUsable(sz)
	if !shOK || !szOK {
		return market.AmountTrend{}, false, "", cmp.Or(shErr, szErr, errUnavailable)
	}
	provider := sourceName(sh.Provider)
	if sz.Provider != sh.Provider {
		provider += "、" + sourceName(sz.Provider)
	}
	fetchedAt := sh.FetchedAt
	if sz.FetchedAt > fetchedAt {
		fetchedAt = sz.FetchedAt
	}
	amt, err := market.TwoMarketAmountTrend(sh.Value, sz.Value, provider)
	if amt.PrevDate != "" {
		prevDay, _ := defaultResolver().Clock.PrevTradingDay(day)
		if amt.PrevDate != prevDay {
			amt.PrevDate, amt.Prev = "", nil
			amt.PrevTotal, amt.PrevAtNow, amt.DiffPct = 0, 0, 0
			if err == nil {
				err = market.ErrTrendPreviousIncomplete
			}
		}
	}
	if err == nil || errors.Is(err, market.ErrTrendPreviousIncomplete) {
		var partial []string
		if s := incompleteIssueText(sh); s != "" {
			partial = append(partial, s)
		}
		if s := incompleteIssueText(sz); s != "" {
			partial = append(partial, s)
		}
		if len(partial) > 0 {
			amt.TodayIncomplete = strings.Join(partial, "；")
			err = errors.New(amt.TodayIncomplete)
		}
	}
	return amt, shStale || szStale, fetchedAt, err
}

// FillOverviewAmount 给概览填两市成交额（TwoMarketAmount 那一份），带时点与来源；桌面与 MCP 共用这一处。
// 当日两市成交额有缺口或收盘未到尾点时，不把截断金额当成正常总额发布，并把原因写入 ov.Error；只缺前一日时仍正常展示当日总额。
func FillOverviewAmount(ctx context.Context, ov *market.MarketOverview) {
	amount, err := TwoMarketAmount(ctx)
	if err != nil && !errors.Is(err, market.ErrTrendPreviousIncomplete) {
		ov.AmountSH, ov.AmountSZ, ov.AmountTotal = nil, nil, nil
		ov.AmountAsOf, ov.AmountProvider = "", ""
		note := "两市成交额 " + err.Error()
		if ov.Error == "" {
			ov.Error = note
		} else {
			ov.Error += "；" + note
		}
		return
	}
	ov.AmountSH, ov.AmountSZ, ov.AmountTotal, ov.AmountAsOf = market.TwoMarketAmounts(amount)
	ov.AmountProvider = ""
	if ov.AmountTotal != nil {
		ov.AmountProvider = amount.Provider
	}
}

// FillOverviewAmountFromTrend 直接复用已算好的 MarketTrend.Amount 填充概览两市成交额，避免同一次调用重复计算两市成交额。
func FillOverviewAmountFromTrend(trend market.MarketTrend, ov *market.MarketOverview) {
	if trend.Amount.TodayIncomplete != "" {
		ov.AmountSH, ov.AmountSZ, ov.AmountTotal = nil, nil, nil
		ov.AmountAsOf, ov.AmountProvider = "", ""
		note := "两市成交额 " + trend.Amount.TodayIncomplete
		if ov.Error == "" {
			ov.Error = note
		} else if !strings.Contains(ov.Error, note) {
			ov.Error += "；" + note
		}
		return
	}
	ov.AmountSH, ov.AmountSZ, ov.AmountTotal, ov.AmountAsOf = market.TwoMarketAmounts(trend.Amount)
	ov.AmountProvider = ""
	if ov.AmountTotal != nil {
		ov.AmountProvider = trend.Amount.Provider
	}
}

// OverviewTrend 仅取上证 sh000001 与深证综指 sz399106（跳过其余 4 条未使用指数），供 prev_metric 等只需上证分时与两市成交额的视图复用。
func OverviewTrend(ctx context.Context) market.MarketTrend {
	return marketTrendForCodes(ctx, []string{market.ShanghaiCode})
}

// MarketTrend 大盘温度一屏：五个指数各取一次分时；两市成交额用 TwoMarketAmount（同一批分时，解析器内复用）。
// 盘中短时断网命中旧分时（StatusStale）时保留旧曲线、原日期与原取数时间，并透传 Stale 与 RetryError 触发重试。
func MarketTrend(ctx context.Context) market.MarketTrend {
	return marketTrendForCodes(ctx, market.TrendIndexCodes())
}

func marketTrendForCodes(ctx context.Context, codes []string) market.MarketTrend {
	r := defaultResolver()
	day := SessionDay(r.Clock)
	envs := make([]resolve.Envelope[market.MinuteSeries], len(codes))
	var out market.MarketTrend
	var amountStale bool
	var amountFetchedAt string
	var amountErr error
	var wg sync.WaitGroup
	for i, code := range codes {
		wg.Go(func() { envs[i] = Get(ctx, code, day) })
	}
	wg.Go(func() { out.Amount, amountStale, amountFetchedAt, amountErr = twoMarketAmountState(ctx, day) })
	wg.Wait()

	var errs, retry, providers []string
	for i, code := range codes {
		env := envs[i]
		usable, stale, err := minuteUsable(env)
		var it market.IndexTrend
		if usable && err == nil {
			it, err = market.IndexTrendFrom(env.Value, sourceName(env.Provider))
			if it.PrevDate != "" {
				prevDay, _ := r.Clock.PrevTradingDay(it.Date)
				if it.PrevDate != prevDay {
					it.PrevDate, it.PrevAtNowTime = "", ""
					it.PrevAtNow, it.PrevChangePctAtNow = nil, nil
				} else if earlier, _ := r.Clock.PrevTradingDay(prevDay); !slices.Contains(env.Value.Days(), earlier) {
					it.PrevChangePctAtNow = nil
				}
			}
		}
		if !usable || err != nil {
			note := fmt.Sprintf("%s %s", market.IndexName(code), cmp.Or(err, errUnavailable))
			errs, retry = append(errs, note), append(retry, note)
			continue
		}
		out.Indices = append(out.Indices, it)
		if it.Provider != "" && !slices.Contains(providers, it.Provider) {
			providers = append(providers, it.Provider)
		}
		if at, _ := contract.NormalizeAsOf(it.Points[len(it.Points)-1].Time+":00", it.Date, ""); at > out.AsOf {
			out.AsOf = at
		}
		if env.FetchedAt > out.FetchedAt {
			out.FetchedAt = env.FetchedAt
		}
		if stale {
			out.Stale = true
			note := fmt.Sprintf("%s %s", market.IndexName(code), minuteError(env))
			errs, retry = append(errs, note), append(retry, note)
		} else if msg := incompleteIssueText(env); msg != "" {
			errs, retry = append(errs, msg), append(retry, msg)
		}
	}
	if amountErr != nil {
		note := "两市成交额 " + amountErr.Error()
		errs = append(errs, note)
		if !errors.Is(amountErr, market.ErrTrendPreviousIncomplete) { // 只缺前一日：不算取数失败，不重试
			retry = append(retry, note)
		}
	}
	if amountStale {
		out.Stale = true
		note := "两市成交额 " + errUnavailable.Error()
		errs, retry = append(errs, note), append(retry, note)
	}
	if amountFetchedAt > out.FetchedAt {
		out.FetchedAt = amountFetchedAt
	}
	if a := out.Amount; a.TodayDate != "" && a.LastTime != "" {
		for _, p := range strings.Split(a.Provider, "、") {
			if p != "" && !slices.Contains(providers, p) {
				providers = append(providers, p)
			}
		}
		if at, _ := contract.NormalizeAsOf(a.LastTime+":00", a.TodayDate, ""); at > out.AsOf {
			out.AsOf = at
		}
	}
	out.Error, out.RetryError = strings.Join(errs, "；"), strings.Join(retry, "；")
	out.Provider = strings.Join(providers, "、")
	return out
}

// Sparks 自选小分时：每只证券取一次分时的最新一日；代码无效、超过单批上限、日期不是当前交易日都逐只写原因。
// 命中旧分时（StatusStale）时保留旧曲线、原交易日与原取数时间，并写 Stale 与 RetryError 供前端触发重试。
func Sparks(ctx context.Context, codes []string) market.MinuteSparks {
	r := defaultResolver()
	if resolve.Offline(ctx) && sources.Cache().Store != nil {
		r = resolve.New(Spec(r.Clock), r.Clock, sources.Cache().Store, 0)
	}
	day := SessionDay(r.Clock)
	out := market.MinuteSparks{Items: []market.MinuteSpark{}, Errors: map[string]string{}, TradeDate: day}
	seen := map[string]bool{}
	var jobs []string
	for _, raw := range codes {
		code := minuteSubject(raw)
		if code == "" || seen[code] {
			continue
		}
		seen[code] = true
		_, thsBoard := contract.ParseTHSBoardCode(code)
		_, bkBoard := contract.NormalizeBoardCode(code)
		switch {
		case !thsBoard && !bkBoard && !market.IsSparkCode(code):
			out.Errors[code] = "分时标的代码无效"
		case len(jobs) >= market.MinuteSparkLimit:
			out.Errors[code] = "超过单批上限，未取"
		default:
			jobs = append(jobs, code)
		}
	}
	items := make([]market.MinuteSpark, len(jobs))
	errs := make([]error, len(jobs))
	staleReasons := make([]error, len(jobs))
	var wg sync.WaitGroup
	for i, code := range jobs {
		wg.Go(func() {
			var env resolve.Envelope[market.MinuteSeries]
			if resolve.Offline(ctx) {
				var ok bool
				env, ok = r.LatestStored(ctx, resolve.Key{Subject: code, Date: day})
				if !ok {
					errs[i] = errUnavailable
					return
				}
				if env.Key.Date != day {
					env.Status = contract.StatusStale
					env.Layer = resolve.LayerStale
				}
			} else {
				env = Get(ctx, code, day)
			}
			usable, stale, err := minuteUsable(env)
			if !usable {
				errs[i] = minuteError(env)
				return
			}
			item, err := market.SparkFrom(env.Value, sourceName(env.Provider))
			if err != nil {
				errs[i] = err
				return
			}
			item.Stale = stale
			if stale {
				staleReasons[i] = minuteError(env)
			}
			item.FetchedAt = env.FetchedAt
			items[i] = item
		})
	}
	wg.Wait()
	var latestFetched string
	var retryReasons []string
	for i, code := range jobs {
		switch {
		case errs[i] != nil:
			out.Errors[code] = errs[i].Error()
			retryReasons = append(retryReasons, fmt.Sprintf("%s %s", code, errs[i].Error()))
		case !items[i].Stale && items[i].Date != day:
			msg := fmt.Sprintf("分时日期 %s 与当前交易日 %s 不一致", items[i].Date, day)
			out.Errors[code] = msg
			retryReasons = append(retryReasons, fmt.Sprintf("%s %s", code, msg))
		default:
			out.Items = append(out.Items, items[i])
			if items[i].FetchedAt > latestFetched {
				latestFetched = items[i].FetchedAt
			}
			if items[i].Stale {
				out.Stale = true
				retryReasons = append(retryReasons, fmt.Sprintf("%s %s", code, staleReasons[i]))
			}
		}
	}
	if len(retryReasons) > 0 {
		out.RetryError = strings.Join(retryReasons, "；")
	}
	out.FetchedAt = latestFetched
	if out.FetchedAt == "" {
		out.FetchedAt = r.Clock.Now().In(r.Clock.Location).Format(time.DateTime)
	}
	return out
}

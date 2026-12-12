// Package pools 短线四池数据集（涨停 / 炸板 / 跌停 / 昨涨停）——第一个迁到统一解析器的数据域。
//
// 取代旧的 resolvePoolSnapshot / readDailyPoolArchive / latestPoolArchive / loadPoolHistory /
// getLadderDay 等迷宫函数：来源顺序、定稿、缓存、补数全部交给 resolve。
//
// 来源（能力声明见 providers.go、live_list.go）：
//   - quotes.market+limit-rule：盘中主源，全市场实时行情按涨跌停规则算名单，同花顺盘中三池补细节
//   - ths-datacenter：同花顺三池，通达信盘后包或腾讯报价派生昨涨停池；收盘定稿主源，盘中第二
//   - eastmoney-push2ex（+同花顺涨停原因）：近 15 个交易日，备用
package pools

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/quotes"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

// DatasetID 定稿库里的数据集名。
const DatasetID = "pools.snapshot"

// Basis 口径：随结果透传给前端与模型。
const Basis = "盘中由全市场实时行情按涨跌停规则计算涨停、炸板、跌停与连板（前一交易日起的盘后包接链），同花顺盘中三池补封板细节，东财四池备用；收盘用同花顺三池并以当日通达信盘后包补齐成交额与涨跌幅等行情字段，昨涨停由前一交易日涨停名单与当日通达信盘后包计算，当日无成交（停牌）的不计入+code-v3"

const settledPoolsTimeout = 32 * time.Second

// Spec 四池数据集声明——口径、定稿时刻、缓存、预算、校验只在这里写一次。
func Spec() resolve.DatasetSpec[market.PoolSnapshot] {
	return resolve.DatasetSpec[market.PoolSnapshot]{
		ID:            DatasetID,
		Basis:         Basis,
		FinalizeAfter: market.TDXDailyFinalizeAfter,
		LiveTTL: func(p resolve.Phase) time.Duration {
			switch p {
			case resolve.PhaseLunch:
				return 5 * time.Minute
			case resolve.PhaseClosing:
				return 2 * time.Minute
			}
			return time.Minute
		},
		Budget:   settledPoolsTimeout + 12*time.Second,
		Lead:     settledPoolsTimeout,
		Validate: validate,
		Empty: func(req resolve.Request) market.PoolSnapshot {
			return market.PoolSnapshot{Date: compact(req.Key.Date)}
		},
	}
}

var coreKinds = []string{"ZT", "ZB", "DT", "YZT"}

// validate 日期必须对得上，四池全齐且盘中同花顺增补无错才算完整；
// 同花顺增补失败记为 partial，避免被解析器锁进内存 memo 导致自动重试空转（收盘定稿走 thsProvider 主源不受影响）。
func validate(req resolve.Request, snap market.PoolSnapshot) resolve.Verdict {
	want := compact(req.Key.Date)
	if snap.Date != want {
		return resolve.Verdict{Issues: []contract.Issue{{Code: "date_mismatch", Severity: contract.SeverityError,
			Detail: fmt.Sprintf("来源日期 %s 与请求交易日 %s 不符", snap.Date, want)}}}
	}
	var issues []contract.Issue
	usable, complete := 0, true
	for _, kind := range coreKinds {
		msg := snap.Errors[kind]
		if msg == "" {
			usable++
		} else {
			complete = false
			issues = append(issues, contract.Issue{Code: "pool_missing:" + kind, Severity: contract.SeverityWarn,
				Detail: market.PoolNameCN(kind) + "缺失：" + msg})
		}
	}
	if snap.Errors["THS"] != "" {
		complete = false
	}
	if req.Settlement == resolve.Settled && snap.SettledFallback {
		complete = false
		issues = append(issues, contract.Issue{
			Code:     "settled_fallback_unfinalized",
			Severity: contract.SeverityWarn,
			Detail:   "收盘定稿需同花顺三池与通达信盘后包核对，当前暂用回退来源（不覆盖旧定稿）",
		})
	}
	return resolve.Verdict{Usable: usable > 0, Complete: complete, Issues: issues}
}

// ---------------------------------------------------------------- 解析器单例

var (
	mu      sync.Mutex
	current *resolve.Resolver[market.PoolSnapshot]
)

// NewResolver 用指定依赖组装四池解析器（生产与测试共用一套组装逻辑）。
// 像 Excel：同花顺 / 东财原始返回与盘后包是输入列（sources 缓存），四池是公式列——算好存进同一个库，
// 公式（Basis）改了就用本地输入重算。
func NewResolver(clock resolve.Clock, get Getter, pace time.Duration) *resolve.Resolver[market.PoolSnapshot] {
	return resolve.New(Spec(), clock, sources.Cache().Store, pace,
		eastmoneyProvider{get: get, clock: clock},
		&quotesProvider{clock: clock, fetchTDX: func(ctx context.Context, day string) ([]market.TDXDailyRow, error) {
			return sources.TDXDay(ctx, day, true)
		}, liveQuotes: liveMarketQuotesState, prevDetails: thsProvider{get: get, clock: clock}.previousZT, details: []detailSource{
			{SourceTHS, func(ctx context.Context, req resolve.Request) (market.PoolSnapshot, map[string]bool, error) {
				return thsLists(ctx, cachedGet("ths.pools", req, get), compact(req.Key.Date))
			}},
			{SourceEastmoney, func(ctx context.Context, req resolve.Request) (market.PoolSnapshot, map[string]bool, error) {
				snap, err := market.FetchPoolsForDate(ctx, cachedGet("em.pools", req, get), compact(req.Key.Date), clock.Now())
				have := map[string]bool{}
				for _, kind := range []string{"ZT", "ZB", "DT"} {
					if err == nil && snap.Errors[kind] == "" {
						have[kind] = true
					}
				}
				return snap, have, err
			}},
		}},
		thsProvider{get: get, clock: clock, fetchTDX: func(ctx context.Context, day string) ([]market.TDXDailyRow, error) {
			return sources.TDXDay(ctx, day, true)
		}, liveQuotes: liveMarketQuotes},
	)
}

func defaultResolver() *resolve.Resolver[market.PoolSnapshot] {
	mu.Lock()
	defer mu.Unlock()
	if current == nil {
		current = NewResolver(resolve.SystemClock(), market.SourceJSONGet, 2*time.Second)
	}
	return current
}

// Use 替换解析器（测试用），返回还原函数。
func Use(r *resolve.Resolver[market.PoolSnapshot]) func() {
	mu.Lock()
	old := current
	current = r
	mu.Unlock()
	return func() {
		mu.Lock()
		current = old
		mu.Unlock()
	}
}

// ---------------------------------------------------------------- 对外入口

// Snapshot 某个交易日（YYYYMMDD / YYYY-MM-DD；空串 = 最新交易日）的四池。
// 返回旧结构 market.PoolSnapshot，并附上五态 Status / Issues / Basis。
func Snapshot(ctx context.Context, date string) market.PoolSnapshot {
	requested := strings.TrimSpace(date)
	env := defaultResolver().Resolve(ctx, resolve.Key{Date: requested})
	return toSnapshot(env, requested, ctx.Value(asFetchedKey{}) == nil)
}

type asFetchedKey struct{}

// AsFetched 让 Snapshot 按归档原样返回：空行业不用当前行业目录补值。
// 历史复盘用它，避免把今天的行业归属回填到过去的四池。
func AsFetched(ctx context.Context) context.Context {
	return context.WithValue(ctx, asFetchedKey{}, true)
}

// SettledOn only reads a complete finalized snapshot from local data, never online sources.
func SettledOn(ctx context.Context, day string) (market.PoolSnapshot, bool) {
	day = strings.TrimSpace(day)
	env, ok := defaultResolver().Cached(resolve.WithOffline(ctx), resolve.Key{Date: day})
	if !ok || env.Layer != resolve.LayerFrozen || env.Status != contract.StatusOK {
		return market.PoolSnapshot{}, false
	}
	return ToSnapshot(env, day), true
}

// ToSnapshot 信封 → 旧结构（兼容 Layer / Provider / Note / Errors 字段的现有消费者）。
func ToSnapshot(env resolve.Envelope[market.PoolSnapshot], requested string) market.PoolSnapshot {
	return toSnapshot(env, requested, true)
}

func toSnapshot(env resolve.Envelope[market.PoolSnapshot], requested string, enrich bool) market.PoolSnapshot {
	snap := env.Value
	var ztIndustryChanged bool
	if enrich {
		snap.ZT, ztIndustryChanged = enrichPoolIndustryCopy(snap.ZT)
		snap.ZB, _ = enrichPoolIndustryCopy(snap.ZB)
		snap.DT, _ = enrichPoolIndustryCopy(snap.DT)
		snap.YZT, _ = enrichPoolIndustryCopy(snap.YZT)
	}
	snap.RequestedDate = requested
	snap.Status, snap.Issues, snap.Basis = env.Status, env.Issues, env.Basis
	if env.Provider != "" {
		snap.Provider = env.Provider
	}
	if env.FetchedAt != "" {
		snap.FetchedAt = env.FetchedAt
	}
	// 旧前端只认 live / frozen：陈旧值的「陈旧」由 Status=stale 表达，Layer 仍写来源层。
	switch env.Layer {
	case resolve.LayerFrozen:
		snap.Layer = "frozen"
	case resolve.LayerLive, resolve.LayerMemo, resolve.LayerStale:
		snap.Layer = "live"
	}
	if snap.Date == "" && env.Key.Date != "" && env.Status != contract.StatusUnavailable {
		snap.Date = compact(env.Key.Date)
	}
	snap.Note = strings.Trim(strings.Join([]string{snap.Note, resolve.IssueText(env.Issues)}, " "), " ")
	if env.Status == contract.StatusUnavailable {
		if snap.Errors == nil {
			snap.Errors = map[string]string{}
		}
		snap.Errors["date"] = resolve.IssueText(env.Issues)
		snap.Date = ""
		snap.Derived = nil
	} else {
		// 兼容旧定稿归档补算新增计数与衍生读数，并在行业表二次补齐后刷新行业榜（副本操作，不改缓存）。
		market.EnsurePoolSnapshotDerived(&snap, ztIndustryChanged)
	}
	return snap
}

// LadderDays 最近 days 个交易日的连板天梯（最新在前）。每天各自解析：已定稿日读库，缺的在预算内在线取。
func LadderDays(ctx context.Context, days int) ([]market.LadderDay, map[string]string) {
	return LadderDaysEndingAt(ctx, "", days)
}

// LadderDaysEndingAt 截至 endDay（含，YYYY-MM-DD；为空时取最新交易日）的最近 days 个交易日连板天梯（最新在前）。
func LadderDaysEndingAt(ctx context.Context, endDay string, days int) ([]market.LadderDay, map[string]string) {
	r := defaultResolver()
	clock := r.Clock.ForContext(ctx)
	errs := map[string]string{}
	latest, err := clock.LatestDay()
	if err != nil && strings.TrimSpace(endDay) == "" {
		errs["trade_dates"] = err.Error()
		return nil, errs
	}
	if raw := strings.TrimSpace(endDay); raw != "" {
		parsed, pErr := clock.ParseDay(raw)
		if pErr != nil {
			errs["trade_dates"] = pErr.Error()
			return nil, errs
		}
		cutoff := parsed.Format(resolve.DateLayout)
		if latest == "" || cutoff < latest {
			latest = cutoff
		}
	}
	dates, err := clock.TradingDaysBack(latest, days)
	if err != nil {
		errs["trade_dates"] = err.Error()
	}
	out := make([]market.LadderDay, len(dates))
	var wg sync.WaitGroup
	var emu sync.Mutex
	sem := make(chan struct{}, 4)
	for i, day := range dates {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			env := r.Resolve(ctx, resolve.Key{Date: day})
			snap := ToSnapshot(env, compact(day))
			if msg := firstError(snap, "ZT"); msg != "" {
				emu.Lock()
				errs[compact(day)] = msg
				emu.Unlock()
				return
			}
			provider := snap.Provider
			switch provider {
			case SourceTHSTDX, SourceTHSLive:
				provider = SourceTHS
			case market.ProviderBoth:
				provider = market.ProviderEastmoney
			}
			steps := market.PoolLadder(snap.ZT)
			dayRow := market.LadderDay{Date: compact(day), Total: len(snap.ZT), Steps: steps,
				Layer: snap.Layer, Provider: provider, FetchedAt: snap.FetchedAt}
			dayRow.MaxBoard, dayRow.LianBan = market.LadderDayMetrics(dayRow)
			out[i] = dayRow
		}()
	}
	wg.Wait()
	kept := out[:0]
	for _, d := range out {
		if d.Date != "" {
			kept = append(kept, d)
		}
	}
	return kept, errs
}

func firstError(snap market.PoolSnapshot, kind string) string {
	if snap.Status == contract.StatusUnavailable || snap.Status == contract.StatusEmpty {
		if msg := snap.Errors["date"]; msg != "" {
			return msg
		}
		return "当日没有四池数据"
	}
	return snap.Errors[kind]
}

// HistoryDay 一个交易日的四池计数（历史分位用）。
type HistoryDay struct {
	Date   string // YYYY-MM-DD
	Counts market.PoolCounts
	Errors map[string]string
}

// History 截至 maxDay（含）最近 limit 个交易日的四池计数。
// 准备模式同步取数，普通在线调用把缺口交给后台补数。
func History(ctx context.Context, maxDay string, limit int) ([]HistoryDay, string) {
	r := defaultResolver()
	clock := r.Clock.ForContext(ctx)
	end, err := clock.ParseDay(maxDay)
	if err != nil {
		return nil, err.Error()
	}
	dates, err := clock.TradingDaysBack(end.Format(resolve.DateLayout), limit)
	if err != nil && len(dates) == 0 {
		return nil, "交易日历不可用：" + err.Error()
	}
	got, missing := localSnapshots(ctx, r, dates)
	fill := sources.Writable() && !resolve.Offline(ctx) && !resolve.Preparing(ctx)
	if resolve.Preparing(ctx) {
		fetched := make([]resolve.Envelope[market.PoolSnapshot], len(missing))
		var wg sync.WaitGroup
		sem := make(chan struct{}, 4)
		for i, key := range missing {
			wg.Go(func() {
				select {
				case sem <- struct{}{}:
					defer func() { <-sem }()
					fetched[i] = r.Resolve(ctx, key)
				case <-ctx.Done():
				}
			})
		}
		wg.Wait()
		for i, env := range fetched {
			if env.Status == contract.StatusOK || env.Status == contract.StatusPartial {
				got[missing[i].Date] = env
			}
		}
	} else if fill {
		r.Backfill.Enqueue(missing...)
	}
	out := make([]HistoryDay, 0, len(got))
	var gaps []string
	requireComplete := resolve.Preparing(ctx) || resolve.Offline(ctx)
	for i := len(dates) - 1; i >= 0; i-- { // 升序输出
		env, ok := got[dates[i]]
		if !ok || (requireComplete && env.Status != contract.StatusOK) {
			gaps = append(gaps, dates[i])
		}
		if !ok || !env.HasValue() {
			continue
		}
		out = append(out, HistoryDay{Date: dates[i], Counts: env.Value.Counts, Errors: env.Value.Errors})
	}
	if len(gaps) > 0 || len(out) < limit {
		note := fmt.Sprintf("四池历史 %d/%d 个交易日", len(dates)-len(gaps), limit)
		if len(gaps) > 0 && limit <= 30 {
			note += "，缺 " + strings.Join(gaps, "、")
		}
		if fill {
			note += "，缺口已加入后台补数"
		}
		return out, note
	}
	return out, ""
}

// localSnapshots 只用本地原始数据现算这些交易日的四池；算不出来的（本地还没有原始返回）作为补数键返回。
func localSnapshots(ctx context.Context, r *resolve.Resolver[market.PoolSnapshot], dates []string) (map[string]resolve.Envelope[market.PoolSnapshot], []resolve.Key) {
	clock := r.Clock.ForContext(ctx)
	got := make(map[string]resolve.Envelope[market.PoolSnapshot], len(dates))
	var missing []resolve.Key
	for _, d := range dates {
		key := resolve.Key{Dataset: DatasetID, Date: d}
		env, ok := r.Cached(ctx, key)
		if ok {
			got[d] = env
		}
		if s, _ := clock.SettlementOf(d, r.Spec.FinalizeAfter); s == resolve.Settled && (!ok || env.Status == contract.StatusPartial) {
			missing = append(missing, key)
		}
	}
	return got, missing
}

// Prefetch 确保这些交易日（YYYY-MM-DD / YYYYMMDD）的原始数据在本地：已有的跳过，缺的加入后台补数。不阻塞。
func Prefetch(ctx context.Context, dates []string) {
	r := defaultResolver()
	norm := make([]string, 0, len(dates))
	for _, d := range dates {
		if t, err := r.Clock.ParseDay(d); err == nil {
			norm = append(norm, t.Format(resolve.DateLayout))
		}
	}
	if _, missing := localSnapshots(ctx, r, norm); sources.Writable() {
		r.Backfill.EnqueueFor(ctx, missing...)
	}
}

// ProbeResult 单个来源对某一交易日的原始表现（排障与实网验收用，不写定稿库）。
type ProbeResult struct {
	Source   string            `json:"source"`
	Supports bool              `json:"supports"`
	Age      int               `json:"trading_age"`      // 距今交易日数（判断是否超出来源能力声明的深度）
	Status   string            `json:"status,omitempty"` // ok | partial | empty | invalid | error
	Error    string            `json:"error,omitempty"`
	Millis   int64             `json:"ms"`
	Provider string            `json:"provider,omitempty"`
	Counts   market.PoolCounts `json:"counts"`
	Errors   map[string]string `json:"errors,omitempty"`
	Issues   []contract.Issue  `json:"issues,omitempty"`
	SampleZT *market.PoolStock `json:"sample_zt,omitempty"` // 涨停池第一只（核对字段映射）
	SampleZB *market.PoolStock `json:"sample_zb,omitempty"`
	// 已收盘日同花顺结果附带：与东财昨涨停名单的差异及每只的原因（由盘后包判定）。
	YZTDiff      []YZTDiff `json:"yzt_diff,omitempty"`
	YZTDiffError string    `json:"yzt_diff_error,omitempty"`
}

// Probe 逐个来源直接取 date 的四池（不走缓存、不写库、不熔断），用于核对来源与字段映射。
// source 为空 = 全部来源。force = 能力声明不支持也照样请求（用于实测来源的真实回溯边界，再据此修改 Capability）。
func Probe(ctx context.Context, date, source string, force bool) ([]ProbeResult, error) {
	r := defaultResolver()
	t, err := r.Clock.ParseDay(date)
	if err != nil {
		return nil, err
	}
	day := t.Format(resolve.DateLayout)
	settlement, _ := r.Clock.SettlementOf(day, r.Spec.FinalizeAfter)
	req := resolve.Request{Key: resolve.Key{Dataset: DatasetID, Date: day}, Settlement: settlement, Age: r.Clock.TradingAge(day)}
	var out []ProbeResult
	snaps := map[string]*market.PoolSnapshot{}
	for _, p := range r.Providers {
		if source != "" && p.Name() != source {
			continue
		}
		res := ProbeResult{Source: p.Name(), Age: req.Age}
		cap, ok := p.Supports(req)
		res.Supports = ok
		if !ok && force {
			cap = resolve.Capability{Timeout: r.Spec.Budget}
		}
		if !ok && !force {
			out = append(out, res)
			continue
		}
		pctx, cancel := context.WithTimeout(ctx, max(cap.Timeout, r.Spec.Budget))
		start := r.Clock.Now()
		snap, meta, err := p.Fetch(pctx, req)
		cancel()
		res.Millis = r.Clock.Now().Sub(start).Milliseconds()
		if err != nil {
			res.Status, res.Error = "error", err.Error()
			out = append(out, res)
			continue
		}
		verdict := r.Spec.Validate(req, snap)
		switch {
		case !verdict.Usable:
			res.Status = "invalid"
		case verdict.Empty:
			res.Status = "empty"
		case verdict.Complete:
			res.Status = "ok"
		default:
			res.Status = "partial"
		}
		snaps[p.Name()] = &snap
		res.Provider, res.Counts, res.Errors = meta.Provider, snap.Counts, snap.Errors
		res.Issues = append(meta.Issues, verdict.Issues...)
		if len(snap.ZT) > 0 {
			res.SampleZT = &snap.ZT[0]
		}
		if len(snap.ZB) > 0 {
			res.SampleZB = &snap.ZB[0]
		}
		out = append(out, res)
	}
	for i := range out {
		if out[i].Source == SourceTHS {
			probeYZTDiff(ctx, r, req, &out[i], snaps[SourceTHS], snaps[SourceEastmoney])
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("没有名为 %q 的来源（可选：%s / %s）", source, SourceEastmoney, SourceTHS)
	}
	return out, nil
}

// StoredSnapshots 只用本地原始数据：截至最近交易日的 n 个交易日里能现算出来的四池（键为 YYYY-MM-DD）。
// 不发网络请求、不补数，供覆盖率盘点使用。dates 为被检查的交易日（新到旧）。
func StoredSnapshots(ctx context.Context, n int) (dates []string, got map[string]market.PoolSnapshot, err error) {
	r := defaultResolver()
	ctx = resolve.WithOffline(ctx)
	clock := r.Clock.ForContext(ctx)
	latest, err := clock.LatestDay()
	if err != nil {
		return nil, nil, err
	}
	dates, err = clock.TradingDaysBack(latest, n)
	if err != nil && len(dates) == 0 {
		return nil, nil, err
	}
	if sources.Cache().Store == nil {
		return dates, nil, resolve.ErrNoStore
	}
	got = make(map[string]market.PoolSnapshot, len(dates))
	for _, d := range dates {
		if env, ok := r.Cached(ctx, resolve.Key{Dataset: DatasetID, Date: d}); ok {
			got[d] = ToSnapshot(env, compact(d))
		}
	}
	return dates, got, nil
}

// TradingDaysBefore 严格早于 date（YYYY-MM-DD）的最近 n 个交易日（新到旧），用四池解析器同一个时钟与日历。
func TradingDaysBefore(date string, n int) ([]string, error) {
	r := defaultResolver()
	prev, err := r.Clock.PrevTradingDay(date)
	if err != nil {
		return nil, err
	}
	return r.Clock.TradingDaysBack(prev, n)
}

func enrichPoolIndustryCopy(rows []market.PoolStock) ([]market.PoolStock, bool) {
	if len(rows) == 0 {
		return rows, false
	}
	need := false
	for i := range rows {
		if strings.TrimSpace(rows[i].Industry) == "" {
			need = true
			break
		}
	}
	if !need {
		return rows, false
	}
	out := append([]market.PoolStock(nil), rows...)
	changed := false
	for i := range out {
		if strings.TrimSpace(out[i].Industry) != "" {
			continue
		}
		if ind := market.LookupStockIndustry(out[i].Code); ind != "" {
			out[i].Industry = ind
			changed = true
		}
	}
	if !changed {
		return rows, false
	}
	return out, true
}

// liveMarketQuotesState 同 liveMarketQuotes，但把行情是否完整原样交给调用方判断（盘中名单要求全市场行情完整）。
func liveMarketQuotesState(ctx context.Context) ([]market.MarketSnapshotRow, market.QuotesState, error) {
	q, st := quotes.GetFresh(ctx)
	if len(q.Rows) == 0 {
		return nil, st, errors.New(firstNonEmptyText(st.Error, "全市场行情暂不可用"))
	}
	return q.Rows, st, nil
}

// liveMarketQuotes 盘中昨涨停与三池补列的今价：等待本轮共享行情刷新（WithFresh），不把过期缓存当实时现价。
func liveMarketQuotes(ctx context.Context) ([]market.MarketSnapshotRow, bool, error) {
	q, st := quotes.GetFresh(ctx)
	if len(q.Rows) == 0 {
		return nil, false, errors.New(firstNonEmptyText(st.Error, "全市场行情暂不可用"))
	}
	return q.Rows, st.Stale, nil
}

func firstNonEmptyText(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

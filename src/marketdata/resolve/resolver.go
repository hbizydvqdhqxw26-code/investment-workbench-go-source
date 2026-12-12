package resolve

import (
	"context"
	"encoding/json"
	"sort"
	"sync"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"

	"golang.org/x/sync/singleflight"
)

// Resolver 一个数据集的解析器。业务入口只调用 Resolve / Cached / Stored / Backfill。
//
// 像 Excel：输入列是在线源的原始返回（RawCache，存下就不变）；公式列是结果，入库时算好存进 Store，
// 并记着是哪版公式（Spec.Basis）算的。同一版公式直接读；公式改了，用本地输入重算并覆盖，不重新下载。
type Resolver[T any] struct {
	Spec      DatasetSpec[T]
	Providers []Provider[T]
	Store     Store // 可为 nil：结果读时现算的数据集不存结果
	Clock     Clock
	Breaker   *Breaker // nil 用 DefaultBreaker
	Backfill  *Backfiller

	flight      singleflight.Group
	memoMu      sync.Mutex
	memo        map[string]memoEntry[T]
	settled     map[string]Envelope[T]     // 收盘日的完整结果：本进程内不再变
	partialMemo map[string]partialEntry[T] // 未完整 partial 的短暂防抖冷却（盘中 1s 防同刻重复击穿，不覆盖完好 memo，不阻塞 2s+ 自动重试）

	draftMu  sync.Mutex
	draftDay string
	drafts   map[Key]*draftWrite
}

type memoEntry[T any] struct {
	env   Envelope[T]
	at    time.Time
	phase Phase
}

// livePartialCooldown absorbs same-instant multi-consumer bursts (e.g. two panels
// reading the same partial dataset back-to-back) while staying strictly shorter
// than frontend retry backoff (2s) so automatic retries always re-query upstream.
const livePartialCooldown = time.Second

type partialEntry[T any] struct {
	env   Envelope[T]
	at    time.Time
	phase Phase
}

// New 构造解析器并挂上补数队列（pace = 两次补数请求最小间隔）。
func New[T any](spec DatasetSpec[T], clock Clock, store Store, pace time.Duration, providers ...Provider[T]) *Resolver[T] {
	r := &Resolver[T]{Spec: spec, Providers: providers, Store: store, Clock: clock,
		memo: map[string]memoEntry[T]{}, settled: map[string]Envelope[T]{}, partialMemo: map[string]partialEntry[T]{}}
	r.Backfill = NewBackfiller(pace, func(ctx context.Context, key Key) { r.Resolve(WithFresh(ctx), key) })
	return r
}

func (r *Resolver[T]) breaker() *Breaker {
	if r.Breaker != nil {
		return r.Breaker
	}
	return DefaultBreaker
}

type freshKey struct{}

// WithFresh 标记盘中缓存过期时等待本轮共享刷新完成（不走 SWR 返回旧观测）。
// 同阶段未过期的 memo 与并发 singleflight 仍照常复用，避免重复回源。
func WithFresh(ctx context.Context) context.Context {
	return context.WithValue(ctx, freshKey{}, true)
}

func fresh(ctx context.Context) bool {
	v, _ := ctx.Value(freshKey{}).(bool)
	return v
}

// Resolve 解析一个 Key。Date 为空表示「最新交易日」。回源有独立预算，调用方可以随时取消等待。
func (r *Resolver[T]) Resolve(ctx context.Context, key Key) (resultEnvelope Envelope[T]) {
	key.Dataset = r.Spec.ID
	defer func() { recordEnvelope(ctx, key, resultEnvelope) }()
	env := Envelope[T]{Key: key, Basis: r.Spec.Basis}
	cancelled := func(err error) Envelope[T] {
		env.Status = contract.StatusUnavailable
		env.Issues = append(env.Issues, issue("request_cancelled", contract.SeverityInfo, "取数等待已结束：%v", err))
		return env
	}
	if err := ctx.Err(); err != nil {
		return cancelled(err)
	}
	clock := r.Clock.ForContext(ctx)
	now := clock.Now()
	clock.Now = func() time.Time { return now }
	if key.Date == "" {
		day, err := clock.LatestDay()
		if err != nil {
			env.Status = contract.StatusUnavailable
			env.Issues = append(env.Issues, issue("calendar_unavailable", contract.SeverityError, "无法确定最近交易日：%v", err))
			return env
		}
		key.Date = day
	} else if t, err := clock.ParseDay(key.Date); err == nil {
		key.Date = t.Format(DateLayout)
	} else {
		env.Status = contract.StatusUnavailable
		env.Issues = append(env.Issues, issue("invalid_date", contract.SeverityError, "%v", err))
		return env
	}
	env.Key = key
	if err := ctx.Err(); err != nil {
		return cancelled(err)
	}
	settlement, known := clock.SettlementOf(key.Date, r.Spec.FinalizeAfter)
	phase := clock.PhaseAt(r.Spec.FinalizeAfter)
	flightKey := string(settlement) + ":" + string(phase) + ":" + key.String()
	var stale Envelope[T]
	serveStale := false
	if Offline(ctx) {
		flightKey = "offline:" + flightKey
	} else if ForceRefresh(ctx) {
		flightKey = "force:" + flightKey
	} else if BypassMemo(ctx) {
		flightKey = "bypass:" + flightKey
	} else if settlement == Live || (settlement == Settled && r.Spec.DraftOnly) {
		if cached, ok := r.memoGet(key, phase, r.Spec.ttl(phase)); ok {
			return cached
		}
		if !fresh(ctx) {
			if cached, ok := r.livePartialGet(key, phase, livePartialCooldown); ok {
				return cached
			}
		}
		// Closing readers can write observations to daily collectors. Require
		// a closing observation before reusing a memo in that phase.
		if settlement == Live && !fresh(ctx) {
			if last, ok := r.liveSWRLast(key, phase); ok {
				stale, serveStale = last, true
			}
		}
	}
	// Cold readers and background refreshes for the same phase share one flight.
	result := r.flight.DoChan(flightKey, func() (any, error) {
		// The dataset owns the shared fetch. Each caller owns only its wait.
		work, cancel := context.WithTimeout(context.WithoutCancel(ctx), r.Spec.budget())
		defer cancel()
		return r.resolve(work, key, settlement, phase, known, clock), nil
	})
	if serveStale {
		stale.Layer, stale.Tried = LayerMemo, nil
		return stale
	}
	select {
	case out := <-result:
		return out.Val.(Envelope[T])
	case <-ctx.Done():
		return cancelled(ctx.Err())
	}
}

func (r *Resolver[T]) storedComplete(req Request, out Envelope[T]) (bool, []contract.Issue) {
	if r.Spec.Validate == nil {
		return true, nil
	}
	v := r.Spec.Validate(req, out.Value)
	return v.Usable && (v.Complete || v.Empty), v.Issues
}

func (r *Resolver[T]) resolve(ctx context.Context, key Key, settlement Settlement, phase Phase, known bool, clk Clock) Envelope[T] {
	env := Envelope[T]{Key: key, Basis: r.Spec.Basis}
	if !known {
		env.Issues = append(env.Issues, issue("calendar_unknown", contract.SeverityWarn, "交易日历不可用，按交易日处理"))
	}
	req := Request{
		Key:        key,
		Settlement: settlement,
		Phase:      phase,
		Age:        clk.TradingAge(key.Date),
		Today:      clk.Today(),
	}
	if r.Spec.SessionSnapshot {
		latest, err := clk.ForContext(ctx).LatestDay()
		req.LatestSession = err == nil && key.Date == latest
	}
	// Read an existing finalized record first. Without one, a current snapshot
	// first observed after midnight is a session preview, not yesterday's archive.
	preview := req.LatestSession && settlement == Settled && key.Date != req.Today
	switch settlement {
	case FutureDay:
		env.Status = contract.StatusUnavailable
		env.Issues = append(env.Issues, issue("future_date", contract.SeverityError, "请求日期 %s 晚于今天", key.Date))
		return env
	case NoSession, BeforeOpen:
		if r.Spec.Empty != nil {
			env.Value = r.Spec.Empty(req)
		}
		env.Status, env.Layer = contract.StatusEmpty, LayerLive
		reason := "非交易日"
		if settlement == BeforeOpen {
			reason = "今日尚未开盘"
		}
		env.Issues = append(env.Issues, issue(string(settlement), contract.SeverityInfo, "%s %s", key.Date, reason))
		return env
	}

	forceRefresh := ForceRefresh(ctx)
	bypassMemo := BypassMemo(ctx)
	var prevSettled *Envelope[T]
	switch settlement {
	case Live:
		if (!forceRefresh && !bypassMemo) || Offline(ctx) {
			if cached, ok := r.memoGet(key, phase, r.Spec.ttl(phase)); ok {
				return cached
			}
			if !Offline(ctx) && !fresh(ctx) {
				if cached, ok := r.livePartialGet(key, phase, livePartialCooldown); ok {
					return cached
				}
			}
		}
	case Settled:
		if out, ok := r.settledGet(key); ok && !r.Spec.DraftOnly {
			if okValid, _ := r.storedComplete(req, out); okValid {
				if !forceRefresh {
					return out
				}
				prevSettled = &out
			}
		}
	}
	var stored *Record
	var storedInvalidIssues []contract.Issue
	repairStored := false
	// Live hits avoid reading an earlier snapshot from SQLite on every refresh.
	if settlement == Settled && r.Store != nil && !r.Spec.DraftOnly {
		if rec, ok, err := r.Store.Get(ctx, key); err == nil && ok {
			if rec.Finalized && rec.Basis == r.Spec.Basis { // 同一版公式算的也须通过当前完整性校验才直接用
				if out, ok := r.fromRecord(rec, LayerFrozen); ok {
					if okValid, issues := r.storedComplete(req, out); okValid {
						if !forceRefresh {
							out.Issues = append(env.Issues, out.Issues...)
							r.settledPut(key, out)
							return out
						}
					} else {
						repairStored = true
						storedInvalidIssues = issues
					}
				}
			}
			stored = &rec
		}
	}
	if settlement == Settled && r.Store != nil && !r.Spec.DraftOnly && !forceRefresh && !repairStored {
		if out, ok := r.recomputeFromLocal(ctx, req); ok {
			out.Issues = append(env.Issues, out.Issues...)
			return out
		}
	}
	fetchCtx := ctx
	if repairStored && !Offline(ctx) {
		fetchCtx = WithForceRefresh(ctx)
	}
	if settlement == Settled && !Offline(ctx) && !fresh(ctx) && !ForceRefresh(fetchCtx) && !bypassMemo && r.Spec.SettledPartialTTL > 0 {
		if cached, ok := r.settledPartialGet(key, r.Spec.SettledPartialTTL); ok {
			return cached
		}
	}
	if preview {
		if !Offline(ctx) && !forceRefresh && !bypassMemo && !fresh(ctx) {
			if cached, ok := r.memoGet(key, phase, r.Spec.ttl(phase)); ok {
				return cached
			}
		}
		req.Settlement = Live
		req.LatestSession = !Offline(ctx)
	}
	best, cands, tried, diagnostics := r.fetchBest(fetchCtx, req)
	env.Tried = append(env.Tried, tried...)
	env.Issues = append(env.Issues, diagnostics...)

	if best != nil {
		if settlement == Settled && r.Spec.Merge != nil {
			var prev *Envelope[T]
			if stored != nil {
				if out, ok := r.fromRecord(*stored, LayerFrozen); ok && out.Key.Date == key.Date {
					prev = &out
				}
			} else if prevSettled != nil && prevSettled.Key.Date == key.Date {
				prev = prevSettled
			}
			if prev != nil {
				merged := r.Spec.Merge(req, prev.Value, best.value)
				v := r.Spec.Validate(req, merged)
				if v.Usable {
					best.value = merged
					best.verdict = v
					switch {
					case v.Empty:
						best.kind = "empty"
					case v.Complete:
						best.kind = "ok"
					default:
						best.kind = "partial"
					}
				}
			}
		}
		env.Value, env.Provider, env.AsOf, env.FetchedAt = best.value, best.meta.Provider, best.meta.AsOf, best.meta.FetchedAt
		if env.Provider == "" {
			env.Provider = cands[best.idx].provider.Name()
		}
		env.Layer = LayerLive
		env.Issues = append(env.Issues, best.meta.Issues...)
		env.Issues = append(env.Issues, best.verdict.Issues...)
		if preview {
			env.Issues = append(env.Issues, issue("session_preview", contract.SeverityInfo, "%s 获取的最新会话 %s 实时截面，仅用于预览", req.Today, key.Date))
		}
		complete := best.kind == "ok" || best.kind == "empty"
		switch best.kind {
		case "empty":
			env.Status = contract.StatusEmpty
		case "ok":
			env.Status = contract.StatusOK
		default:
			env.Status = contract.StatusPartial
		}
		switch req.Settlement {
		case Settled:
			if r.Spec.DraftOnly {
				if !Offline(ctx) && key.Date == req.Today {
					if complete {
						r.memoPut(key, phase, env)
					} else {
						r.livePartialPut(key, phase, env)
					}
				}
				return env
			}
			writable := Writable(r.Store)
			var writeErr error
			if writable {
				writeErr = r.put(fetchCtx, env, complete)
			}
			if writeErr != nil {
				env.Issues = append(env.Issues, issue("archive_write_failed", contract.SeverityWarn, "本轮结果未写入本地归档：%v", writeErr))
				return env
			}
			if complete {
				r.settledPut(key, env)
				if writable || r.Store == nil {
					committed := env
					committed.Layer = LayerFrozen
					notifyCommit(committed)
				}
			} else {
				if !Offline(ctx) && r.Spec.SettledPartialTTL > 0 {
					r.settledPartialPut(key, env)
				}
				if writable && (stored == nil || stored.Basis != env.Basis ||
					stored.Status != env.Status || stored.AsOf != env.AsOf || stored.Provider != env.Provider) {
					// Expose a newly available draft. Repeated reads of the same
					// provisional close must not keep waking another online read.
					notifyCommit(env)
				}
			}
		case Live:
			if !Offline(ctx) && r.Clock.PhaseAt(r.Spec.FinalizeAfter) == phase {
				// Keep the intraday draft while the post-close observation awaits finalization.
				// writeDraft refuses to downgrade a previously complete draft with a partial observation.
				if !preview {
					r.writeDraft(ctx, env)
				}
				// Only complete live observations (ok/empty) enter full-TTL memo and fire commit wakes.
				// StatusPartial gets only a 1s anti-burst entry in partialMemo so automatic retries (2s+)
				// and BypassMemo refreshes always hit upstream, while earlier complete memo stays intact.
				if complete {
					r.memoPut(key, phase, env)
					if !preview {
						notifyCommit(env)
					}
				} else {
					r.livePartialPut(key, phase, env)
				}
			}
		}
		return env
	}

	// 全部失败：有旧值给旧值（stale），没有就 unavailable。原因写进 Issues，不伪装成空。
	down := issue("providers_failed", contract.SeverityError, "所有来源均不可用")
	if len(cands) == 0 {
		down = issue("no_provider", contract.SeverityError, "没有能提供 %s %s 的来源（或全部熔断中）", r.Spec.ID, key.Date)
	}
	stale := func(out Envelope[T]) Envelope[T] {
		out.Status, out.Layer, out.Tried = contract.StatusStale, LayerStale, env.Tried
		out.Issues = append(append(env.Issues, out.Issues...), down)
		return out
	}
	isToday := key.Date == req.Today
	// DraftOnly datasets (e.g. anomaly.changes) never finalize; after midnight or on
	// weekends their LatestSession date differs from calendar Today, yet the draft
	// stored under exact key.Date remains the last closing observation to fall back to.
	allowDraftFallback := isToday || r.Spec.DraftOnly
	if last, ok := r.latestInMemory(key); ok && (allowDraftFallback || (preview && !Offline(ctx))) {
		return stale(last)
	}
	if r.Store != nil {
		// A source timeout must leave enough time to read the local fallback.
		local, cancel := context.WithTimeout(context.WithoutCancel(ctx), r.Spec.budget())
		defer cancel()
		if allowDraftFallback {
			if rec, ok, err := r.Store.GetDraft(local, key); err == nil && ok {
				if rec.Basis == r.Spec.Basis {
					if out, valid := r.fromRecord(rec, LayerStale); valid {
						return stale(out)
					}
				}
			}
		}
		if stored == nil && settlement == Live && !r.Spec.DraftOnly {
			if rec, ok, err := r.Store.Get(local, key); err == nil && ok {
				stored = &rec
			}
		}
		if stored != nil && (stored.Finalized || (!stored.IntradayDraft && stored.Basis == r.Spec.Basis)) {
			if out, ok := r.fromRecord(*stored, LayerStale); ok {
				out.Issues = append(out.Issues, storedInvalidIssues...)
				return stale(out)
			}
		}
	}
	env.Status = contract.StatusUnavailable
	env.Issues = append(env.Issues, down)
	return env
}

// Cached 只用本地已有的东西得到某个收盘日的结果，不发网络请求：先看本进程记住的结果与 Store，
// 再按优先级让来源在离线模式下（WithOffline，RawCache 只读本地）现算。完全算不出来返回 false；只算出一部分时
// 返回 Status=partial 的结果（不记住）。两种情况都由调用方放进补数。
// 历史分位、覆盖统计等一次读几百天的地方用它，缺的日子交给 Backfill。
func (r *Resolver[T]) Cached(ctx context.Context, key Key) (result Envelope[T], ok bool) {
	key.Dataset = r.Spec.ID
	defer func() { recordEnvelope(WithOffline(ctx), key, result) }()
	if r.Spec.DraftOnly {
		return Envelope[T]{}, false
	}
	offline := WithOffline(ctx)
	clk := r.Clock.ForContext(offline)
	if s, _ := clk.SettlementOf(key.Date, r.Spec.FinalizeAfter); s != Settled {
		return Envelope[T]{}, false
	}
	req := Request{
		Key:        key,
		Settlement: Settled,
		Age:        clk.TradingAge(key.Date),
		Today:      clk.Today(),
	}
	if out, ok := r.settledGet(key); ok {
		if okValid, _ := r.storedComplete(req, out); okValid {
			return out, true
		}
	}
	if r.Store != nil {
		if rec, ok, err := r.Store.Get(offline, key); err == nil && ok && rec.Finalized && rec.Basis == r.Spec.Basis {
			if out, ok := r.fromRecord(rec, LayerFrozen); ok {
				if okValid, _ := r.storedComplete(req, out); okValid {
					r.settledPut(key, out)
					return out, true
				}
			}
		}
	}
	type cand struct {
		p   Provider[T]
		pri int
	}
	var cands []cand
	for _, p := range r.Providers {
		if c, ok := p.Supports(req); ok {
			cands = append(cands, cand{p, c.Priority})
		}
	}
	sort.SliceStable(cands, func(i, j int) bool { return cands[i].pri < cands[j].pri })
	var best *Envelope[T]
	for _, c := range cands {
		value, meta, err := c.p.Fetch(offline, req)
		if err != nil {
			continue
		}
		v := r.Spec.Validate(req, value)
		if !v.Usable {
			continue
		}
		env := Envelope[T]{Key: key, Value: value, Status: contract.StatusOK, Provider: meta.Provider, Basis: r.Spec.Basis,
			AsOf: meta.AsOf, FetchedAt: meta.FetchedAt, Layer: LayerFrozen,
			Issues: append(append([]contract.Issue(nil), meta.Issues...), v.Issues...)}
		if env.Provider == "" {
			env.Provider = c.p.Name()
		}
		switch {
		case v.Empty:
			env.Status = contract.StatusEmpty
		case !v.Complete:
			// 本地只有一部分原始数据：照样给出（缺的部分写在值与 Issues 里），不记住；调用方把它放进补数。
			env.Status = contract.StatusPartial
			if best == nil {
				best = &env
			}
			continue
		}
		if Writable(r.Store) {
			if err := r.put(ctx, env, true); err != nil {
				return env, true
			}
		}
		r.settledPut(key, env)
		return env, true
	}
	if best != nil {
		return *best, true
	}
	return Envelope[T]{}, false
}

func (r *Resolver[T]) fromRecord(rec Record, layer string) (Envelope[T], bool) {
	var value T
	if err := json.Unmarshal(rec.Payload, &value); err != nil {
		return Envelope[T]{}, false
	}
	return Envelope[T]{
		Key: rec.Key, Value: value, Status: rec.Status, Provider: rec.Provider, Basis: rec.Basis,
		AsOf: rec.AsOf, FetchedAt: rec.FetchedAt, Layer: layer, Issues: append([]contract.Issue(nil), rec.Issues...),
	}, true
}

func envelopeRecord[T any](env Envelope[T], finalized bool) (Record, error) {
	payload, err := json.Marshal(env.Value)
	if err != nil {
		return Record{}, err
	}
	return Record{
		Key: env.Key, Payload: payload, Status: env.Status, Provider: env.Provider, Basis: env.Basis,
		AsOf: env.AsOf, FetchedAt: env.FetchedAt, Finalized: finalized, Issues: env.Issues,
	}, nil
}

func (r *Resolver[T]) put(ctx context.Context, env Envelope[T], finalized bool) error {
	rec, err := envelopeRecord(env, finalized)
	if err != nil {
		return err
	}
	return r.Store.Put(ctx, rec)
}

// Stored 只读 Store 里收盘日的原始记录（不发网络请求）；缺的日期返回在 missing 里，由调用方决定是否补数。
func (r *Resolver[T]) Stored(ctx context.Context, dates []string) (map[string]Envelope[T], []string) {
	return r.StoredSubject(ctx, "", dates)
}

// LatestStored 只读指定主体和参数最近的完整定稿。Date 是查询上界，省略时只读今天及之前。
func (r *Resolver[T]) LatestStored(ctx context.Context, key Key) (Envelope[T], bool) {
	if r.Store == nil {
		return Envelope[T]{}, false
	}
	key.Dataset = r.Spec.ID
	if key.Date == "" {
		key.Date = r.Clock.Today()
	}
	for {
		rec, found, err := r.Store.LatestFinalized(ctx, key, r.Spec.Basis)
		if err != nil || !found {
			return Envelope[T]{}, false
		}
		if out, ok := r.fromRecord(rec, LayerFrozen); ok {
			if okValid, _ := r.storedComplete(Request{Key: out.Key, Settlement: Settled}, out); okValid {
				return out, true
			}
		}
		day, err := r.Clock.ParseDay(rec.Key.Date)
		if err != nil {
			return Envelope[T]{}, false
		}
		key.Date = day.AddDate(0, 0, -1).Format(DateLayout)
	}
}

// StoredSubject 同 Stored，只读某个主体（指数代码 / 板块）的记录；公式版本不同、不可用或未定稿/未完整的记录算缺口。
// 可用但未完整/未定稿的记录降级为 StatusPartial 返回在 out 里供按需消费方（如指数涨跌幅、估值分位预览）使用，同时计入 missing 以便补数。
func (r *Resolver[T]) StoredSubject(ctx context.Context, subject string, dates []string) (map[string]Envelope[T], []string) {
	out := make(map[string]Envelope[T], len(dates))
	if r.Store == nil {
		return out, append([]string(nil), dates...)
	}
	recs, err := r.Store.Many(ctx, r.Spec.ID, subject, "", dates)
	if err != nil {
		return out, append([]string(nil), dates...)
	}
	var missing []string
	for _, d := range dates {
		rec, ok := recs[d]
		if !ok || rec.isIntradayDraft() || rec.Basis != r.Spec.Basis { // 公式版本变了 = 缺口，补数时用本地输入重算
			missing = append(missing, d)
			continue
		}
		env, ok := r.fromRecord(rec, LayerFrozen)
		if !ok {
			missing = append(missing, d)
			continue
		}
		if r.Spec.Validate != nil {
			v := r.Spec.Validate(Request{Key: env.Key, Settlement: Settled}, env.Value)
			if !v.Usable {
				missing = append(missing, d)
				continue
			}
			if !rec.Finalized || (!v.Complete && !v.Empty) {
				env.Status = contract.StatusPartial
				env.Issues = append(env.Issues, v.Issues...)
				out[d] = env
				missing = append(missing, d)
				continue
			}
		} else if !rec.Finalized {
			env.Status = contract.StatusPartial
			out[d] = env
			missing = append(missing, d)
			continue
		}
		out[d] = env
	}
	return out, missing
}

func (r *Resolver[T]) settledGet(key Key) (Envelope[T], bool) {
	r.memoMu.Lock()
	defer r.memoMu.Unlock()
	e, ok := r.settled[key.String()]
	return e, ok
}

func (r *Resolver[T]) settledPut(key Key, env Envelope[T]) {
	r.memoMu.Lock()
	defer r.memoMu.Unlock()
	if r.settled == nil {
		r.settled = map[string]Envelope[T]{}
	}
	env.Layer, env.Tried = LayerFrozen, nil // 再读到时是记住的收盘结果，不是本次在线取的
	r.settled[key.String()] = env
	delete(r.partialMemo, key.String())
}

func (r *Resolver[T]) settledPartialGet(key Key, ttl time.Duration) (Envelope[T], bool) {
	r.memoMu.Lock()
	defer r.memoMu.Unlock()
	e, ok := r.partialMemo[key.String()]
	if !ok || r.Clock.Now().Sub(e.at) >= ttl {
		return Envelope[T]{}, false
	}
	return e.env, true
}

func (r *Resolver[T]) settledPartialPut(key Key, env Envelope[T]) {
	r.memoMu.Lock()
	defer r.memoMu.Unlock()
	if r.partialMemo == nil {
		r.partialMemo = map[string]partialEntry[T]{}
	}
	env.Layer, env.Tried = LayerMemo, nil
	r.partialMemo[key.String()] = partialEntry[T]{env: env, at: r.Clock.Now()}
}

func (r *Resolver[T]) livePartialGet(key Key, phase Phase, ttl time.Duration) (Envelope[T], bool) {
	r.memoMu.Lock()
	defer r.memoMu.Unlock()
	e, ok := r.partialMemo[key.String()]
	if !ok || e.phase != phase || r.Clock.Now().Sub(e.at) >= ttl {
		return Envelope[T]{}, false
	}
	return e.env, true
}

func (r *Resolver[T]) livePartialPut(key Key, phase Phase, env Envelope[T]) {
	r.memoMu.Lock()
	defer r.memoMu.Unlock()
	if r.partialMemo == nil {
		r.partialMemo = map[string]partialEntry[T]{}
	}
	env.Layer, env.Tried = LayerMemo, nil
	r.partialMemo[key.String()] = partialEntry[T]{env: env, at: r.Clock.Now(), phase: phase}
}

func (r *Resolver[T]) memoGet(key Key, phase Phase, ttl time.Duration) (Envelope[T], bool) {
	r.memoMu.Lock()
	defer r.memoMu.Unlock()
	e, ok := r.memo[key.String()]
	if !ok || e.phase != phase || r.Clock.Now().Sub(e.at) >= ttl {
		return Envelope[T]{}, false
	}
	out := e.env
	out.Layer, out.Tried = LayerMemo, nil
	return out, true
}

// liveSWRLast picks the freshest in-memory live snapshot eligible for SWR after LiveTTL expires.
// When a newer StatusPartial arrived after the expired complete memo (e.g. 5584/5585 quotes while
// one pre-IPO symbol lacks a quote), SWR serves the newer partial instead of rewinding to the old memo.
func (r *Resolver[T]) liveSWRLast(key Key, phase Phase) (Envelope[T], bool) {
	r.memoMu.Lock()
	defer r.memoMu.Unlock()
	k := key.String()
	m, okM := r.memo[k]
	if !okM || (phase == PhaseClosing && m.phase != phase) {
		return Envelope[T]{}, false
	}
	if m.env.Status != contract.StatusOK && m.env.Status != contract.StatusEmpty {
		return Envelope[T]{}, false
	}
	if p, okP := r.partialMemo[k]; okP && p.phase != "" && (phase != PhaseClosing || p.phase == phase) && p.at.After(m.at) {
		out := p.env
		out.Layer, out.Tried = LayerMemo, nil
		return out, true
	}
	out := m.env
	out.Layer, out.Tried = LayerMemo, nil
	return out, true
}

func (r *Resolver[T]) latestInMemory(key Key) (Envelope[T], bool) {
	r.memoMu.Lock()
	defer r.memoMu.Unlock()
	k := key.String()
	m, okM := r.memo[k]
	p, okP := r.partialMemo[k]
	switch {
	case okM && okP:
		if p.at.After(m.at) {
			return p.env, true
		}
		return m.env, true
	case okP:
		return p.env, true
	case okM:
		return m.env, true
	default:
		return Envelope[T]{}, false
	}
}

func (r *Resolver[T]) memoPut(key Key, phase Phase, env Envelope[T]) {
	r.memoMu.Lock()
	defer r.memoMu.Unlock()
	if r.memo == nil {
		r.memo = map[string]memoEntry[T]{}
	}
	r.memo[key.String()] = memoEntry[T]{env: env, at: r.Clock.Now(), phase: phase}
	delete(r.partialMemo, key.String())
}

// ResetMemo 清空本进程记住的结果（测试用）。
func (r *Resolver[T]) ResetMemo() {
	r.memoMu.Lock()
	r.memo = map[string]memoEntry[T]{}
	r.settled = map[string]Envelope[T]{}
	r.partialMemo = map[string]partialEntry[T]{}
	r.memoMu.Unlock()
}

// recomputeFromLocal 在已定稿日优先用本地原始返回（OfflineCache=true 的来源）重算完整结果：
// 只读本地库不发网络请求，不受在线熔断器阻断；缺失、损坏或只是部分结果时返回 false，交回在线链路处理。
func (r *Resolver[T]) recomputeFromLocal(ctx context.Context, req Request) (Envelope[T], bool) {
	type cand struct {
		p   Provider[T]
		pri int
	}
	var cands []cand
	for _, p := range r.Providers {
		if c, ok := p.Supports(req); ok && c.OfflineCache {
			cands = append(cands, cand{p, c.Priority})
		}
	}
	if len(cands) == 0 {
		return Envelope[T]{}, false
	}
	sort.SliceStable(cands, func(i, j int) bool { return cands[i].pri < cands[j].pri })
	offline := WithOffline(ctx)
	for _, c := range cands {
		value, meta, err := c.p.Fetch(offline, req)
		if err != nil {
			continue
		}
		v := r.Spec.Validate(req, value)
		if !v.Usable || (!v.Complete && !v.Empty) {
			continue
		}
		status := contract.StatusOK
		if v.Empty {
			status = contract.StatusEmpty
		}
		env := Envelope[T]{
			Key: req.Key, Value: value, Status: status, Provider: meta.Provider, Basis: r.Spec.Basis,
			AsOf: meta.AsOf, FetchedAt: meta.FetchedAt, Layer: LayerFrozen,
			Issues: append(append([]contract.Issue(nil), meta.Issues...), v.Issues...),
		}
		if env.Provider == "" {
			env.Provider = c.p.Name()
		}
		if Writable(r.Store) {
			if err := r.put(ctx, env, true); err != nil {
				env.Layer = LayerLive
				env.Issues = append(env.Issues, issue("store_write_failed", contract.SeverityWarn, "保存结果失败：%v", err))
				return env, true
			}
			r.settledPut(req.Key, env)
			notifyCommit(env)
		} else {
			r.settledPut(req.Key, env)
		}
		return env, true
	}
	return Envelope[T]{}, false
}

// fetchBest 按能力声明与熔断挑候选，在数据集预算内对冲执行。
func (r *Resolver[T]) fetchBest(ctx context.Context, req Request) (*outcome[T], []candidate[T], []Attempt, []contract.Issue) {
	if req.Settlement == Live && Offline(ctx) {
		return nil, nil, nil, nil // 盘中离线只用已有观测；收盘日仍可从原始缓存重算。
	}
	now := r.Clock.Now()
	var cands []candidate[T]
	var skipped []Attempt
	for _, p := range r.Providers {
		cap, ok := p.Supports(req)
		if !ok {
			continue
		}
		if !Offline(ctx) && !r.breaker().Allow(p.Name(), now) {
			skipped = append(skipped, Attempt{Provider: p.Name(), Outcome: "skipped:breaker"})
			continue
		}
		cands = append(cands, candidate[T]{provider: p, cap: cap})
	}
	sort.SliceStable(cands, func(i, j int) bool { return cands[i].cap.Priority < cands[j].cap.Priority })
	if ctx.Err() != nil {
		return nil, cands, skipped, nil
	}
	best, tried, diagnostics := runHedged(ctx, cands, req, r.Spec, r.breaker(), r.Clock.Now)
	return best, cands, append(skipped, tried...), diagnostics
}

// Package board resolves the Eastmoney BK catalog, funds, ranking and constituents.
package board

import (
	"context"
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
	industry = "industry"
	concept  = "concept"
	byMain   = "main"
	byChange = "change"

	fundsID       = "board.funds"
	rankID        = "board.rank"
	fundsSource   = "eastmoney-getbkzj"
	quoteDomain   = "eastmoney-push2"
	fundsLabel    = "东财板块资金(getbkzj)"
	quotesLabel   = "push2.eastmoney.com"
	finalizeAfter = 10 * time.Minute
	fundsBudget   = 12 * time.Second
	quoteBudget   = 12 * time.Second
	rankBudget    = quoteBudget + fundsBudget
)

type FundRow = market.BoardFundRow
type FundSnapshot = market.BoardFundPage

type Dataset struct {
	funds   *resolve.Resolver[FundSnapshot]
	rank    *resolve.Resolver[market.BoardRankResult]
	members *resolve.Resolver[market.BKConstituentsFetch]

	fallbackMu   sync.Mutex
	rankFallback map[string]fallbackStamp
}

type fallbackStamp struct {
	at    time.Time
	phase resolve.Phase
}

// New binds the board datasets to the same clock and store.
func New(clock resolve.Clock, store resolve.Store, get market.JSONGetter) *Dataset {
	d := &Dataset{rankFallback: map[string]fallbackStamp{}}
	d.members = newConstituentsResolver(clock, store)
	readFunds := func(ctx context.Context, req resolve.Request) (FundSnapshot, resolve.Meta, error) {
		meta := observation(clock, fundsLabel)
		page, err := market.FetchBoardFundPage(ctx, get, req.Key.Subject)
		meta.AsOf = pageTime(page.Rows, req.Key.Date, func(row FundRow) string { return row.AsOf })
		return page, meta, err
	}
	// 行业与概念共用底层 1.2s 限速，但各自独立熔断，避免一类连续失败把另一类收盘补采一并跳过。
	d.funds = resolve.New(fundsSpec(), clock, store, 0,
		onlineProvider[FundSnapshot]{name: fundsSource + ":" + industry, subject: industry, clock: clock, timeout: fundsBudget, read: readFunds},
		onlineProvider[FundSnapshot]{name: fundsSource + ":" + concept, subject: concept, clock: clock, timeout: fundsBudget, read: readFunds},
	)
	d.rank = resolve.New(rankSpec(), clock, store, 0,
		onlineProvider[market.BoardRankResult]{name: fundsID, clock: clock, priority: 0, timeout: fundsBudget, read: d.rankFromFunds},
		onlineProvider[market.BoardRankResult]{name: quoteDomain, clock: clock, priority: 1, timeout: quoteBudget,
			read: func(ctx context.Context, req resolve.Request) (market.BoardRankResult, resolve.Meta, error) {
				meta := observation(clock, quotesLabel)
				order, asc := rankOrder(req.Key.Params)
				page, err := market.FetchBoardRankPage(ctx, get, req.Key.Subject, order, asc, market.BoardRankPageSize)
				meta.AsOf = pageTime(page.Rows, req.Key.Date, func(row market.BoardRankRow) string { return row.AsOf })
				page.AsOf, page.AsOfFromRows = meta.AsOf, meta.AsOf != ""
				return page, meta, err
			}},
	)
	return d
}

var (
	defaultDatasetMu    sync.Mutex
	defaultDatasetStore resolve.Store
	defaultDatasetInst  *Dataset
)

func defaultDataset() *Dataset {
	store := sources.Cache().Store
	defaultDatasetMu.Lock()
	defer defaultDatasetMu.Unlock()
	if defaultDatasetInst == nil || defaultDatasetStore != store {
		defaultDatasetStore = store
		defaultDatasetInst = New(resolve.SystemClock(), store, market.SourceJSONGet)
	}
	return defaultDatasetInst
}

// Funds returns the observation shared by directories, sampling and ranking.
func Funds(ctx context.Context, kind string) resolve.Envelope[FundSnapshot] {
	return defaultDataset().Funds(ctx, kind)
}

func (d *Dataset) Funds(ctx context.Context, kind string) resolve.Envelope[FundSnapshot] {
	return d.funds.Resolve(ctx, resolve.Key{Subject: boardKind(kind)})
}

// ReadRank projects resolver metadata into the existing Wails ranking shape.
func ReadRank(ctx context.Context, kind, order string, asc bool, limit int) market.BoardRankResult {
	return projectRankEnvelope(defaultDataset().Rank(ctx, kind, order, asc, limit))
}

// ReadRankCatalog returns the full sorted board catalog derived from board.funds (without the 100-row page cap).
// When board.funds is unavailable it falls back to the 100-row rank page and returns completeCatalog=false.
func ReadRankCatalog(ctx context.Context, kind, order string, asc bool) (market.BoardRankResult, bool) {
	env, full := defaultDataset().RankCatalog(ctx, kind, order, asc)
	return projectRankEnvelope(env), full
}

func projectRankEnvelope(env resolve.Envelope[market.BoardRankResult]) market.BoardRankResult {
	out := env.Value
	out.Status, out.Layer, out.Issues, out.Tried = env.Status, env.Layer, env.Issues, env.Tried
	out.AsOf, out.FetchedAt, out.Provider = env.AsOf, env.FetchedAt, env.Provider
	switch out.Status {
	case contract.StatusPartial:
		out.Error = "板块数据部分可用"
	case contract.StatusStale:
		out.Error = "实时板块数据暂不可用，显示上次观测"
	case contract.StatusUnavailable:
		out.Error = "板块数据暂不可用"
	}
	return out
}

// RankCatalog returns every sorted board row from board.funds when available, or falls back to the 100-row rank page.
func (d *Dataset) RankCatalog(ctx context.Context, kind, order string, asc bool) (resolve.Envelope[market.BoardRankResult], bool) {
	kind = boardKind(kind)
	order = strings.ToLower(strings.TrimSpace(order))
	if order != byMain {
		order = byChange
	}
	if latest, err := d.funds.Clock.LatestDay(); err == nil {
		if settlement, _ := d.funds.Clock.SettlementOf(latest, finalizeAfter); settlement == resolve.Settled {
			if cachedFunds, ok := d.funds.Cached(ctx, resolve.Key{Subject: kind, Date: latest}); ok {
				if derived, ready := d.deriveRankFromFunds(cachedFunds, order, asc, 0); ready {
					return derived, true
				}
			}
		}
	}
	funds := d.funds.Resolve(ctx, resolve.Key{Subject: kind})
	if derived, ready := d.deriveRankFromFunds(funds, order, asc, 0); ready {
		return derived, true
	}
	return d.Rank(ctx, kind, order, asc, market.BoardRankPageSize), false
}

type preloadedFundsKey struct{}

type preloadedFundsValue struct {
	subject string
	date    string
	env     resolve.Envelope[FundSnapshot]
}

func withPreloadedFunds(ctx context.Context, subject, date string, env resolve.Envelope[FundSnapshot]) context.Context {
	return context.WithValue(ctx, preloadedFundsKey{}, preloadedFundsValue{subject: subject, date: date, env: env})
}

func preloadedFunds(ctx context.Context, subject, date string) (resolve.Envelope[FundSnapshot], bool) {
	v, ok := ctx.Value(preloadedFundsKey{}).(preloadedFundsValue)
	if !ok || v.subject != subject || (date != "" && v.date != "" && v.date != date) {
		return resolve.Envelope[FundSnapshot]{}, false
	}
	return v.env, true
}

func (d *Dataset) Rank(ctx context.Context, kind, order string, asc bool, limit int) resolve.Envelope[market.BoardRankResult] {
	kind = boardKind(kind)
	order = strings.ToLower(strings.TrimSpace(order))
	if order != byMain {
		order = byChange
	}
	if limit <= 0 || limit > market.BoardRankPageSize {
		limit = market.BoardRankPageSize
	}
	direction := "desc"
	if asc {
		direction = "asc"
	}
	rankKey := resolve.Key{Subject: kind, Params: order + ":" + direction}
	sliceRank := func(env resolve.Envelope[market.BoardRankResult]) resolve.Envelope[market.BoardRankResult] {
		env.Value.Type, env.Value.Sort, env.Value.Asc, env.Value.Limit = kind, order, asc, limit
		if env.Value.Rows == nil {
			env.Value.Rows = []market.BoardRankRow{}
		}
		env.Value.Rows = env.Value.Rows[:min(len(env.Value.Rows), limit)]
		return env
	}

	// 收盘日先走纯离线兼容：优先用已定稿的 board.funds 内存派生，若仅有旧版 board.rank 定稿则只读兼容、零联网。
	if latest, err := d.funds.Clock.LatestDay(); err == nil {
		if settlement, _ := d.funds.Clock.SettlementOf(latest, finalizeAfter); settlement == resolve.Settled {
			if cachedFunds, ok := d.funds.Cached(ctx, resolve.Key{Subject: kind, Date: latest}); ok {
				if derived, ready := d.deriveCompleteRankFromFunds(cachedFunds, order, asc); ready {
					return sliceRank(derived)
				}
			}
			if cachedRank, ok := d.rank.Cached(ctx, resolve.Key{Subject: kind, Date: latest, Params: rankKey.Params}); ok && cachedRank.Layer == resolve.LayerFrozen {
				return sliceRank(cachedRank)
			}
		}
	}

	// 若同一排序键在当前阶段 TTL 内已由 push2 回退命中，直接复用 d.rank 内存观测，避免重复打失败的 getbkzj。
	if !resolve.BypassMemo(ctx) && !resolve.ForceRefresh(ctx) && d.withinRankFallback(rankKey) {
		return sliceRank(d.rank.Resolve(ctx, rankKey))
	}

	// 健康路径：直接复用共享的 board.funds 观测在内存排序截断，不再创建 2×2×2 的 board.rank 缓存键。
	funds := d.funds.Resolve(ctx, resolve.Key{Subject: kind})
	if derived, ready := d.deriveCompleteRankFromFunds(funds, order, asc); ready {
		return sliceRank(derived)
	}

	// 回退路径（短目录、缺领涨/占比/时点、或 getbkzj 失败）：把已拿到的 funds 观测透传进 rankFromFunds，避免重复打 getbkzj。
	rankCtx := withPreloadedFunds(ctx, kind, funds.Key.Date, funds)
	env := d.rank.Resolve(rankCtx, rankKey)
	if env.Status == contract.StatusOK && env.Provider == quotesLabel && env.Layer == resolve.LayerLive {
		d.markRankFallback(rankKey)
	}
	return sliceRank(env)
}

func (d *Dataset) withinRankFallback(key resolve.Key) bool {
	phase := d.funds.Clock.PhaseAt(finalizeAfter)
	d.fallbackMu.Lock()
	stamp, ok := d.rankFallback[key.String()]
	d.fallbackMu.Unlock()
	return ok && stamp.phase == phase && d.funds.Clock.Now().Sub(stamp.at) < liveTTL(phase)
}

func (d *Dataset) markRankFallback(key resolve.Key) {
	phase := d.funds.Clock.PhaseAt(finalizeAfter)
	d.fallbackMu.Lock()
	if d.rankFallback == nil {
		d.rankFallback = map[string]fallbackStamp{}
	}
	d.rankFallback[key.String()] = fallbackStamp{at: d.funds.Clock.Now(), phase: phase}
	d.fallbackMu.Unlock()
}

func (d *Dataset) deriveCompleteRankFromFunds(funds resolve.Envelope[FundSnapshot], order string, asc bool) (resolve.Envelope[market.BoardRankResult], bool) {
	return d.deriveRankFromFunds(funds, order, asc, market.BoardRankPageSize)
}

func (d *Dataset) deriveRankFromFunds(funds resolve.Envelope[FundSnapshot], order string, asc bool, limit int) (resolve.Envelope[market.BoardRankResult], bool) {
	if (funds.Status != contract.StatusOK && (limit > 0 || funds.Status != contract.StatusPartial)) || len(funds.Value.Rows) == 0 {
		return resolve.Envelope[market.BoardRankResult]{}, false
	}
	day := funds.Key.Date
	settlement, _ := d.funds.Clock.SettlementOf(day, finalizeAfter)
	phase := d.funds.Clock.PhaseAt(finalizeAfter)
	req := resolve.Request{
		Key:        resolve.Key{Dataset: rankID, Subject: funds.Key.Subject, Date: day},
		Settlement: settlement,
		Phase:      phase,
		Age:        d.funds.Clock.TradingAge(day),
	}
	page := buildRankPageFromFundsWithLimit(funds, order, asc, day, limit)
	verdict := validateRank(req, page)
	if limit > 0 {
		if !verdict.Complete {
			return resolve.Envelope[market.BoardRankResult]{}, false
		}
	} else if !verdict.Usable {
		return resolve.Envelope[market.BoardRankResult]{}, false
	}
	direction := "desc"
	if asc {
		direction = "asc"
	}
	status := funds.Status
	issues := slices.Clone(funds.Issues)
	if !verdict.Complete {
		if status == contract.StatusOK {
			status = contract.StatusPartial
		}
		issues = append(issues, verdict.Issues...)
	}
	return resolve.Envelope[market.BoardRankResult]{
		Key:       resolve.Key{Dataset: rankID, Subject: funds.Key.Subject, Date: day, Params: order + ":" + direction},
		Value:     page,
		Status:    status,
		Provider:  funds.Provider,
		Basis:     rankSpec().Basis,
		AsOf:      page.AsOf,
		FetchedAt: funds.FetchedAt,
		Layer:     funds.Layer,
		Issues:    issues,
		Tried:     slices.Clone(funds.Tried),
	}, true
}

func buildRankPageFromFunds(funds resolve.Envelope[FundSnapshot], order string, asc bool, day string) market.BoardRankResult {
	return buildRankPageFromFundsWithLimit(funds, order, asc, day, market.BoardRankPageSize)
}

func buildRankPageFromFundsWithLimit(funds resolve.Envelope[FundSnapshot], order string, asc bool, day string, limit int) market.BoardRankResult {
	out := market.BoardRankResult{
		Type:     funds.Key.Subject,
		Sort:     order,
		Asc:      asc,
		Limit:    limit,
		Total:    funds.Value.Total,
		Provider: fundsLabel,
		Rows:     make([]market.BoardRankRow, 0, len(funds.Value.Rows)),
	}
	for _, row := range funds.Value.Rows {
		out.Rows = append(out.Rows, market.BoardRankRow(row))
	}
	if len(out.Rows) != out.Total {
		out.Issues = slices.Clone(funds.Issues)
	}
	market.SortBoardRankRows(out.Rows, order == byMain, asc)
	if limit > 0 {
		out.Rows = out.Rows[:min(len(out.Rows), limit)]
	} else {
		out.Limit = len(out.Rows)
	}
	out.AsOf = pageTime(out.Rows, day, func(row market.BoardRankRow) string { return row.AsOf })
	out.AsOfFromRows = out.AsOf != ""
	return out
}

func boardKind(kind string) string {
	if strings.EqualFold(strings.TrimSpace(kind), concept) {
		return concept
	}
	return industry
}

func rankOrder(params string) (string, bool) {
	order, direction, _ := strings.Cut(params, ":")
	return order, direction == "asc"
}

type onlineProvider[T any] struct {
	name     string
	subject  string
	clock    resolve.Clock
	priority int
	timeout  time.Duration
	read     func(context.Context, resolve.Request) (T, resolve.Meta, error)
}

func (p onlineProvider[T]) Name() string { return p.name }

func (p onlineProvider[T]) Supports(req resolve.Request) (resolve.Capability, bool) {
	if p.subject != "" && req.Key.Subject != p.subject {
		return resolve.Capability{}, false
	}
	capability := resolve.Capability{Priority: p.priority, Timeout: p.timeout}
	if p.clock.Today() == req.Key.Date {
		return capability, true
	}
	// Off-hours the current upstream page can still describe the latest session.
	// The validators require the requested trading day before freezing it.
	latest, err := p.clock.LatestDay()
	return capability, err == nil && latest == req.Key.Date
}

func (p onlineProvider[T]) Fetch(ctx context.Context, req resolve.Request) (T, resolve.Meta, error) {
	if resolve.Offline(ctx) {
		var zero T
		return zero, resolve.Meta{}, resolve.ErrNotCached
	}
	return p.read(ctx, req)
}

func observation(clock resolve.Clock, provider string) resolve.Meta {
	// Put the observation on the side of the boundary on which the request began.
	return resolve.Meta{Provider: provider, FetchedAt: clock.Now().In(clock.Location).Format(time.DateTime)}
}

func (d *Dataset) rankFromFunds(ctx context.Context, req resolve.Request) (market.BoardRankResult, resolve.Meta, error) {
	funds, ok := preloadedFunds(ctx, req.Key.Subject, req.Key.Date)
	if !ok {
		funds = d.funds.Resolve(ctx, resolve.Key{Subject: req.Key.Subject, Date: req.Key.Date})
	}
	order, asc := rankOrder(req.Key.Params)
	if funds.Status != contract.StatusOK && funds.Status != contract.StatusPartial {
		out := market.BoardRankResult{
			Type: req.Key.Subject, Sort: order, Asc: asc, Limit: market.BoardRankPageSize,
			Total: funds.Value.Total, Provider: fundsLabel,
		}
		for _, iss := range funds.Issues {
			if iss.Code != "providers_failed" {
				out.Issues = append(out.Issues, iss)
			}
		}
		if len(funds.Tried) > 0 && funds.Tried[0].Detail != "" {
			out.Issues = append(out.Issues, boardIssue("funds_source_failed", funds.Tried[0].Detail))
		}
		// 仅保留非 providers_failed 的具体资金源失败原因，由外层排行解析器统一追加一次 providers_failed。
		return out, resolve.Meta{Provider: fundsLabel, FetchedAt: funds.FetchedAt}, nil
	}
	out := buildRankPageFromFunds(funds, order, asc, req.Key.Date)
	return out, resolve.Meta{Provider: fundsLabel, AsOf: out.AsOf, FetchedAt: funds.FetchedAt, Issues: funds.Issues}, nil
}

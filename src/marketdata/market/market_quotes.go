package market

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
)

func (r *MarketSnapshotRow) deriveQuoteFields() contract.QuoteDerived {
	if !r.Suspended {
		r.Suspended = SnapshotRowSuspended(r.Open, r.High, r.Low, r.PreClose, r.Volume, r.AsOf)
	}
	derived, ok := contract.DeriveQuoteRow(r.Code, r.Suspended, r.Price, r.Open, r.PreClose, r.High, r.Low, r.LimitUp)
	if ok {
		r.Code = derived.Code
	}
	r.ChangePct, r.OpenPct = derived.ChangePct, derived.OpenPct
	if r.Suspended || derived.Amplitude != nil || (r.Amplitude != nil && *r.Amplitude < 0) {
		r.Amplitude = derived.Amplitude
	}
	return derived
}

// 全市场行情（数据集 datasets/quotes 的值）：全部 A 股 + 顶栏五个指数，同一轮、同一来源取得。
// 这里只按指定来源取一份（FetchMarketQuotes），以及从一份行情算出概览 / 榜单 / 全量副本（OverviewFrom / RankFrom / BundleFrom）；
// 先用哪个来源、缓存、过期、换源、熔断、收盘定稿都由解析器负责。

// 行情来源（技能：腾讯 qt / 新浪 hq 按代码分流在前，东财 ulist 在后）。
const (
	QuotesSourceTencent   = "tencent-sina"
	QuotesSourceEastmoney = "eastmoney"
)

// MarketQuotes 一份全市场行情。
type MarketQuotes struct {
	Rows               []MarketSnapshotRow `json:"rows"`
	Indices            []MarketIndexQuote  `json:"indices"`
	IndexError         string              `json:"index_error,omitempty"`
	Universe           int                 `json:"universe"`
	UniverseUnverified bool                `json:"universe_unverified,omitempty"` // 未能以可信证券名单核对覆盖率
	EmptyCount         int                 `json:"empty_count,omitempty"`         // 来源明确确认无报价的证券数
	UniverseNote       string              `json:"universe_note,omitempty"`
	AsOf               string              `json:"as_of"`
	Provider           string              `json:"provider"`
	Warning            string              `json:"warning,omitempty"`
}

// QuotesState 解析器对这份行情的判断：何时取得、是否部分可用、是否旧数据（来源全挂时给的上一份）、错误原因。
type QuotesState struct {
	FetchedAt string
	Partial   bool
	Stale     bool
	Error     string
}

// SnapshotRowPostCloseOf 判断单只股票快照行是否属于 tradeDate 收盘后有效时点。
// 空 AsOf 沿用整批判断；非空 AsOf 必须日期等于 tradeDate 且已过收盘（SnapshotIsPostClose）。
func SnapshotRowPostCloseOf(r MarketSnapshotRow, tradeDate string) bool {
	if r.AsOf == "" {
		return true
	}
	return len(r.AsOf) >= 10 && r.AsOf[:10] == tradeDate && SnapshotIsPostClose(r.AsOf)
}

// SnapshotRowNoTrades requires positive suspension evidence and no trade data.
func SnapshotRowNoTrades(r MarketSnapshotRow) bool {
	if !r.Suspended || r.Volume == nil || *r.Volume != 0 {
		return false
	}
	for _, value := range []*float64{r.Amount, r.Open, r.High, r.Low} {
		if value != nil && *value != 0 {
			return false
		}
	}
	return true
}

// SnapshotRowsPostCloseForDate 判断整批行情行是否全部满足 tradeDate 盘后时点（无错日行、无盘中滞后行）。
func SnapshotRowsPostCloseForDate(rows []MarketSnapshotRow, tradeDate string) bool {
	if len(tradeDate) != 10 {
		return false
	}
	for _, r := range rows {
		if !SnapshotRowPostCloseOf(r, tradeDate) {
			return false
		}
	}
	return true
}

// FetchMarketQuotes 用 source 这一个来源取一份全市场行情（list 为证券名单）。
// 股票批次与顶栏 5 个指数共用同一 ctx 并行启动，避免个股耗时把指数挤到预算末尾；指数失败不影响个股行，写进 IndexError。
func FetchMarketQuotes(ctx context.Context, list []UniverseSecurity, source string) (MarketQuotes, error) {
	uni := marketUniverseRows(list) // 名单完整性已由 datasets/universe 校验，这里只转换
	if len(uni) == 0 {
		return MarketQuotes{}, fmt.Errorf("证券名单为空")
	}
	out := MarketQuotes{Universe: len(uni)}
	var (
		err      error
		indexErr error
		indices  []MarketIndexQuote
		wg       sync.WaitGroup
	)
	if source == QuotesSourceEastmoney {
		wg.Add(2)
		go func() {
			defer wg.Done()
			out.Rows, out.AsOf, err = fetchMarketQuotesCtx(ctx, uni)
		}()
		go func() {
			defer wg.Done()
			indices, indexErr = fetchEastmoneyIndexQuotesCtx(ctx)
		}()
		wg.Wait()
		if err != nil {
			if len(out.Rows) == 0 {
				return MarketQuotes{}, err
			}
			out.Warning = err.Error()
		}
		out.Provider = closeBreadthProvider
	} else {
		wg.Add(2)
		go func() {
			defer wg.Done()
			out.Rows, out.EmptyCount, out.AsOf, out.Warning, err = fetchTencentMarketQuotesCtx(ctx, uni)
		}()
		go func() {
			defer wg.Done()
			indices, indexErr = fetchSecurityIndexQuotesCtx(ctx)
		}()
		wg.Wait()
		if err != nil {
			return MarketQuotes{}, err
		}
		out.Provider = marketQuoteProvider(uni)
	}
	out.Indices = indices
	if indexErr != nil {
		out.IndexError = "指数行情不齐：" + indexErr.Error()
	}
	return out, nil
}

type rawRecorderKey struct{}

// RawRecorder 取一份在线原始返回：数据集在收盘定稿日用它把实际用到的原始返回存进输入列（resolve.RawCache），盘中照常直取。
type RawRecorder func(ctx context.Context, source, key string, fetch func(context.Context) ([]byte, error)) ([]byte, error)

// WithRawRecorder 让这次取数里的原始返回经 rec 取。只影响带着这个 ctx 的调用。
func WithRawRecorder(ctx context.Context, rec RawRecorder) context.Context {
	return context.WithValue(ctx, rawRecorderKey{}, rec)
}

// RecordedFetch 取一份在线原始返回：ctx 带着记录钩子时经它取（收盘日存进输入列），否则直取。
func RecordedFetch(ctx context.Context, source, key string, fetch func(context.Context) ([]byte, error)) ([]byte, error) {
	return recordedFetch(ctx, source, key, fetch)
}

func recordedFetch(ctx context.Context, source, key string, fetch func(context.Context) ([]byte, error)) ([]byte, error) {
	if rec, ok := ctx.Value(rawRecorderKey{}).(RawRecorder); ok && rec != nil {
		return rec(ctx, source, key, fetch)
	}
	return fetch(ctx)
}

// OverviewFrom 概览：五个指数 + 涨跌家数 / 分布（由同一份行情计数）。两市成交额由调用方另填（datasets/minute）。
func OverviewFrom(q MarketQuotes, st QuotesState) MarketOverview {
	ov := MarketOverview{Indices: q.Indices, Universe: q.Universe, Quoted: len(q.Rows), AsOf: q.AsOf, IndexErr: q.IndexError}
	if len(q.Rows) > 0 {
		ov.Provider = q.Provider
	}
	ov.Date = msAsOfDate(q.AsOf)
	ov.FetchedAt, ov.Stale = st.FetchedAt, st.Stale
	if len(q.Indices) > 0 {
		ov.IndexFetchedAt = st.FetchedAt
	}
	ov.Error = quotesProblem(q, st)
	fillMarketBreadth(&ov, q.Rows)
	return ov
}

// PricedQuoteCount 按规范代码去重统计有效涨跌幅报价数。
func PricedQuoteCount(rows []MarketSnapshotRow) int {
	if len(rows) == 0 {
		return 0
	}
	seen := make(map[string]struct{}, len(rows))
	count := 0
	for i := range rows {
		r := &rows[i]
		if r.ChangePct == nil {
			continue
		}
		key := canonicalQuoteCode(r.Code)
		if key == "" {
			continue
		}
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		count++
	}
	return count
}

// HasSufficientRankCoverage 判断快照覆盖度是否足以生成全市场榜单。
// 当未能用可信名单核对（UniverseUnverified）时直接拒批；
// 当全市场名单规模 >= 100 时，要求（去重有效报价 + 来源确认无报价）>= 90% 名单，避免 3200/5584 类残缺快照冒充全市场榜。
func HasSufficientRankCoverage(q MarketQuotes) (bool, int) {
	priced := PricedQuoteCount(q.Rows)
	if q.UniverseUnverified {
		return false, priced
	}
	if q.Universe < 100 {
		return priced > 0, priced
	}
	covered := priced + max(q.EmptyCount, 0)
	return covered*10 >= q.Universe*9, priced
}

// BundleFrom 全市场快照的完整副本（不截断，供选股器与动态板块本地求值）。
// 仅补缺失简称，不改写行业口径（选股规则按各自历史行业目录求值）。
func BundleFrom(q MarketQuotes, st QuotesState) MarketSnapshotBundle {
	rows := append([]MarketSnapshotRow(nil), q.Rows...)
	hydrateQuoteNames(rows)
	res := MarketSnapshotBundle{Rows: rows, Universe: q.Universe, Quoted: len(rows),
		AsOf: q.AsOf, FetchedAt: st.FetchedAt, Partial: st.Partial, Stale: st.Stale, Error: quotesProblem(q, st)}
	if len(rows) > 0 {
		res.Provider = q.Provider
	}
	return res
}

// RankFrom 全市场榜单：按指标排序取前 N（取不到该指标的排除）。
func RankFrom(q MarketQuotes, st QuotesState, req MarketRankRequest) MarketRankResult {
	field := strings.TrimSpace(req.Field)
	if !IsMarketRankField(field) {
		field = "change_pct"
	}
	limit := req.Limit
	if limit <= 0 {
		limit = 100
	}
	limit = min(limit, 500)
	rows := hydrateQuoteNamesCopy(q.Rows)
	res := MarketRankResult{Field: field, Asc: req.Asc, Universe: q.Universe, Quoted: len(rows), EmptyCount: q.EmptyCount,
		AsOf: q.AsOf, FetchedAt: st.FetchedAt, Stale: st.Stale, Error: quotesProblem(q, st)}
	if len(rows) > 0 {
		res.Provider = q.Provider
	}
	if ok, priced := HasSufficientRankCoverage(q); (q.UniverseUnverified || q.Universe >= 100) && !ok {
		coverageMsg := fmt.Sprintf("全市场行情覆盖不足（有效 %d/%d 只），暂不生成全市场榜单", priced, q.Universe)
		if q.UniverseUnverified {
			coverageMsg = fmt.Sprintf("全市场证券名单未核验（当前 %d 只），暂不生成全市场榜单", priced)
		}
		res.Error = quotesProblem(q, st, coverageMsg)
		return res
	}
	filtered := make([]*MarketSnapshotRow, 0, len(rows))
	for i := range rows {
		r := &rows[i]
		if st.Partial && SnapshotIsPostClose(q.AsOf) &&
			!SnapshotRowPostCloseOf(*r, SnapshotTradeDate(q.AsOf)) && !SnapshotRowNoTrades(*r) {
			continue
		}
		if req.ExcludeST && r.IsST || len(req.Boards) > 0 && !msBoardWanted(r.Board, req.Boards) || msFieldValue(r, field) == nil {
			continue
		}
		filtered = append(filtered, r)
	}
	res.Matched = len(filtered)
	sort.SliceStable(filtered, func(i, j int) bool {
		vi, vj := msFieldValue(filtered[i], field), msFieldValue(filtered[j], field)
		switch {
		case *vi == *vj:
			return filtered[i].Code < filtered[j].Code
		case req.Asc:
			return *vi < *vj
		default:
			return *vi > *vj
		}
	})
	if len(filtered) > limit {
		filtered = filtered[:limit]
	}
	res.Rows = make([]MarketSnapshotRow, 0, len(filtered))
	for _, r := range filtered {
		res.Rows = append(res.Rows, *r)
	}
	return res
}

// quotesProblem 给人看的一句话：来源全挂的原因、覆盖缺口、名单退回存档的说明（状态本身在 QuotesState.Stale / 数据集信封里）。
func quotesProblem(q MarketQuotes, st QuotesState, extra ...string) string {
	warning := strings.TrimSpace(q.Warning)
	if warning != "" && strings.Contains(st.Error, warning) {
		warning = ""
	}
	parts := make([]string, 0, len(extra)+3)
	parts = append(parts, extra...)
	parts = append(parts, st.Error, warning, q.UniverseNote)
	return joinMarketProblems(parts...)
}

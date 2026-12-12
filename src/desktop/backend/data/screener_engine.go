package data

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/board"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/pools"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/quotes"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/screener"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/securitycatalog"
	"go-stock/backend/db"
)

// ScreenFieldDef 选股器字段注册表项（复用 backend/screener.FieldDef 单一真源，人机同源）。
type ScreenFieldDef = screener.FieldDef

// ScreenerCatalog 返回 6 大域字段目录、39 个中文形态积木、24 个内置指标术语词典、用户自定义指标与扩展槽声明。
type ScreenerCatalog struct {
	Fields            []ScreenFieldDef                  `json:"fields"`
	ReadyCount        int                               `json:"readyCount"`
	Blocks            []screener.PatternBlock           `json:"blocks,omitempty"`
	IndicatorGlossary []screener.IndicatorGlossaryEntry `json:"indicatorGlossary,omitempty"`
	CustomIndicators  []screener.CustomIndicatorSpec    `json:"customIndicators,omitempty"`
	Scopes            []string                          `json:"scopes"`
	FutureLayers      []string                          `json:"futureLayers"`
}

// ScreenerRow 筛选命中的单只股票行，附带全量 Batch 1 字段与可读命中依据。
type ScreenerRow struct {
	SortScore            *float64               `json:"sort_score,omitempty"`
	Code                 string                 `json:"code"`
	Name                 string                 `json:"name"`
	Price                *float64               `json:"price,omitempty"`
	Open                 *float64               `json:"open,omitempty"`
	PreClose             *float64               `json:"pre_close,omitempty"`
	High                 *float64               `json:"high,omitempty"`
	Low                  *float64               `json:"low,omitempty"`
	LimitUp              *float64               `json:"limit_up,omitempty"`
	LimitDown            *float64               `json:"limit_down,omitempty"`
	LimitUpDistPct       *float64               `json:"limit_up_dist_pct,omitempty"`
	ChangeAmount         *float64               `json:"change_amount,omitempty"`
	ChangePct            *float64               `json:"change_pct,omitempty"`
	OpenPct              *float64               `json:"open_pct,omitempty"`
	Amplitude            *float64               `json:"amplitude,omitempty"`
	Speed                *float64               `json:"speed,omitempty"`
	Volume               *float64               `json:"volume,omitempty"`
	Amount               *float64               `json:"amount,omitempty"`
	Turnover             *float64               `json:"turnover,omitempty"`
	VolumeRatio          *float64               `json:"volume_ratio,omitempty"`
	TotalMV              *float64               `json:"total_mv,omitempty"`
	FloatMV              *float64               `json:"float_mv,omitempty"`
	PE                   *float64               `json:"pe_ttm,omitempty"`
	PEStatic             *float64               `json:"pe_static,omitempty"`
	PB                   *float64               `json:"pb,omitempty"`
	DividendYield        *float64               `json:"dividend_yield,omitempty"`
	PEPercentile3Y       *float64               `json:"pe_percentile_3y,omitempty"`
	PBPercentile3Y       *float64               `json:"pb_percentile_3y,omitempty"`
	MainNet              *float64               `json:"main_net,omitempty"`
	MainNetPct           *float64               `json:"main_net_pct,omitempty"`
	SinaNetAmount        *float64               `json:"sina_net_amount,omitempty"`
	SinaNetPct           *float64               `json:"sina_net_pct,omitempty"`
	MarginBalance        *float64               `json:"margin_balance,omitempty"`
	MarginNetBuy         *float64               `json:"margin_net_buy,omitempty"`
	NorthboundRatio      *float64               `json:"northbound_ratio,omitempty"`
	InLHB                bool                   `json:"in_lhb,omitempty"`
	LhbNetBuy            *float64               `json:"lhb_net_buy,omitempty"`
	LhbDealRatio         *float64               `json:"lhb_deal_ratio,omitempty"`
	LhbReason            string                 `json:"lhb_reason,omitempty"`
	ConceptTags          string                 `json:"concept_tags,omitempty"`
	IndexTags            string                 `json:"index_tags,omitempty"`
	EarningsForecastType string                 `json:"earnings_forecast_type,omitempty"`
	ForecastProfitYoY    *float64               `json:"forecast_profit_yoy,omitempty"`
	UnlockDays           *int                   `json:"unlock_days,omitempty"`
	ReducePlan           *bool                  `json:"reduce_plan,omitempty"`
	BuybackActive        *bool                  `json:"buyback_active,omitempty"`
	PledgeRatio          *float64               `json:"pledge_ratio,omitempty"`
	InstSurvey30D        *int                   `json:"inst_survey_30d,omitempty"`
	HotRank              *int                   `json:"hot_rank,omitempty"`
	ROE                  *float64               `json:"roe,omitempty"`
	Revenue              *float64               `json:"revenue,omitempty"`
	RevenueYoY           *float64               `json:"revenue_yoy,omitempty"`
	RevenueQoQ           *float64               `json:"revenue_qoq,omitempty"`
	NetProfit            *float64               `json:"net_profit,omitempty"`
	ProfitYoY            *float64               `json:"profit_yoy,omitempty"`
	ProfitQoQ            *float64               `json:"profit_qoq,omitempty"`
	GrossMargin          *float64               `json:"gross_margin,omitempty"`
	EPS                  *float64               `json:"eps,omitempty"`
	BPS                  *float64               `json:"bps,omitempty"`
	OpCashPerShare       *float64               `json:"op_cash_per_share,omitempty"`
	ReportDate           string                 `json:"report_date,omitempty"`
	NoticeDate           string                 `json:"notice_date,omitempty"`
	Quarter              string                 `json:"quarter,omitempty"`
	Pct5D                *float64               `json:"pct_5d,omitempty"`
	Pct10D               *float64               `json:"pct_10d,omitempty"`
	Pct20D               *float64               `json:"pct_20d,omitempty"`
	Pct60D               *float64               `json:"pct_60d,omitempty"`
	Pct120D              *float64               `json:"pct_120d,omitempty"`
	Pct250D              *float64               `json:"pct_250d,omitempty"`
	Drawdown20D          *float64               `json:"drawdown_20d,omitempty"`
	Drawdown60D          *float64               `json:"drawdown_60d,omitempty"`
	Pos60D               *float64               `json:"pos_60d,omitempty"`
	VolRatio5D           *float64               `json:"vol_ratio_5d,omitempty"`
	VolRatio20D          *float64               `json:"vol_ratio_20d,omitempty"`
	ConsecUp             *int                   `json:"consec_up,omitempty"`
	ZTCount10D           *int                   `json:"zt_count_10d,omitempty"`
	ZTCount20D           *int                   `json:"zt_count_20d,omitempty"`
	Bias20               *float64               `json:"bias_20,omitempty"`
	ATR14Pct             *float64               `json:"atr14_pct,omitempty"`
	ChipProfitRatio      *float64               `json:"chip_profit_ratio,omitempty"`
	Industry             string                 `json:"industry,omitempty"`
	Board                string                 `json:"board,omitempty"`
	ListDate             string                 `json:"list_date,omitempty"`
	ListDays             *int                   `json:"list_days,omitempty"`
	IsST                 bool                   `json:"is_st,omitempty"`
	Suspended            bool                   `json:"suspended,omitempty"`
	InZT                 bool                   `json:"in_zt,omitempty"`
	InZB                 bool                   `json:"in_zb,omitempty"`
	InYZT                bool                   `json:"in_yzt,omitempty"`
	InDT                 bool                   `json:"in_dt,omitempty"`
	BoardCount           *int                   `json:"board_count,omitempty"`
	PrevBoard            *int                   `json:"prev_board,omitempty"`
	Days                 *int                   `json:"days,omitempty"`
	Boards               *int                   `json:"boards,omitempty"`
	SealBreaks           *int                   `json:"seal_breaks,omitempty"`
	SealFund             *float64               `json:"seal_fund,omitempty"`
	SealAmountRatio      *float64               `json:"seal_amount_ratio,omitempty"`
	SealMVRatio          *float64               `json:"seal_mv_ratio,omitempty"`
	FirstSeal            string                 `json:"first_seal,omitempty"`
	LastSeal             string                 `json:"last_seal,omitempty"`
	BoardType            string                 `json:"board_type,omitempty"`
	Promoted             *bool                  `json:"promoted,omitempty"`
	SucRate              *float64               `json:"suc_rate,omitempty"`
	Again                *bool                  `json:"again,omitempty"`
	Reason               string                 `json:"reason,omitempty"`
	AsOf                 string                 `json:"as_of,omitempty"`
	HitReasons           []string               `json:"hit_reasons,omitempty"`
	HitEvidence          []screener.HitEvidence `json:"hit_evidence,omitempty"`
}

// ScreenerHistogramBin 糖葫芦式分布快筛的单个柱子。
type ScreenerHistogramBin struct {
	Min   float64 `json:"min"`
	Max   float64 `json:"max"`
	Count int     `json:"count"`
}

// ScreenerHistogram 某个数值字段在当前母集下的分布直方图。
type ScreenerHistogram struct {
	Field string                 `json:"field"`
	Label string                 `json:"label"`
	Unit  string                 `json:"unit,omitempty"`
	Min   float64                `json:"min"`
	Max   float64                `json:"max"`
	Bins  []ScreenerHistogramBin `json:"bins"`
}

// ScreenerAggregate 动态板块 / 选股结果的实时聚合指标。
type ScreenerAggregate struct {
	AvgChangePct    *float64 `json:"avgChangePct,omitempty"`
	MedianChangePct *float64 `json:"medianChangePct,omitempty"`
	UpCount         int      `json:"upCount"`
	DownCount       int      `json:"downCount"`
	FlatCount       int      `json:"flatCount"`
	LimitUpCount    int      `json:"limitUpCount"`
	TotalAmount     float64  `json:"totalAmount"`
	LeaderCode      string   `json:"leaderCode,omitempty"`
	LeaderName      string   `json:"leaderName,omitempty"`
	LeaderChangePct *float64 `json:"leaderChangePct,omitempty"`
}

// ScreenerResult 一次选股筛选求值的完整回执。
type ScreenerResult struct {
	RuleFunnel        []RuleFunnelStat               `json:"ruleFunnel,omitempty"`
	UnknownItems      []screener.ScreenerUnknownItem `json:"unknownItems,omitempty"`
	Groups            []ScreenerGroupAggregate       `json:"groups,omitempty"`
	Spec              ScreenSpec                     `json:"spec"`
	Rows              []ScreenerRow                  `json:"rows"`
	UniverseCount     int                            `json:"universeCount"`
	ScopeCount        int                            `json:"scopeCount"`
	EvaluableCount    int                            `json:"evaluableCount"`
	UnknownCount      int                            `json:"unknownCount,omitempty"`
	MatchedCount      int                            `json:"matchedCount"`
	DataStatus        string                         `json:"dataStatus,omitempty"`        // ok | partial | stale | unavailable
	TargetDate        string                         `json:"targetDate,omitempty"`        // 本轮目标交易日（按交易阶段自动判定）
	QuoteDate         string                         `json:"quoteDate,omitempty"`         // 实际行情快照日期（与 TargetDate 分开）
	PendingSettlement bool                           `json:"pendingSettlement,omitempty"` // 今日盘后包尚未到齐，当前使用有效快照（待定稿）
	Truncated         bool                           `json:"truncated"`
	Summary           ScreenerAggregate              `json:"summary"`
	Histograms        []ScreenerHistogram            `json:"histograms"`
	AsOf              string                         `json:"asOf"`
	FetchedAt         string                         `json:"fetchedAt"`
	Provider          string                         `json:"provider"`
	Stale             bool                           `json:"stale"`
	ArchiveDays       int                            `json:"archiveDays,omitempty"`
	ArchiveMissing    int                            `json:"archiveMissing,omitempty"`
	Error             string                         `json:"error,omitempty"`
}

// DynamicBoardSummary 用于自选栏「动态板块」、板块页「动态板块」Tab、键盘精灵的轻量聚合条目。
type DynamicBoardSummary struct {
	ID                string   `json:"id"`
	Name              string   `json:"name"`
	Description       string   `json:"description,omitempty"`
	MatchedCount      int      `json:"matchedCount"`
	EvaluableCount    int      `json:"evaluableCount,omitempty"`
	UnknownCount      int      `json:"unknownCount,omitempty"`
	DataStatus        string   `json:"dataStatus,omitempty"`        // ok | partial | stale | unavailable
	TargetDate        string   `json:"targetDate,omitempty"`        // 本轮目标交易日
	QuoteDate         string   `json:"quoteDate,omitempty"`         // 实际行情日期
	PendingSettlement bool     `json:"pendingSettlement,omitempty"` // 今日盘后包尚未到齐（待定稿）
	Stale             bool     `json:"stale,omitempty"`
	ArchiveDays       int      `json:"archiveDays,omitempty"`
	ArchiveMissing    int      `json:"archiveMissing,omitempty"`
	AvgChangePct      *float64 `json:"avgChangePct,omitempty"`
	UpCount           int      `json:"upCount"`
	DownCount         int      `json:"downCount"`
	LimitUpCount      int      `json:"limitUpCount"`
	TotalAmount       float64  `json:"totalAmount"`
	LeaderCode        string   `json:"leaderCode,omitempty"`
	LeaderName        string   `json:"leaderName,omitempty"`
	LeaderChangePct   *float64 `json:"leaderChangePct,omitempty"`
	RuleCount         int      `json:"ruleCount"`
	BuiltIn           bool     `json:"builtIn,omitempty"`
	AsOf              string   `json:"asOf,omitempty"`
	Provider          string   `json:"provider,omitempty"`
	Error             string   `json:"error,omitempty"`
}

// GetScreenerCatalog 返回统一 6 大域字段目录、39 个中文形态积木、24 指标术语词典与自定义指标清单（单一真源）。
func GetScreenerCatalog() ScreenerCatalog {
	customs, _ := ListCustomIndicators()
	return ScreenerCatalog{
		Fields:            screener.Catalog(),
		ReadyCount:        len(screener.ReadyCatalog()),
		Blocks:            screener.Blocks(),
		IndicatorGlossary: screener.IndicatorGlossary(),
		CustomIndicators:  customs,
		Scopes:            []string{"all", "market", "board", "pool", "group", "codes"},
		FutureLayers:      []string{"L2: 多日均线/K线形态/24项超级图表指标（已接入）", "L3: 事件排雷、两融北向与3年估值分位（M4 已接入）", "L4: 自定义指标引擎与 AI 自然语言草案（已接入）"},
	}
}

type screenerUniverse struct {
	rows            []ScreenerRow
	tradeDate       string
	asOf            string
	fetchedAt       string
	provider        string
	finalized       bool
	stale           bool
	archiveDays     int
	archiveMissing  int
	poolUnavailable map[string]bool // 逐池不可用标记（zt/zb/dt/yzt）：区分「确认不在池里」与「池数据未取到」
	errText         string
}

const screenerArchiveWindowDays = 10

var (
	screenerBackfillMu    sync.Mutex
	screenerBackfillGoing bool
	screenerBackfillLast  time.Time

	bkScopeCacheMu sync.Mutex
	bkScopeCache   = map[string]struct {
		codes map[string]struct{}
		at    time.Time
	}{}
)

func screenerRowsCompleteMeta(rows []ScreenerRow) bool {
	if len(rows) == 0 {
		return false
	}
	priced := 0
	for i := range rows {
		r := &rows[i]
		if r.Price == nil || *r.Price <= 0 {
			continue
		}
		if r.Volume != nil && *r.Volume == 0 {
			continue
		}
		priced++
		if r.Turnover == nil || r.FloatMV == nil || r.TotalMV == nil {
			return false
		}
	}
	return priced > 0
}

// screenerUniverseComplete 判断盘后快照是否真正完整（无陈旧/报错、四池全部可用、活跃股无换手/市值缺失），
// 仅在完整时才允许长期复用内存定稿快照；缺字段或池失败时必须允许后续重取补齐。
func screenerUniverseComplete(u *screenerUniverse) bool {
	if u == nil || u.stale || u.errText != "" || len(u.rows) == 0 {
		return false
	}
	if len(u.poolUnavailable) > 0 {
		return false
	}
	return screenerRowsCompleteMeta(u.rows)
}

func buildScreenerRowsFromSnapshot(rows []MarketSnapshotRow) ([]ScreenerRow, map[string]int) {
	byCode := make(map[string]int, len(rows))
	out := make([]ScreenerRow, 0, len(rows))
	for _, r := range rows {
		derived, ok := contract.DeriveQuoteRow(r.Code, r.Suspended, r.Price, r.Open, r.PreClose, r.High, r.Low, r.LimitUp)
		if !ok {
			continue
		}
		code := derived.Code
		byCode[code] = len(out)
		row := ScreenerRow{
			Code:          code,
			Name:          r.Name,
			Price:         r.Price,
			Open:          r.Open,
			PreClose:      r.PreClose,
			High:          r.High,
			Low:           r.Low,
			LimitUp:       r.LimitUp,
			LimitDown:     r.LimitDown,
			Amplitude:     r.Amplitude,
			Speed:         r.Speed,
			Volume:        r.Volume,
			Amount:        r.Amount,
			Turnover:      r.Turnover,
			VolumeRatio:   r.VolumeRatio,
			TotalMV:       r.TotalMV,
			FloatMV:       r.FloatMV,
			PE:            r.PE,
			PEStatic:      r.PEStatic,
			PB:            r.PB,
			DividendYield: r.DividendYield,
			MainNet:       r.MainNet,
			MainNetPct:    r.MainNetPct,
			Industry:      r.Industry,
			Board:         r.Board,
			ListDate:      screenerListDate(r.ListDate),
			IsST:          r.IsST,
			Suspended:     r.Suspended,
			AsOf:          r.AsOf,
		}
		row.applyQuoteDerived(derived)
		row.ListDays = computeListDays(row.ListDate, rowQuoteDate(&row, ""))
		out = append(out, row)
	}
	return out, byCode
}

func (r *ScreenerRow) applyQuoteDerived(d contract.QuoteDerived) {
	r.ChangeAmount, r.ChangePct, r.OpenPct, r.LimitUpDistPct = d.ChangeAmount, d.ChangePct, d.OpenPct, d.LimitUpDistPct
	if r.Suspended || d.Amplitude != nil {
		r.Amplitude = d.Amplitude
	} else if r.Amplitude != nil {
		if value, ok := contract.Num(*r.Amplitude); !ok || value < 0 {
			r.Amplitude = nil
		}
	}
}

// startBackgroundArchiveBackfill 异步把缺失的历史交易日（如 3 天未开软件）的四池交给四池数据集在线补齐，
// 不阻塞当前界面渲染，已完整定稿的日期自动跳过。
func startBackgroundArchiveBackfill(expectedDates []string) {
	if db.Dao == nil || len(expectedDates) <= 1 {
		return
	}
	screenerBackfillMu.Lock()
	now := resolve.OfflineSystemClock().Now()
	if screenerBackfillGoing || now.Sub(screenerBackfillLast) < 2*time.Minute {
		screenerBackfillMu.Unlock()
		return
	}
	screenerBackfillGoing = true
	screenerBackfillLast = now
	screenerBackfillMu.Unlock()

	// 出发时就拿带代号的 ctx：路上换过库（测试换库），排下的补数整批丢弃。
	ctx := resolve.BackfillContext()
	go func() {
		defer func() {
			screenerBackfillMu.Lock()
			screenerBackfillGoing = false
			screenerBackfillMu.Unlock()
		}()
		// 历史缺口：四池与全市场行情交给各自数据集的后台补数（只用在线源）
		pools.Prefetch(ctx, expectedDates)
		quotes.Prefetch(ctx, expectedDates)
	}()
}

// loadPoolFromArchiveOrOnline 四池统一经解析器：离线模式直读定稿库（pools.SettledOn），在线按来源能力解析并定稿。
func loadPoolFromArchiveOrOnline(ctx context.Context, tradeDate string, _ bool, forceRefresh bool) PoolSnapshot {
	if resolve.Offline(ctx) && strings.TrimSpace(tradeDate) != "" {
		if snap, ok := pools.SettledOn(ctx, tradeDate); ok {
			return snap
		}
	}
	if forceRefresh {
		ctx = resolve.WithBypassMemo(ctx)
	}
	return pools.Snapshot(ctx, tradeDate)
}

type screenerUniverseDeps struct {
	screenSnapshot func(context.Context, bool, []string) MarketSnapshotBundle
	loadPool       func(ctx context.Context, tradeDate string, finalized bool, forceRefresh bool) PoolSnapshot
	prefetchPools  func([]string)
}

func defaultScreenerUniverseDeps() screenerUniverseDeps {
	return screenerUniverseDeps{
		screenSnapshot: func(ctx context.Context, refresh bool, fields []string) MarketSnapshotBundle {
			return market.BundleFrom(quotes.ScreenSnapshot(ctx, refresh, fields))
		},
		loadPool:      loadPoolFromArchiveOrOnline,
		prefetchPools: startBackgroundArchiveBackfill,
	}
}

func loadScreenerUniverseWithDeps(ctx context.Context, clock resolve.Clock, forceRefresh bool, deps screenerUniverseDeps) screenerUniverse {
	return loadScreenerUniverseWithDepsAndFields(ctx, clock, forceRefresh, deps, nil)
}

func loadScreenerUniverseWithDepsAndFields(ctx context.Context, clock resolve.Clock, forceRefresh bool, deps screenerUniverseDeps, fields []string) screenerUniverse {
	if clock.Now == nil || clock.Calendar == nil {
		clock = resolve.OfflineSystemClock()
	}
	clock = clock.ForContext(ctx)
	loc := clock.Location
	if loc == nil {
		loc = market.TradingLocation
	}
	now := clock.Now().In(loc)
	phase := clock.PhaseAt(market.TDXDailyFinalizeAfter)
	isClosed := phase == resolve.PhaseClosing || phase == resolve.PhaseClosed || phase == resolve.PhaseNonTrading || phase == resolve.PhaseBeforeOpen
	var expectedDates []string
	latestClosedDate := ""
	if latest, err := clock.LatestDay(); err == nil && latest != "" {
		anchor := latest
		if phase == resolve.PhaseAuction || phase == resolve.PhaseContinuous || phase == resolve.PhaseLunch {
			if prev, errPrev := clock.PrevTradingDay(latest); errPrev == nil {
				anchor = prev
			} else {
				anchor = ""
			}
		}
		if anchor != "" {
			if dates, errBack := clock.TradingDaysBack(anchor, screenerArchiveWindowDays); errBack == nil && len(dates) > 0 {
				expectedDates = dates
				latestClosedDate = dates[0]
			}
		}
	}

	// 异步自愈较早缺失/异常交易日（例如 3 天未开软件），绝不阻塞当前查询；离线模式不触发后台联网
	if deps.prefetchPools != nil && len(expectedDates) > 1 && !resolve.Offline(ctx) {
		deps.prefetchPools(expectedDates)
	}

	// 全市场快照统一由 datasets/quotes（resolve.GormStore）做单一持久化、内存复用与定稿校验，
	// 选股器不再另建内存 TTL 缓存或影子日归档表，避免遮挡上游刷新或与解析器定稿口径分叉。
	var bundle MarketSnapshotBundle
	if deps.screenSnapshot != nil {
		bundle = deps.screenSnapshot(ctx, forceRefresh, fields)
	}

	tradeDate := market.SnapshotTradeDate(bundle.AsOf)
	if tradeDate == "" {
		if latestClosedDate != "" && isClosed {
			tradeDate = latestClosedDate
		} else {
			tradeDate = now.Format(time.DateOnly)
		}
	}
	rows, byCode := buildScreenerRowsFromSnapshot(bundle.Rows)
	finalized := isClosed &&
		!bundle.Partial &&
		!bundle.Stale &&
		bundle.Error == "" &&
		market.SnapshotTradeDate(bundle.AsOf) == tradeDate &&
		market.SnapshotIsPostClose(bundle.AsOf) &&
		market.SnapshotRowsPostCloseForDate(bundle.Rows, tradeDate) &&
		screenerRowsCompleteMeta(rows)

	out := screenerUniverse{
		rows:      rows,
		tradeDate: tradeDate,
		asOf:      bundle.AsOf,
		fetchedAt: bundle.FetchedAt,
		provider:  bundle.Provider,
		finalized: finalized,
		stale:     bundle.Stale,
	}
	if len(bundle.Rows) == 0 {
		out.errText = bundle.Error
	}

	if deps.loadPool != nil {
		pool := deps.loadPool(ctx, tradeDate, finalized, forceRefresh)
		mergePoolIntoUniverse(&out, byCode, pool)
	}
	enrichIndustryFromDB(out.rows, tradeDate)

	if out.fetchedAt == "" {
		out.fetchedAt = now.Format(time.DateTime)
	}
	out.finalized = out.finalized && screenerUniverseComplete(&out)
	if out.finalized && out.provider != "" && !strings.HasPrefix(out.provider, "收盘定稿") {
		out.provider = "收盘定稿 · " + out.provider
	}
	out.archiveDays, out.archiveMissing = countArchiveCoverage(ctx, expectedDates)
	return out
}

func countArchiveCoverage(ctx context.Context, expectedDates []string) (archived int, missing int) {
	if len(expectedDates) == 0 {
		return 0, 0
	}
	archived = sources.Cache().CountStoredDates(ctx, "tdx.day", "rows", expectedDates)
	missing = len(expectedDates) - archived
	if missing < 0 {
		missing = 0
	}
	return archived, missing
}

func enrichIndustryFromDB(rows []ScreenerRow, snapshotDate string) {
	type stockBasic struct {
		TsCode   string
		Industry string
		ListDate string
	}
	for i := range rows {
		rows[i].ListDate = screenerListDate(rows[i].ListDate)
	}
	for _, table := range []string{"tushare_stock_basic", "stock_basic"} {
		if db.Dao == nil {
			break
		}
		missing := make(map[string]*ScreenerRow)
		for i := range rows {
			r := &rows[i]
			if r.Industry == "" || r.ListDate == "" {
				missing[r.Code] = r
			}
		}
		if len(missing) == 0 {
			break
		}
		if !db.Dao.Migrator().HasTable(table) {
			continue
		}
		cols := "ts_code, industry"
		if db.Dao.Migrator().HasColumn(table, "list_date") {
			cols += ", list_date"
		}
		var basics []stockBasic
		if err := db.Dao.Table(table).Select(cols).Find(&basics).Error; err != nil {
			continue
		}
		for _, b := range basics {
			if r := missing[contract.NormalizeQuoteInput(b.TsCode)]; r != nil {
				if r.Industry == "" {
					r.Industry = strings.TrimSpace(b.Industry)
				}
				if r.ListDate == "" {
					r.ListDate = screenerListDate(b.ListDate)
				}
			}
		}
	}
	if db.Dao != nil {
		var needInd []*ScreenerRow
		for i := range rows {
			if rows[i].Industry == "" {
				needInd = append(needInd, &rows[i])
			}
		}
		if len(needInd) > 0 {
			if indMap := securitycatalog.StockIndustryMap(db.Dao); len(indMap) > 0 {
				for _, r := range needInd {
					if ind := indMap[r.Code]; ind != "" {
						r.Industry = ind
					}
				}
			}
		}
	}
	for i := range rows {
		r := &rows[i]
		if r.ListDays == nil {
			r.ListDays = computeListDays(r.ListDate, rowQuoteDate(r, snapshotDate))
		}
	}
}

func screenerListDate(raw string) string {
	date, ok := contract.NormalizeAsOf(raw, "", "")
	if ok && len(date) == len(time.DateOnly) {
		return date
	}
	return ""
}

func poolUnavailableMap(pool PoolSnapshot, expectedDate string) map[string]bool {
	out := map[string]bool{}
	allDown := pool.Status == contract.StatusUnavailable ||
		pool.Status == contract.StatusStale ||
		strings.TrimSpace(pool.Errors["date"]) != ""
	if !allDown && pool.Date != "" && expectedDate != "" {
		if strings.ReplaceAll(strings.TrimSpace(pool.Date), "-", "") != strings.ReplaceAll(strings.TrimSpace(expectedDate), "-", "") {
			allDown = true
		}
	}
	for _, k := range market.PoolKinds {
		if allDown || strings.TrimSpace(pool.Errors[k]) != "" {
			out[strings.ToLower(k)] = true
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func mergePoolIntoUniverse(u *screenerUniverse, byCode map[string]int, pool PoolSnapshot) {
	unavail := poolUnavailableMap(pool, u.tradeDate)
	u.poolUnavailable = unavail
	apply := func(items []PoolStock, tag string) {
		if unavail[tag] {
			return
		}
		for _, p := range items {
			code, valid := contract.NormalizeCode(p.Code)
			if !valid {
				continue
			}
			idx, ok := byCode[code]
			if !ok {
				idx = len(u.rows)
				byCode[code] = idx
				u.rows = append(u.rows, ScreenerRow{
					Code:     code,
					Name:     p.Name,
					Price:    p.Price,
					Amount:   p.Amount,
					FloatMV:  p.FloatMV,
					Turnover: p.Turnover,
					Industry: p.Industry,
					Board:    studyStockBoard(code),
					IsST:     strings.Contains(strings.ToUpper(p.Name), "ST"),
				})
			}
			row := &u.rows[idx]
			switch tag {
			case "zt":
				row.InZT = true
			case "zb":
				row.InZB = true
			case "yzt":
				row.InYZT = true
			case "dt":
				row.InDT = true
			}
			if p.BoardCount != nil {
				v := *p.BoardCount
				row.BoardCount = &v
			}
			if p.PrevBoard != nil {
				v := *p.PrevBoard
				row.PrevBoard = &v
			}
			if p.Days != nil {
				v := *p.Days
				row.Days = &v
			}
			if p.Boards != nil {
				v := *p.Boards
				row.Boards = &v
			}
			if tag == "zt" && p.SealBreaks != nil {
				v := *p.SealBreaks
				row.SealBreaks = &v
			}
			if p.SealFund != nil {
				v := *p.SealFund
				row.SealFund = &v
			}
			if strings.TrimSpace(p.FirstSeal) != "" && row.FirstSeal == "" {
				row.FirstSeal = strings.TrimSpace(p.FirstSeal)
			}
			if strings.TrimSpace(p.LastSeal) != "" && row.LastSeal == "" {
				row.LastSeal = strings.TrimSpace(p.LastSeal)
			}
			if strings.TrimSpace(p.BoardType) != "" && row.BoardType == "" {
				row.BoardType = strings.TrimSpace(p.BoardType)
			}
			if p.Promoted != nil {
				v := *p.Promoted
				row.Promoted = &v
			}
			if p.SucRate != nil {
				v := *p.SucRate
				row.SucRate = &v
			}
			if p.Again != nil {
				v := *p.Again
				row.Again = &v
			}
			if row.Amplitude == nil && p.Amplitude != nil {
				v := *p.Amplitude
				row.Amplitude = &v
			}
			if strings.TrimSpace(p.Reason) != "" && row.Reason == "" {
				row.Reason = strings.TrimSpace(p.Reason)
			}
			if strings.TrimSpace(p.Industry) != "" && row.Industry == "" {
				row.Industry = strings.TrimSpace(p.Industry)
			}
			if row.Price == nil && p.Price != nil {
				row.Price = p.Price
			}
			if row.Amount == nil && p.Amount != nil {
				row.Amount = p.Amount
			}
			if row.FloatMV == nil && p.FloatMV != nil {
				row.FloatMV = p.FloatMV
			}
			if row.Turnover == nil && p.Turnover != nil {
				row.Turnover = p.Turnover
			}
			prevChangePct := row.ChangePct
			d, _ := contract.DeriveQuoteRow(code, row.Suspended, row.Price, row.Open, row.PreClose, row.High, row.Low, row.LimitUp)
			row.applyQuoteDerived(d)
			if !row.Suspended && row.ChangePct == nil {
				if p.ChangePct != nil {
					if v, ok := contract.Num(*p.ChangePct); ok {
						row.ChangePct = &v
					}
				} else if prevChangePct != nil {
					if v, ok := contract.Num(*prevChangePct); ok {
						row.ChangePct = &v
					}
				}
			}
			computePoolRatios(row)
		}
	}
	apply(pool.ZT, "zt")
	apply(pool.ZB, "zb")
	apply(pool.YZT, "yzt")
	apply(pool.DT, "dt")
	if u.asOf == "" && pool.Date != "" {
		u.asOf = pool.Date
	}
	if u.fetchedAt == "" && pool.FetchedAt != "" {
		u.fetchedAt = pool.FetchedAt
	}
	if u.provider == "" && pool.Provider != "" {
		u.provider = pool.Provider
	}
}

// ScreenerStudyRequest 同引擎历史命中验证请求参数（桌面端与 MCP 共用）。
type ScreenerStudyRequest struct {
	Spec         ScreenSpec `json:"spec"`
	Expressions  []string   `json:"expressions,omitempty"`  // 可选：直接传公式列表
	LookbackDays int        `json:"lookbackDays,omitempty"` // 历史加载交易日数（默认 120）
	StartDate    string     `json:"startDate,omitempty"`    // 统计起始日 YYYY-MM-DD
	EndDate      string     `json:"endDate,omitempty"`      // 统计截止日 YYYY-MM-DD（空=最近已收盘交易日）
	CooldownDays int        `json:"cooldownDays,omitempty"` // 单股冷却去重天数（默认 10）
	Horizons     []int      `json:"horizons,omitempty"`     // 持有期天数（默认 [1,3,5,10,20]）
	MaxHits      int        `json:"maxHits,omitempty"`      // 返回明细样本上限（默认 200）
}

// StudyStockScreener 使用与实时选股完全一致的公式引擎在本地通达信盘后日线面板上执行历史命中验证
// （回放日定点前复权 + 单股冷却去重 + T+1 开盘可交易性过滤 + 1/3/5/10/20 日全收益与市场超额统计）。
func StudyStockScreener(ctx context.Context, req ScreenerStudyRequest) (*screener.StudyResult, error) {
	return studyStockScreenerWithClock(ctx, resolve.OfflineSystemClock(), req)
}

func studyStockScreenerWithClock(ctx context.Context, clk resolve.Clock, req ScreenerStudyRequest) (*screener.StudyResult, error) {
	spec := normalizeScreenSpec(req.Spec)
	customs, _ := ListCustomIndicators()
	programs, matchStock, err := screener.CompileStudySpecWithCustom(spec, req.Expressions, customs)
	if err != nil {
		return nil, err
	}
	var shareCap map[string]map[string]market.ShareCapital
	needsShareCap := false
	maxReqBars := 1
	for _, p := range programs {
		if p == nil {
			continue
		}
		if reqBars := p.RequiredBars(); reqBars > maxReqBars {
			maxReqBars = reqBars
		}
		if p.UsesShareCapital() {
			needsShareCap = true
		}
	}
	if needsShareCap {
		lookback := req.LookbackDays
		if lookback <= 0 {
			lookback = max(120, maxReqBars+60)
		}
		lookback = max(lookback, maxReqBars+5)
		wantCapDates := lookback + maxReqBars + 60
		if strings.TrimSpace(req.StartDate) != "" {
			wantCapDates = 0
		}
		stored, _ := sources.TDXStoredDates(resolve.WithOffline(ctx), req.EndDate, wantCapDates)
		if len(stored) > 0 {
			if caps, capErr := sources.ShareCapitalSeries(ctx, stored); capErr == nil && len(caps) > 0 {
				shareCap = caps
			}
		}
	}
	return screener.StudyHistory(ctx, clk, programs, screener.StudyOptions{
		StartDate:    req.StartDate,
		EndDate:      req.EndDate,
		CooldownDays: req.CooldownDays,
		Horizons:     req.Horizons,
		ExcludeST:    spec.Exclude.ExcludeST || spec.ExcludeST,
		MaxHits:      req.MaxHits,
		MatchStock:   matchStock,
		ShareCapital: shareCap,
	}, req.LookbackDays)
}

func studyStockBoard(code string) string {
	bare := strings.TrimSpace(code)
	if len(bare) > 6 {
		bare = bare[len(bare)-6:]
	}
	return contract.BoardForCode(contract.NormalizeQuoteInput(code))
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

// ValidateScreenSpecDraft 校验筛选草案，无需加载行情或修改已保存的配置。
func ValidateScreenSpecDraft(spec ScreenSpec) ScreenSpecDraftValidation {
	customs, _ := ListCustomIndicators()
	return screener.ValidateDraftWithCustom(spec, customs)
}

func RunStockScreener(ctx context.Context, spec ScreenSpec) ScreenerResult {
	force := spec.ForceRefresh
	plan, err := compileScreen(spec)
	spec = normalizeScreenSpec(spec)
	if err != nil {
		return evaluatePreparedScreen(ctx, resolve.Clock{}, spec, screenerUniverse{}, nil, "", true, nil, plan, err).result
	}
	clock := screener.ScanClock(ctx)
	u := loadScreenerUniverseWithDepsAndFields(ctx, clock, force, defaultScreenerUniverseDeps(), plan.appendSnapshotFields(nil))
	scopeFilter, scopeWarning := buildScopeFilter(ctx, spec.Scope)
	return evaluatePreparedScreen(ctx, clock, spec, u, scopeFilter, scopeWarning, true, nil, plan, nil).result
}

// EvaluateDynamicBoardSummaries 在同一份全市场+池子快照及共享历史日线面板上一次性评估全部已保存的动态板块。
func EvaluateDynamicBoardSummaries(ctx context.Context) ([]DynamicBoardSummary, error) {
	boards, err := ListDynamicBoards()
	if err != nil {
		return nil, err
	}
	if len(boards) == 0 {
		return []DynamicBoardSummary{}, nil
	}
	type preparedBoard struct {
		spec ScreenSpec
		plan compiledScreen
		err  error
	}
	prepared := make([]preparedBoard, 0, len(boards))
	var fields []string
	needDays := 0
	for _, spec := range boards {
		spec = normalizeScreenSpec(spec)
		plan, compileErr := compileScreen(spec)
		prepared = append(prepared, preparedBoard{spec, plan, compileErr})
		if compileErr == nil {
			fields = plan.appendSnapshotFields(fields)
			needDays = max(needDays, plan.criteriaHistoryDays(spec))
		}
	}
	clk := screener.ScanClock(ctx)
	u := loadScreenerUniverseWithDepsAndFields(ctx, clk, false, defaultScreenerUniverseDeps(), fields)
	var sharedPanel *screener.Panel
	if needDays > 0 {
		sharedPanel = loadPanelAndEnqueueBackfill(ctx, clk, "", needDays)
	}
	out := make([]DynamicBoardSummary, 0, len(boards))
	for _, board := range prepared {
		b := board.spec
		scopeFilter, scopeWarning := buildScopeFilter(ctx, b.Scope)
		res := evaluatePreparedScreen(ctx, clk, b, u, scopeFilter, scopeWarning, false, sharedPanel, board.plan, board.err).result
		enabledRules := len(screener.EffectiveRuleTree(b).ActiveRules())
		out = append(out, DynamicBoardSummary{
			ID:                b.ID,
			Name:              b.Name,
			Description:       b.Description,
			MatchedCount:      res.MatchedCount,
			EvaluableCount:    res.EvaluableCount,
			UnknownCount:      res.UnknownCount,
			DataStatus:        res.DataStatus,
			TargetDate:        res.TargetDate,
			QuoteDate:         res.QuoteDate,
			PendingSettlement: res.PendingSettlement,
			Stale:             res.Stale,
			ArchiveDays:       res.ArchiveDays,
			ArchiveMissing:    res.ArchiveMissing,
			AvgChangePct:      res.Summary.AvgChangePct,
			UpCount:           res.Summary.UpCount,
			DownCount:         res.Summary.DownCount,
			LimitUpCount:      res.Summary.LimitUpCount,
			TotalAmount:       res.Summary.TotalAmount,
			LeaderCode:        res.Summary.LeaderCode,
			LeaderName:        res.Summary.LeaderName,
			LeaderChangePct:   res.Summary.LeaderChangePct,
			RuleCount:         enabledRules,
			BuiltIn:           b.BuiltIn,
			AsOf:              res.AsOf,
			Provider:          res.Provider,
			Error:             res.Error,
		})
	}
	return out, nil
}

func buildScopeFilter(ctx context.Context, scope ScreenScope) (map[string]struct{}, string) {
	switch scope.Kind {
	case "codes":
		set := make(map[string]struct{}, len(scope.Codes))
		for _, code := range screener.CanonicalCodeList(scope.Codes) {
			set[code] = struct{}{}
		}
		return set, ""
	case "group":
		gid, err := strconv.Atoi(strings.TrimSpace(scope.Value))
		if err != nil || db.Dao == nil {
			return nil, ""
		}
		set := make(map[string]struct{})
		if gid <= 0 {
			var list []FollowedStock
			_ = db.Dao.Where("is_del = 0").Find(&list).Error
			for _, f := range list {
				if norm := contract.NormalizeQuoteInput(f.StockCode); norm != "" {
					set[norm] = struct{}{}
				}
			}
		} else {
			if rows, err := NewStockGroupApi(db.Dao).GetGroupStockByGroupId(gid); err == nil {
				for _, r := range rows {
					if norm := contract.NormalizeQuoteInput(r.StockCode); norm != "" {
						set[norm] = struct{}{}
					}
				}
			}
		}
		return set, ""
	case "board":
		bk := strings.TrimSpace(scope.Value)
		if bk == "" {
			return nil, ""
		}
		bkScopeCacheMu.Lock()
		if entry, ok := bkScopeCache[bk]; ok && time.Since(entry.at) < 5*time.Minute {
			bkScopeCacheMu.Unlock()
			return entry.codes, ""
		}
		bkScopeCacheMu.Unlock()
		set := make(map[string]struct{})
		fetch := screenerBoardMembers(bk)
		for _, item := range fetch.Rows {
			if norm := contract.NormalizeQuoteInput(item.Code); norm != "" {
				set[norm] = struct{}{}
			}
		}
		if len(set) != fetch.Total || len(fetch.FailedPages) > 0 || fetch.Errors["roster"] != "" ||
			fetch.State == market.BKConstituentsUnavailable {
			return set, fmt.Sprintf("板块成分未取全（%d/%d），筛选仅覆盖已取得成员", len(set), fetch.Total)
		}
		if len(set) > 0 {
			bkScopeCacheMu.Lock()
			bkScopeCache[bk] = struct {
				codes map[string]struct{}
				at    time.Time
			}{codes: set, at: resolve.OfflineSystemClock().Now()}
			bkScopeCacheMu.Unlock()
		}
		return set, ""
	default:
		_ = ctx
		return nil, ""
	}
}

func evaluateScreenOnUniverse(spec ScreenSpec, u screenerUniverse, codeAllow map[string]struct{}, withHistograms bool) ScreenerResult {
	return evaluateScreenWithClock(context.Background(), resolve.Clock{}, spec, u, codeAllow, withHistograms, nil)
}

type compiledScreen struct {
	tree            *screener.ScreenRuleNode
	ruleExprs       map[*ScreenRule]*screener.Program
	sortExpr        *screener.Program
	fields          []string // 全部需要加载的字段（含排雷、规则与排序）
	maxBars         int      // 全部需要加载的历史窗口（含排序公式）
	criteriaFields  []string // 仅影响入选成员的字段（不含排序，供 stale/定稿判定）
	criteriaMaxBars int      // 仅影响入选成员的历史窗口（不含排序）
	usesShareCap    bool     // 任意规则或排序公式依赖逐日历史股本（换手率/市值/捕捞）
}

func compileScreen(spec ScreenSpec) (compiledScreen, error) {
	var plan compiledScreen
	customs, _ := ListCustomIndicators()
	draft := screener.ValidateDraftWithCustom(spec, customs)
	if !draft.Valid {
		return plan, errors.New(strings.Join(draft.Errors, "；"))
	}
	spec = draft.Normalized

	plan.tree = screener.EffectiveRuleTree(spec)
	plan.ruleExprs = make(map[*ScreenRule]*screener.Program)
	addCriteriaField := func(f string) {
		plan.fields = append(plan.fields, f)
		plan.criteriaFields = append(plan.criteriaFields, f)
	}
	if spec.Exclude.ExcludeST {
		addCriteriaField("is_st")
	}
	if spec.Exclude.ExcludeSuspended {
		addCriteriaField("suspended")
	}
	if spec.Exclude.ExcludeNewDays > 0 {
		addCriteriaField("list_days")
	}
	if len(spec.Exclude.ExcludeBoards) > 0 {
		addCriteriaField("board")
	}
	inspectProgram := func(prog *screener.Program, isCriteria bool) {
		req := prog.RequiredBars()
		idents := prog.UsedIdents()
		plan.maxBars = max(plan.maxBars, req)
		plan.fields = append(plan.fields, idents...)
		if prog.UsesShareCapital() {
			plan.usesShareCap = true
		}
		if isCriteria {
			plan.criteriaMaxBars = max(plan.criteriaMaxBars, req)
			plan.criteriaFields = append(plan.criteriaFields, idents...)
		}
	}
	for _, rule := range plan.tree.ActiveRules() {
		var source string
		switch rule.Field {
		case "expr":
			source, _ = rule.Value.(string)
		case "block":
			var err error
			source, _, err = screener.CompileBlockRule(*rule)
			if err != nil {
				return plan, fmt.Errorf("条件 %s 形态积木无效: %w", rule.ID, err)
			}
		default:
			if indExpr, matched, indErr := screener.CompileIndicatorFieldRule(*rule); matched {
				if indErr != nil {
					return plan, fmt.Errorf("条件 %s 指标规则无效: %w", rule.ID, indErr)
				}
				source = indExpr
			} else {
				addCriteriaField(rule.Field)
				continue
			}
		}
		prog, err := screener.CompileWithCustom(source, customs)
		if err != nil {
			return plan, fmt.Errorf("条件 %s 公式语法错误: %w", rule.ID, err)
		}
		plan.ruleExprs[rule] = prog
		inspectProgram(prog, true)
	}
	if spec.SortExpr == "" {
		plan.fields = append(plan.fields, spec.SortBy)
	} else {
		prog, err := screener.CompileWithCustom(spec.SortExpr, customs)
		if err != nil {
			return plan, fmt.Errorf("排序公式 sortExpr 语法错误: %w", err)
		}
		plan.sortExpr = prog
		inspectProgram(prog, false)
	}
	for _, field := range plan.fields {
		if field == "chip_profit_ratio" {
			plan.usesShareCap = true
			break
		}
	}
	return plan, nil
}

func maxExprDaysAcrossSpecs(specs []ScreenSpec) int {
	maxReq := 0
	for _, spec := range specs {
		plan, err := compileScreen(normalizeScreenSpec(spec))
		if err == nil {
			maxReq = max(maxReq, plan.criteriaHistoryDays(spec))
		}
	}
	return maxReq
}

func (plan compiledScreen) criteriaHistoryDays(spec ScreenSpec) int {
	// 调度/汇总共享面板仅按入选条件窗口计算。
	needs := computeAuxDatasetNeeds(plan.criteriaFields)
	return max(plan.criteriaMaxBars, needs.derivedDays, screener.ListingProofBars(spec.Exclude.ExcludeNewDays))
}

func (plan compiledScreen) appendSnapshotFields(fields []string) []string {
	for _, field := range plan.fields {
		switch field {
		case "fish_xyshsl", "fish_level", "fish_big_fish":
			field = "turnover"
		case "turnover", "float_mv", "total_mv", "pe_ttm", "pe_static", "pb", "dividend_yield", "main_net", "list_date":
		default:
			continue
		}
		if !slices.Contains(fields, field) {
			fields = append(fields, field)
		}
	}
	return fields
}

// loadPanelAndEnqueueBackfill 在请求路径中严格离线加载本地日线面板与日历缓存，
// 自动按交易阶段与目标日盘后包是否到齐切换模式；若有已收盘缺口且允许写入，异步送入后台补数。
func loadPanelAndEnqueueBackfill(ctx context.Context, clock resolve.Clock, targetDate string, wantDays int) *screener.Panel {
	if clock.Calendar == nil {
		clock = resolve.OfflineSystemClock()
	}
	panel := screener.LoadPanel(resolve.WithOffline(ctx), clock, targetDate, wantDays, screener.AdjustQFQ)
	if panel != nil {
		if customs, err := ListCustomIndicators(); err == nil && len(customs) > 0 {
			_ = panel.SetCustomIndicators(customs)
		}
	}
	if !resolve.Offline(ctx) && sources.Writable() {
		if panel.Coverage.CalendarError != "" {
			sources.ScheduleTDXWindowBackfill(targetDate, wantDays)
		} else if len(panel.Coverage.BackfillDates) > 0 {
			sources.BackfillTDXDays(panel.Coverage.BackfillDates)
		}
	}
	return panel
}

func snapshotOnlyScalars(row *ScreenerRow, isZB, isYZT float64, poolUnavail map[string]bool) map[string]float64 {
	scalars := map[string]float64{}
	if row.Turnover != nil {
		scalars["turnover"] = *row.Turnover
	}
	if row.VolumeRatio != nil {
		scalars["volume_ratio"] = *row.VolumeRatio
	}
	if row.Speed != nil {
		scalars["speed"] = *row.Speed
	}
	if row.FloatMV != nil {
		scalars["float_mv"] = *row.FloatMV
	}
	if row.TotalMV != nil {
		scalars["total_mv"] = *row.TotalMV
	}
	if row.MainNet != nil {
		scalars["main_net"] = *row.MainNet
	}
	if row.MainNetPct != nil {
		scalars["main_net_pct"] = *row.MainNetPct
	}
	if !poolUnavail["zt"] {
		if row.BoardCount != nil {
			scalars["board_count"] = float64(*row.BoardCount)
		}
		if row.SealFund != nil {
			scalars["seal_fund"] = *row.SealFund
		}
	}
	if !poolUnavail["yzt"] && row.PrevBoard != nil {
		scalars["prev_board"] = float64(*row.PrevBoard)
	}
	if !poolUnavail["zb"] && row.SealBreaks != nil {
		scalars["seal_breaks"] = float64(*row.SealBreaks)
	}
	if !math.IsNaN(isZB) {
		scalars["in_zb"] = isZB
	}
	if !math.IsNaN(isYZT) {
		scalars["in_yzt"] = isYZT
	}
	return scalars
}

func screenerRowToLiveBar(row *ScreenerRow, tradeDate string, isZB, isYZT float64, poolUnavail map[string]bool) screener.LiveBar {
	scalars := snapshotOnlyScalars(row, isZB, isYZT, poolUnavail)
	inZT := row.InZT
	inDT := row.InDT
	return screener.LiveBar{
		Date:      tradeDate,
		Name:      row.Name,
		Open:      row.Open,
		High:      row.High,
		Low:       row.Low,
		Close:     row.Price,
		PrevClose: row.PreClose,
		Volume:    row.Volume,
		Amount:    row.Amount,
		IsST:      row.IsST,
		InZT:      &inZT,
		InDT:      &inDT,
		Scalars:   scalars,
	}
}

func rowQuoteDate(row *ScreenerRow, fallback string) string {
	if row != nil {
		if d := market.SnapshotTradeDate(row.AsOf); d != "" {
			return d
		}
		if s := strings.TrimSpace(row.AsOf); len(s) >= 10 && s[4] == '-' && s[7] == '-' {
			return s[:10]
		}
	}
	return fallback
}

func floatPtrOrNil(v float64) *float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return nil
	}
	cp := v
	return &cp
}

func ptrPosVal(p *float64) float64 {
	if p == nil || *p <= 0 || math.IsNaN(*p) || math.IsInf(*p, 0) {
		return math.NaN()
	}
	return *p
}

func boolToFloat(b bool) float64 {
	if b {
		return 1
	}
	return 0
}

// scalarFieldNeedsDailyBar 判断标量字段是否依赖目标日当日行情。
func scalarFieldNeedsDailyBar(field string) bool {
	switch field {
	case "price", "change_pct", "amount", "volume", "amplitude", "in_zt", "in_dt",
		"pct_5d", "pct_10d", "pct_20d", "pct_60d", "pct_120d", "pct_250d",
		"drawdown_20d", "drawdown_60d", "pos_60d", "vol_ratio_5d", "vol_ratio_20d",
		"consec_up", "zt_count_10d", "zt_count_20d", "bias_20", "atr14_pct", "chip_profit_ratio":
		return true
	default:
		return false
	}
}

// scalarFieldNeedsSnapshot 判断标量字段是否依赖实时/收盘行情快照或四池（盘后日线包及独立辅助数据集无法独立提供）。
func scalarFieldNeedsSnapshot(field string) bool {
	switch field {
	case "price", "open", "high", "low", "pre_close", "change_pct", "amount", "volume", "amplitude",
		"is_st", "in_zt", "in_dt", "board", "industry", "list_date", "list_days", "code", "name", "suspended",
		"pct_5d", "pct_10d", "pct_20d", "pct_60d", "pct_120d", "pct_250d",
		"drawdown_20d", "drawdown_60d", "pos_60d", "vol_ratio_5d", "vol_ratio_20d",
		"consec_up", "zt_count_10d", "zt_count_20d", "bias_20", "atr14_pct", "chip_profit_ratio",
		"roe", "revenue", "revenue_yoy", "revenue_qoq", "net_profit", "profit_yoy", "profit_qoq",
		"gross_margin", "eps", "bps", "op_cash_per_share",
		"in_lhb", "lhb_net_buy", "lhb_deal_ratio",
		"sina_net_amount", "sina_net_pct",
		"concept_tags", "index_tags", "margin_balance", "margin_net_buy", "northbound_ratio",
		"earnings_forecast_type", "forecast_profit_yoy", "unlock_days", "reduce_plan", "buyback_active",
		"pledge_ratio", "inst_survey_30d", "hot_rank", "pe_percentile_3y", "pb_percentile_3y":
		return false
	default:
		return true
	}
}

// scalarFieldPoolDep 返回字段依赖的短线池标识（zt/zb/yzt/dt）；不依赖特定池返回空串。
func scalarFieldPoolDep(field string) string {
	switch field {
	case "in_zb":
		return "zb"
	case "in_yzt", "prev_board", "promoted":
		return "yzt"
	case "board_count", "days", "boards", "seal_breaks", "seal_fund", "seal_amount_ratio", "seal_mv_ratio",
		"first_seal", "last_seal", "board_type", "suc_rate", "again", "reason":
		return "zt"
	default:
		return ""
	}
}

// resolvedCandidate 单只标的在目标交易日上的唯一规范事实：
// L1 规则、L2 公式与最终展示行全部消费这份规范事实，消除盘后/盘中多路径分叉。
type resolvedCandidate struct {
	missing       bool // 显式请求但没有候选事实
	row           ScreenerRow
	live          screener.LiveBar
	dailyKnown    bool
	isZT          float64 // 1 / 0 / NaN，与 screener.Series.IsZT 同源
	isDT          float64 // 1 / 0 / NaN，与 screener.Series.IsDT 同源
	isZB          float64 // 1 / 0 / NaN，炸板池未取到或快照过期时为 NaN
	isYZT         float64 // 1 / 0 / NaN，昨涨停池未取到或快照过期时为 NaN
	snapshotKnown bool
}

// screenEvaluation 单次选股求值的完整内部结果（含未截断的逐股三态与命中明细，供动态板块状态机消费）。
type screenEvaluation struct {
	result               ScreenerResult
	outcomes             map[string]screener.EvalOutcome
	hitRows              map[string]ScreenerRow
	candidateRows        map[string]ScreenerRow
	hasTargetTDX         bool
	historyIncomplete    bool
	snapshotIncomplete   bool
	valuationIncomplete  bool
	minorPerStockPartial bool
}

// resolveEvalCandidates 从唯一权威源构建本轮候选集与规范事实：
//   - 盘后包已到齐（hasTargetTDX）：以目标日盘后包全市场标的与量价/涨跌停事实为准，再按代码补充有效收盘快照字段；
//   - 盘中 / 待定稿（!hasTargetTDX）：以快照标的为准，逐股校验行情日期，并用同一套 LimitFlags 计算三态涨跌停。
func resolveEvalCandidates(
	panel *screener.Panel,
	hasTargetTDX bool,
	targetDate string,
	evalDate string,
	quoteDate string,
	batchStale bool,
	u screenerUniverse,
	requested []string,
) []resolvedCandidate {
	poolUnavail := u.poolUnavailable
	snapByCode := make(map[string]ScreenerRow, len(u.rows))
	observed := make([]string, 0, len(u.rows))
	for _, row := range u.rows {
		snapByCode[row.Code] = row
		observed = append(observed, row.Code)
	}
	codes := screener.CandidateCodes(panel, evalDate, observed, requested)
	if hasTargetTDX {
		out := make([]resolvedCandidate, 0, len(codes))
		missingBasics := false
		for _, code := range codes {
			series := panel.ByCode[code]
			bar, ok := series.BarAtDate(targetDate)
			if !ok {
				missing := missingScreenerCandidate(code)
				missing.row.Name = snapByCode[code].Name
				if missing.row.Name == "" && series != nil {
					missing.row.Name = series.Name
				}
				out = append(out, missing)
				continue
			}
			row := ScreenerRow{
				Code:      code,
				Name:      bar.Name,
				Open:      floatPtrOrNil(bar.Open),
				High:      floatPtrOrNil(bar.High),
				Low:       floatPtrOrNil(bar.Low),
				Price:     floatPtrOrNil(bar.Close),
				PreClose:  floatPtrOrNil(bar.PrevClose),
				Volume:    floatPtrOrNil(bar.Volume),
				Amount:    floatPtrOrNil(bar.Amount),
				Board:     studyStockBoard(code),
				IsST:      bar.IsST,
				Suspended: !math.IsNaN(bar.Volume) && bar.Volume == 0,
				InZT:      !math.IsNaN(bar.IsZT) && bar.IsZT != 0,
				InDT:      !math.IsNaN(bar.IsDT) && bar.IsDT != 0,
				AsOf:      targetDate,
			}

			snapKnown := false
			isZB, isYZT := math.NaN(), math.NaN()
			if snap, exists := snapByCode[code]; exists {
				if row.Name == "" {
					row.Name = snap.Name
				}
				if snap.Board != "" {
					row.Board = snap.Board
				}
				if snap.Industry != "" {
					row.Industry = snap.Industry
				}
				row.ListDate = screenerListDate(snap.ListDate)
				row.ListDays = computeListDays(row.ListDate, targetDate)
				origDate := rowQuoteDate(&snap, quoteDate)
				snapAsOf := firstNonEmptyStr(snap.AsOf, u.asOf, quoteDate)
				if !batchStale && origDate == targetDate && market.SnapshotIsPostClose(snapAsOf) {
					snapKnown = true
					row.LimitUp = snap.LimitUp
					row.LimitDown = snap.LimitDown
					if snap.Amplitude != nil {
						row.Amplitude = snap.Amplitude
					}
					row.Speed = snap.Speed
					row.Turnover = snap.Turnover
					row.VolumeRatio = snap.VolumeRatio
					row.TotalMV = snap.TotalMV
					row.FloatMV = snap.FloatMV
					row.PE = snap.PE
					row.PEStatic = snap.PEStatic
					row.PB = snap.PB
					row.DividendYield = snap.DividendYield
					row.MainNet = snap.MainNet
					row.MainNetPct = snap.MainNetPct
					row.Suspended = row.Suspended || snap.Suspended
					if !poolUnavail["zb"] {
						row.InZB = snap.InZB
						isZB = boolToFloat(snap.InZB)
					}
					if !poolUnavail["yzt"] {
						row.InYZT = snap.InYZT
						row.PrevBoard = snap.PrevBoard
						row.Promoted = snap.Promoted
						isYZT = boolToFloat(snap.InYZT)
					}
					if !poolUnavail["zt"] {
						row.SealBreaks = snap.SealBreaks
						row.BoardCount = snap.BoardCount
						row.Days = snap.Days
						row.Boards = snap.Boards
						row.SealFund = snap.SealFund
						row.FirstSeal = snap.FirstSeal
						row.LastSeal = snap.LastSeal
						row.BoardType = snap.BoardType
						row.SucRate = snap.SucRate
						row.Again = snap.Again
						row.Reason = snap.Reason
						computePoolRatios(&row)
					}
				}
			}
			derived, _ := contract.DeriveQuoteRow(code, row.Suspended, row.Price, row.Open, row.PreClose, row.High, row.Low, row.LimitUp)
			row.applyQuoteDerived(derived)
			if row.Industry == "" || row.ListDate == "" {
				missingBasics = true
			}

			// 盘后包已到齐时，live 仅挂载快照专属标量，绝不传入 OHLCV 或 InZT/InDT 覆盖定稿事实
			live := screener.LiveBar{Date: targetDate, Name: row.Name, IsST: row.IsST}
			if snapKnown {
				live.Scalars = snapshotOnlyScalars(&row, isZB, isYZT, poolUnavail)
			}
			out = append(out, resolvedCandidate{
				row:           row,
				live:          live,
				dailyKnown:    true,
				isZT:          bar.IsZT,
				isDT:          bar.IsDT,
				isZB:          isZB,
				isYZT:         isYZT,
				snapshotKnown: snapKnown,
			})
		}
		if missingBasics && db.Dao != nil {
			tmp := make([]ScreenerRow, len(out))
			for i := range out {
				tmp[i] = out[i].row
			}
			enrichIndustryFromDB(tmp, targetDate)
			for i := range out {
				out[i].row.Industry = tmp[i].Industry
				out[i].row.ListDate = tmp[i].ListDate
				out[i].row.ListDays = tmp[i].ListDays
			}
		}
		return out
	}

	// 盘中 / 盘后待定稿：以快照为候选集，逐股校验行情日期，并统一通过 screener.LimitFlags 计算三态涨跌停
	out := make([]resolvedCandidate, 0, len(codes))
	for _, code := range codes {
		r, observed := snapByCode[code]
		if !observed {
			out = append(out, missingScreenerCandidate(code))
			continue
		}
		if r.Board == "" {
			r.Board = studyStockBoard(r.Code)
		}
		origDate := rowQuoteDate(&r, quoteDate)
		fresh := evalDate == "" || origDate == "" || origDate == evalDate
		if !fresh {
			skeleton := ScreenerRow{
				Code:     r.Code,
				Name:     r.Name,
				Board:    r.Board,
				Industry: r.Industry,
				ListDate: r.ListDate,
				ListDays: computeListDays(r.ListDate, evalDate),
				IsST:     r.IsST,
				AsOf:     r.AsOf,
			}
			out = append(out, resolvedCandidate{
				row:           skeleton,
				live:          screener.LiveBar{Date: evalDate, Name: r.Name, IsST: r.IsST},
				dailyKnown:    false,
				isZT:          math.NaN(),
				isDT:          math.NaN(),
				isZB:          math.NaN(),
				isYZT:         math.NaN(),
				snapshotKnown: false,
			})
			continue
		}
		row := r
		zt, dt := screener.LimitFlags(row.Code, row.Name, evalDate, ptrPosVal(row.Price), ptrPosVal(row.PreClose), row.InZT && !poolUnavail["zt"], row.InDT && !poolUnavail["dt"])
		// 明确停牌且可用池中不存在，才是已知的非涨跌停；缺行情本身不能补成 0。
		if row.Suspended && !poolUnavail["zt"] && !row.InZT {
			zt = 0
		}
		if row.Suspended && !poolUnavail["dt"] && !row.InDT {
			dt = 0
		}
		row.InZT = !math.IsNaN(zt) && zt != 0
		row.InDT = !math.IsNaN(dt) && dt != 0
		isZB := math.NaN()
		if !poolUnavail["zb"] {
			isZB = boolToFloat(row.InZB)
		} else {
			row.InZB = false
		}
		isYZT := math.NaN()
		if !poolUnavail["yzt"] {
			isYZT = boolToFloat(row.InYZT)
		} else {
			row.InYZT = false
			row.PrevBoard = nil
		}
		if poolUnavail["zt"] {
			row.SealBreaks = nil
			row.BoardCount = nil
			row.SealFund = nil
			row.Reason = ""
		}
		out = append(out, resolvedCandidate{
			row:           row,
			live:          screenerRowToLiveBar(&row, evalDate, isZB, isYZT, poolUnavail),
			dailyKnown:    true,
			isZT:          zt,
			isDT:          dt,
			isZB:          isZB,
			isYZT:         isYZT,
			snapshotKnown: true,
		})
	}
	return out
}

func missingScreenerCandidate(code string) resolvedCandidate {
	return resolvedCandidate{
		row: ScreenerRow{Code: code, Board: studyStockBoard(code)}, missing: true,
		isZT: math.NaN(), isDT: math.NaN(), isZB: math.NaN(), isYZT: math.NaN(),
	}
}

func evaluateScreenWithClock(ctx context.Context, clock resolve.Clock, spec ScreenSpec, u screenerUniverse, codeAllow map[string]struct{}, withHistograms bool, panel *screener.Panel) ScreenerResult {
	return evaluateScreenFull(ctx, clock, spec, u, codeAllow, "", withHistograms, panel).result
}

func evaluateScreenFull(ctx context.Context, clock resolve.Clock, spec ScreenSpec, u screenerUniverse, codeAllow map[string]struct{}, scopeWarning string, withHistograms bool, panel *screener.Panel) screenEvaluation {
	spec = normalizeScreenSpec(spec)
	plan, err := compileScreen(spec)
	return evaluatePreparedScreen(ctx, clock, spec, u, codeAllow, scopeWarning, withHistograms, panel, plan, err)
}

func evaluatePreparedScreen(ctx context.Context, clock resolve.Clock, spec ScreenSpec, u screenerUniverse, codeAllow map[string]struct{}, scopeWarning string, withHistograms bool, panel *screener.Panel, plan compiledScreen, compileErr error) screenEvaluation {
	ctx = screener.WithScanClock(ctx, clock)
	limit := spec.Limit
	if limit <= 0 {
		limit = 500
	}
	if limit > 2000 {
		limit = 2000
	}

	// 行情日期（整批快照/归档日期）与本轮目标交易日（由交易时钟按阶段判定）分开维护
	quoteDate := strings.TrimSpace(u.tradeDate)
	if quoteDate == "" && len(u.asOf) >= 10 {
		quoteDate = u.asOf[:10]
	}

	targetDate := ""
	calErr := ""
	if panel != nil && panel.Coverage.TargetDate != "" {
		targetDate = panel.Coverage.TargetDate
	} else if clock.Calendar != nil && clock.Now != nil {
		if latest, err := clock.LatestDay(); err == nil {
			targetDate = latest
		} else {
			calErr = err.Error()
		}
	}
	if targetDate == "" {
		targetDate = quoteDate
	}

	if compileErr != nil {
		return screenEvaluation{
			result: ScreenerResult{
				Spec:          spec,
				Rows:          []ScreenerRow{},
				UniverseCount: len(u.rows),
				DataStatus:    contract.StatusUnavailable,
				TargetDate:    targetDate,
				QuoteDate:     quoteDate,
				AsOf:          u.asOf,
				FetchedAt:     u.fetchedAt,
				Provider:      u.provider,
				Stale:         u.stale,
				Error:         compileErr.Error(),
			},
		}
	}

	auxNeeds := computeAuxDatasetNeeds(plan.fields)
	criteriaAuxNeeds := computeAuxDatasetNeeds(plan.criteriaFields)
	panelWantDays := max(plan.maxBars, auxNeeds.derivedDays, screener.ListingProofBars(spec.Exclude.ExcludeNewDays))
	criteriaWantDays := max(plan.criteriaMaxBars, criteriaAuxNeeds.derivedDays)
	// specNeedsSnapshot 仅由入选条件（范围/排雷/规则）决定，绝不受仅影响展示排序的 SortBy/SortExpr 干扰
	specNeedsSnapshot := spec.Scope.Kind == "pool"
	for _, field := range plan.criteriaFields {
		if _, ok := screener.FieldByID(field); ok && scalarFieldNeedsSnapshot(field) {
			specNeedsSnapshot = true
			break
		}
	}

	archiveDays := u.archiveDays
	archiveMissing := u.archiveMissing
	pendingSettlement := false
	errText := u.errText
	if panelWantDays > 0 {
		if panel == nil {
			panel = loadPanelAndEnqueueBackfill(ctx, clock, targetDate, panelWantDays)
		}
		if panel != nil && plan.usesShareCap && len(panel.Coverage.TargetDates) > 0 {
			if caps, capErr := sources.ShareCapitalSeries(ctx, panel.Coverage.TargetDates); capErr == nil && len(caps) > 0 {
				screener.AttachShareCapital(panel, caps)
			}
		}
		if panel.Coverage.TargetDate != "" {
			targetDate = panel.Coverage.TargetDate
		}
		// 覆盖统计与日历错误严格限定在入选策略自身的窗口内，不受排序公式或共享面板中其他更长板块影响
		if criteriaWantDays > 0 {
			archiveDays, archiveMissing = panel.WindowCoverage(criteriaWantDays)
			if panel.Coverage.CalendarError != "" {
				calErr = panel.Coverage.CalendarError
			}
			if calErr != "" && errText == "" {
				errText = "交易日历不可用: " + calErr
			}
		} else {
			archiveDays, archiveMissing = panel.WindowCoverage(1)
		}
		pendingSettlement = panel.Coverage.PendingSettlement
	} else if panel == nil && clock.Calendar != nil && clock.Now != nil && targetDate != "" {
		// 纯 L1 策略在目标日盘后包已落本地缓存时，与 L2 策略共享同一份定稿候选集和量价/涨跌停事实
		panel = screener.LoadSettledDay(ctx, targetDate)
	}

	hasTargetTDX := panel != nil && panel.Coverage.HasTargetTDX && targetDate != ""
	batchStale := u.stale || (targetDate != "" && quoteDate != "" && quoteDate != targetDate)

	// 目标日盘后包已到齐时，求值日固定为 targetDate；
	// 盘后包未到齐且快照回退旧归档时，查询页按旧 quoteDate 预览，同时状态强制标 stale。
	evalDate := targetDate
	if !hasTargetTDX && batchStale && quoteDate != "" {
		evalDate = quoteDate
	}

	scopeIncomplete := strings.TrimSpace(scopeWarning) != ""
	if spec.Scope.Kind == "pool" {
		pool := strings.ToLower(spec.Scope.Value)
		if u.poolUnavailable[pool] && (!hasTargetTDX || (pool != "zt" && pool != "dt")) {
			scopeIncomplete = true
			scopeWarning = market.PoolNameCN(strings.ToUpper(pool)) + "不可用"
		}
	}
	if scopeIncomplete {
		errText = strings.Trim(errText+"；"+strings.TrimSpace(scopeWarning), "；")
	}

	candidates := resolveEvalCandidates(panel, hasTargetTDX, targetDate, evalDate, quoteDate, batchStale, u, spec.Scope.Codes)
	sessionDay := ""
	if clock.Now != nil && clock.Calendar != nil {
		sessionDay = clock.ForContext(ctx).SessionDay(quotes.Spec().FinalizeAfter)
	}
	auxStatus := enrichCandidatesAuxDatasets(ctx, candidates, auxNeeds, evalDate, sessionDay, panel, u.poolUnavailable)
	if auxStatus.financialsWarning != "" {
		errText = strings.Trim(errText+"；财务快照："+auxStatus.financialsWarning, "；")
	}

	needsMainNet := slices.Contains(plan.fields, "main_net")
	needsMainNetPct := slices.Contains(plan.fields, "main_net_pct")
	if needsMainNet || needsMainNetPct {
		for _, candidate := range candidates {
			if !candidate.missing && ((needsMainNet && candidate.row.MainNet == nil) ||
				(needsMainNetPct && candidate.row.MainNetPct == nil)) {
				errText = strings.Trim(errText+"；"+screener.MainFlowCoverageNote, "；")
				break
			}
		}
	}

	outcomes := make(map[string]screener.EvalOutcome, len(candidates))
	hitRows := make(map[string]ScreenerRow)
	candidateRows := make(map[string]ScreenerRow, len(candidates))

	if spec.Scope.Kind == "codes" && codeAllow == nil {
		codeAllow, _ = buildScopeFilter(ctx, spec.Scope)
	}
	initial, funnel, prefilterUnknowns := screenPrefilters(spec, candidates, codeAllow, scopeIncomplete, hasTargetTDX, u.poolUnavailable, withHistograms, panel, evalDate, clock, u.asOf)

	var seriesByCandidate []*screener.Series
	var criteriaSeriesByCandidate []*screener.Series
	if plan.maxBars > 0 {
		seriesByCandidate = make([]*screener.Series, len(candidates))
		criteriaSeriesByCandidate = make([]*screener.Series, len(candidates))
	}
	seriesFor := func(i int) *screener.Series {
		if seriesByCandidate[i] == nil {
			item := &candidates[i]
			var base *screener.Series
			if panel != nil {
				base = panel.ByCode[item.row.Code]
			}
			seriesByCandidate[i] = screener.WithLiveBar(base, item.row.Code, item.live)
		}
		return seriesByCandidate[i]
	}
	criteriaSeriesFor := func(i int) *screener.Series {
		if criteriaSeriesByCandidate[i] == nil {
			criteriaSeriesByCandidate[i] = seriesFor(i).CausalWindow(evalDate, plan.criteriaMaxBars)
		}
		return criteriaSeriesByCandidate[i]
	}
	ruleResults, ruleFunnel := screener.EvalRuleTreeWithFunnel(len(candidates), initial, plan.tree,
		func(i int, rule *ScreenRule) (screener.EvalOutcome, string, *screener.HitEvidence, bool) {
			item := &candidates[i]
			if item.missing {
				return screener.EvalUnknown, "缺少该证券当日行情", nil, true
			}
			prog := plan.ruleExprs[rule]
			if prog == nil {
				outcome, reason, snapUnknown := evalScalarRule(item, *rule, u.poolUnavailable, auxStatus)
				return outcome, reason, nil, snapUnknown
			}
			criteriaSeries := criteriaSeriesFor(i)
			outcome, evidence := prog.EvalEvidenceAtDate(criteriaSeries, evalDate)
			if outcome == screener.EvalUnknown {
				snapUnknown := prog.UsesSnapshot() && (!item.snapshotKnown || seriesFor(i).Len() >= prog.RequiredBars())
				return outcome, prog.UnknownReason(criteriaSeries, evalDate), nil, snapUnknown
			}
			if outcome == screener.EvalHit {
				if evidence != nil {
					return outcome, evidence.Summary, evidence, false
				}
				return outcome, prog.Source, nil, false
			}
			return outcome, "", nil, false
		}, withHistograms, func(i int) (string, string) {
			return candidates[i].row.Code, candidates[i].row.Name
		})
	funnel = append(funnel, ruleFunnel...)

	matched := make([]ScreenerRow, 0, len(candidates))
	var scoped []ScreenerRow
	scopeCount, evaluable, unknownCount := 0, 0, 0
	// 若入选规则依赖 3 年估值分位且 36 个完整月度截面尚未全部补齐，交互查询保留预览分位，但动态板块不得据此改写成员或提前定稿。
	valuationIncomplete := criteriaAuxNeeds.valuation && auxStatus.valuationHistoryIncomplete
	snapshotIncomplete := scopeIncomplete || valuationIncomplete
	for i, item := range candidates {
		row := item.row
		candidateRows[row.Code] = row
		if initial[i] == screener.EvalMiss {
			outcomes[row.Code] = screener.EvalMiss
			continue
		}
		scopeCount++
		if withHistograms {
			scoped = append(scoped, row)
		}

		rr := ruleResults[i]
		outcomes[row.Code] = rr.Outcome
		//exhaustive:enforce
		switch rr.Outcome {
		case screener.EvalHit:
			evaluable++
			row.HitReasons = rr.Reasons
			row.HitEvidence = rr.Evidences
			if plan.sortExpr != nil {
				if score, ok := plan.sortExpr.EvalValueAtDate(seriesFor(i), evalDate); ok {
					row.SortScore = &score
				}
			}
			matched = append(matched, row)
			hitRows[row.Code] = row
		case screener.EvalMiss:
			evaluable++
		case screener.EvalUnknown:
			unknownCount++
			snapshotIncomplete = snapshotIncomplete || rr.SnapUnknown
		}
	}

	// 目标日盘后包已到齐时：
	// - 不依赖快照字段的策略完全由盘后包定稿，不标 stale；
	// - 依赖快照字段的策略要求快照本身为目标日盘后定稿快照，否则标 stale。
	resultStale := batchStale
	resultQuoteDate := quoteDate
	resultAsOf := u.asOf
	resultProvider := u.provider
	if hasTargetTDX {
		batchAsOf := firstNonEmptyStr(u.asOf, quoteDate)
		snapBatchPostClose := !batchStale && market.SnapshotIsPostClose(batchAsOf)
		if !specNeedsSnapshot {
			resultStale = false
			resultQuoteDate = targetDate
			if !snapBatchPostClose {
				resultAsOf = targetDate
				resultProvider = "通达信盘后包"
			}
		} else if !snapBatchPostClose {
			resultStale = true
		}
	}

	windowTruncated := plan.criteriaMaxBars > 0 && panel != nil && len(panel.Coverage.TargetDates) < plan.criteriaMaxBars
	dataStatus := contract.StatusOK
	switch {
	case len(candidates) == 0 || (errText != "" && len(matched) == 0 && evaluable == 0):
		dataStatus = contract.StatusUnavailable
	case resultStale:
		// 旧归档或未收盘快照可供查询页展示，但状态强制为 stale，供调度识别并保留上次确认成员
		dataStatus = contract.StatusStale
	case scopeCount > 0 && evaluable == 0:
		dataStatus = contract.StatusUnavailable
	case unknownCount > 0 || scopeIncomplete || (plan.maxBars > 0 && (archiveMissing > 0 || calErr != "" || windowTruncated)):
		dataStatus = contract.StatusPartial
	}

	summary := computeScreenerAggregate(matched)

	var groups []ScreenerGroupAggregate
	if spec.GroupBy != "" {
		inputs := make([]screener.GroupRowInput, 0, len(matched))
		for _, row := range matched {
			inputs = append(inputs, screener.GroupRowInput{
				Code: row.Code, Name: row.Name, ChangePct: row.ChangePct, Amount: row.Amount,
				InZT: row.InZT, Industry: row.Industry, Board: row.Board, BoardCount: row.BoardCount,
				BoardType: row.BoardType, Reason: row.Reason,
			})
		}
		groups = screener.AggregateGroups(inputs, spec.GroupBy)
	}

	sortBy := spec.SortBy
	if plan.sortExpr != nil {
		sortBy = "sort_score"
	}
	sortScreenerRows(matched, sortBy, spec.SortDir == "asc")

	truncated := false
	displayRows := matched
	if len(displayRows) > limit {
		displayRows = displayRows[:limit]
		truncated = true
	}

	var histograms []ScreenerHistogram
	if withHistograms {
		histograms = buildScreenerHistograms(scoped)
	}

	fetchedAt := u.fetchedAt
	if fetchedAt == "" {
		if clock.Now != nil {
			loc := clock.Location
			if loc == nil {
				loc = market.TradingLocation
			}
			fetchedAt = clock.Now().In(loc).Format("2006-01-02 15:04:05")
		} else {
			fetchedAt = resolve.OfflineSystemClock().Now().In(market.TradingLocation).Format(time.DateTime)
		}
	}

	res := ScreenerResult{
		Spec:              spec,
		Rows:              displayRows,
		UniverseCount:     len(candidates),
		ScopeCount:        scopeCount,
		EvaluableCount:    evaluable,
		UnknownCount:      unknownCount,
		MatchedCount:      len(matched),
		DataStatus:        dataStatus,
		TargetDate:        targetDate,
		QuoteDate:         resultQuoteDate,
		PendingSettlement: pendingSettlement,
		Truncated:         truncated,
		Summary:           summary,
		Histograms:        histograms,
		RuleFunnel:        funnel,
		UnknownItems:      screener.CollectUnknownItems(prefilterUnknowns, ruleResults),
		Groups:            groups,
		AsOf:              resultAsOf,
		FetchedAt:         fetchedAt,
		Provider:          resultProvider,
		Stale:             resultStale,
		ArchiveDays:       archiveDays,
		ArchiveMissing:    archiveMissing,
		Error:             errText,
	}
	historyIncomplete := plan.criteriaMaxBars > 0 && (archiveMissing > 0 || calErr != "" || windowTruncated)
	minorPerStockPartial := dataStatus == contract.StatusPartial &&
		!resultStale && errText == "" && !historyIncomplete && !snapshotIncomplete && !valuationIncomplete && !scopeIncomplete &&
		scopeCount > 0 && evaluable > 0 && unknownCount > 0 && unknownCount*20 <= scopeCount
	return screenEvaluation{
		result:               res,
		outcomes:             outcomes,
		hitRows:              hitRows,
		candidateRows:        candidateRows,
		hasTargetTDX:         hasTargetTDX,
		historyIncomplete:    historyIncomplete,
		snapshotIncomplete:   snapshotIncomplete,
		valuationIncomplete:  valuationIncomplete,
		minorPerStockPartial: minorPerStockPartial,
	}
}

func screenPrefilters(spec ScreenSpec, candidates []resolvedCandidate, codeAllow map[string]struct{}, scopeIncomplete, hasTargetTDX bool, poolUnavail map[string]bool, withHistograms bool, panel *screener.Panel, evalDate string, clock resolve.Clock, asOf string) ([]screener.EvalOutcome, []RuleFunnelStat, [][]screener.ScreenerUnknownItem) {
	inputs := make([]screener.PrefilterCandidate, len(candidates))
	pool := strings.ToLower(spec.Scope.Value)
	for i, item := range candidates {
		row := &item.row
		input := screener.PrefilterCandidate{
			Code: row.Code, Name: row.Name, Board: row.Board, Present: !item.missing, ListDays: intPtrAsFloat(row.ListDays),
		}
		if input.ListDays == nil && !item.missing && spec.Exclude.ExcludeNewDays > 0 && market.IsIPOWithoutPriceLimit(row.Code, row.Name, evalDate) {
			if strings.HasPrefix(strings.TrimSpace(row.Name), "N") {
				input.ListDays = floatPtrOrNil(0)
			} else if spec.Exclude.ExcludeNewDays > 10 {
				// C 标记只用于大于 10 天门槛的排除证明，不回填真实上市天数。
				input.ListDays = floatPtrOrNil(10)
			}
		}
		if input.ListDays == nil && panel != nil && !item.missing {
			input.ListDays = panel.ByCode[row.Code].ProvenListDays(evalDate, spec.Exclude.ExcludeNewDays)
		}
		if !item.missing {
			input.IsST = &row.IsST
			if row.Suspended || row.Volume != nil || item.snapshotKnown {
				// 优先用行情时点，缺时分才退到注入时钟；旧无时分输入保留兼容。
				var at time.Time
				if clock.Now != nil {
					at = clock.Now().In(market.TradingLocation)
				}
				for _, stamp := range []string{asOf, row.AsOf} {
					if normalized, ok := contract.NormalizeAsOf(stamp, evalDate, ""); ok {
						if parsed, err := time.ParseInLocation(time.DateTime, normalized, market.TradingLocation); err == nil {
							at = parsed
						}
					}
				}
				zeroVolumeKnown := hasTargetTDX || at.IsZero() || at.Hour()*60+at.Minute() >= market.TradingSessionBounds().Open
				suspended := row.Suspended || (zeroVolumeKnown && row.Volume != nil && *row.Volume == 0)
				input.Suspended = &suspended
			}
		}
		if spec.Scope.Kind == "pool" {
			var flag float64
			switch pool {
			case "zt":
				flag = item.isZT
			case "dt":
				flag = item.isDT
			case "zb":
				flag = item.isZB
			case "yzt":
				flag = item.isYZT
			}
			input.Pool = screener.PoolMembership(pool, hasTargetTDX, !poolUnavail[pool] && !math.IsNaN(flag),
				!math.IsNaN(flag) && flag != 0, floatPtrOrNil(flag))
		}
		inputs[i] = input
	}
	initial, funnel, unknowns := screener.EvalPrefilters(spec, inputs, codeAllow, scopeIncomplete, "", withHistograms)
	// The desktop receipt has stable IDs used by the workbench and scheduler history.
	for i := range funnel {
		step := &funnel[i]
		if step.Kind == "scope" {
			step.ID = "scope"
		} else {
			switch step.Field {
			case "is_st":
				step.ID = "exclude_st"
			case "list_days":
				step.ID = "exclude_new_days"
			case "board":
				step.ID = "exclude_boards"
				step.Label = "排除板块：" + strings.Join(spec.Exclude.ExcludeBoards, "、")
			}
		}
		step.Field = step.ID
	}
	return initial, funnel, unknowns
}

// evalScalarRule keeps missing source fields distinct from known values that miss the rule.
func evalScalarRule(item *resolvedCandidate, rule ScreenRule, poolUnavail map[string]bool, auxStatus auxDatasetStatus) (screener.EvalOutcome, string, bool) {
	poolDep := scalarFieldPoolDep(rule.Field)
	needsSnap := scalarFieldNeedsSnapshot(rule.Field)
	def := screenerFieldByID(rule.Field)
	switch {
	case def != nil && def.Status == screener.FieldStatusPlanned:
		return screener.EvalUnknown, "", false
	case def != nil && def.Dataset == screener.DatasetLHB && !auxStatus.lhbCovers(item.row.Code):
		return screener.EvalUnknown, "", true
	case def != nil && def.Dataset == screener.DatasetFinancials && !auxStatus.financialsLoaded:
		return screener.EvalUnknown, "", true
	case def != nil && def.Dataset == screener.DatasetMoneyFlowSina && !auxStatus.moneyflowLoaded:
		return screener.EvalUnknown, "", true
	case def != nil && def.Dataset == screener.DatasetConcepts && !auxStatus.conceptsLoaded:
		return screener.EvalUnknown, "", true
	case def != nil && def.Dataset == screener.DatasetConstituents && !auxStatus.constituentsLoaded:
		return screener.EvalUnknown, "", true
	case def != nil && def.Dataset == screener.DatasetMargin && !auxStatus.marginLoaded:
		return screener.EvalUnknown, "", true
	case def != nil && def.Dataset == screener.DatasetNorthbound && !auxStatus.northboundCovers(item.row.Code):
		return screener.EvalUnknown, "", true
	case def != nil && def.Dataset == screener.DatasetEventsForecast && !auxStatus.forecastLoaded:
		return screener.EvalUnknown, "", true
	case def != nil && def.Dataset == screener.DatasetEventsUnlock && !auxStatus.unlockLoaded:
		return screener.EvalUnknown, "", true
	case def != nil && def.Dataset == screener.DatasetEventsReduce && !auxStatus.reduceLoaded:
		return screener.EvalUnknown, "", true
	case def != nil && def.Dataset == screener.DatasetEventsBuyback && !auxStatus.buybackLoaded:
		return screener.EvalUnknown, "", true
	case def != nil && def.Dataset == screener.DatasetEventsPledge && !auxStatus.pledgeCovers(item.row.Code):
		return screener.EvalUnknown, "", true
	case def != nil && def.Dataset == screener.DatasetEventsSurvey && !auxStatus.surveyLoaded:
		return screener.EvalUnknown, "", true
	case def != nil && def.Dataset == screener.DatasetHotRank && !auxStatus.hotrankLoaded:
		return screener.EvalUnknown, "", true
	case def != nil && def.Dataset == screener.DatasetValuation && !auxStatus.valuationLoaded:
		return screener.EvalUnknown, "", true
	case rule.Field == "in_zt" && math.IsNaN(item.isZT), rule.Field == "in_dt" && math.IsNaN(item.isDT):
		return screener.EvalUnknown, "", false
	case rule.Field == "in_zb" && math.IsNaN(item.isZB), rule.Field == "in_yzt" && math.IsNaN(item.isYZT):
		return screener.EvalUnknown, "", true
	case poolDep != "" && poolUnavail[poolDep]:
		return screener.EvalUnknown, "", true
	case !item.dailyKnown && scalarFieldNeedsDailyBar(rule.Field):
		return screener.EvalUnknown, "", false
	case rule.Field == "suspended" && !item.dailyKnown && !item.snapshotKnown:
		return screener.EvalUnknown, "", true
	case !item.snapshotKnown && needsSnap:
		return screener.EvalUnknown, "", true
	}
	facts := screener.ScalarFacts{
		Text: stringFieldVal(&item.row, rule.Field), Number: numericFieldVal(&item.row, rule.Field),
		ConceptsLoaded: auxStatus.conceptsLoaded, ConceptsComplete: auxStatus.conceptsComplete,
		CoveredIndexes: auxStatus.constituentsCovered,
	}
	if def != nil && def.Kind == "bool" {
		switch rule.Field {
		case "promoted", "again", "reduce_plan", "buyback_active":
			facts.Bool = optBoolFieldVal(&item.row, rule.Field)
		default:
			value := boolFieldVal(&item.row, rule.Field)
			facts.Bool = &value
		}
	}
	if rule.Field == "unlock_days" && auxStatus.unlockComplete {
		facts.AbsentBound = auxStatus.unlockWindowDays
	}
	if rule.Field == "hot_rank" {
		facts.AbsentBound = auxStatus.hotrankMaxRank
	}
	out, reason := screener.EvalScalarRule(rule, facts)
	return out, reason, out == screener.EvalUnknown &&
		!(item.row.Suspended && item.snapshotKnown && !poolUnavail[poolDep]) &&
		(needsSnap || poolDep != "" || rule.Field == "list_days" ||
			rule.Field == "concept_tags" || rule.Field == "index_tags" || rule.Field == "unlock_days" || rule.Field == "hot_rank")
}

func screenerFieldByID(id string) *ScreenFieldDef {
	def, ok := screener.FieldByID(id)
	if !ok {
		return nil
	}
	return &def
}

func intPtrAsFloat(p *int) *float64 {
	if p == nil {
		return nil
	}
	v := float64(*p)
	return &v
}

func numericFieldVal(r *ScreenerRow, field string) *float64 {
	switch field {
	case "sort_score":
		return r.SortScore
	case "change_pct":
		return r.ChangePct
	case "price":
		return r.Price
	case "open":
		return r.Open
	case "pre_close":
		return r.PreClose
	case "high":
		return r.High
	case "low":
		return r.Low
	case "limit_up":
		return r.LimitUp
	case "limit_down":
		return r.LimitDown
	case "amplitude":
		return r.Amplitude
	case "turnover":
		return r.Turnover
	case "volume_ratio":
		return r.VolumeRatio
	case "speed":
		return r.Speed
	case "volume":
		return r.Volume
	case "amount":
		return r.Amount
	case "float_mv":
		return r.FloatMV
	case "total_mv":
		return r.TotalMV
	case "pe_ttm":
		return r.PE
	case "pe_static":
		return r.PEStatic
	case "pb":
		return r.PB
	case "dividend_yield":
		return r.DividendYield
	case "pe_percentile_3y":
		return r.PEPercentile3Y
	case "pb_percentile_3y":
		return r.PBPercentile3Y
	case "limit_up_dist_pct":
		return r.LimitUpDistPct
	case "main_net":
		return r.MainNet
	case "main_net_pct":
		return r.MainNetPct
	case "sina_net_amount":
		return r.SinaNetAmount
	case "sina_net_pct":
		return r.SinaNetPct
	case "margin_balance":
		return r.MarginBalance
	case "margin_net_buy":
		return r.MarginNetBuy
	case "northbound_ratio":
		return r.NorthboundRatio
	case "forecast_profit_yoy":
		return r.ForecastProfitYoY
	case "pledge_ratio":
		return r.PledgeRatio
	case "lhb_net_buy":
		return r.LhbNetBuy
	case "lhb_deal_ratio":
		return r.LhbDealRatio
	case "chip_profit_ratio":
		return r.ChipProfitRatio
	case "roe":
		return r.ROE
	case "revenue":
		return r.Revenue
	case "revenue_yoy":
		return r.RevenueYoY
	case "revenue_qoq":
		return r.RevenueQoQ
	case "net_profit":
		return r.NetProfit
	case "profit_yoy":
		return r.ProfitYoY
	case "profit_qoq":
		return r.ProfitQoQ
	case "gross_margin":
		return r.GrossMargin
	case "eps":
		return r.EPS
	case "bps":
		return r.BPS
	case "op_cash_per_share":
		return r.OpCashPerShare
	case "pct_5d":
		return r.Pct5D
	case "pct_10d":
		return r.Pct10D
	case "pct_20d":
		return r.Pct20D
	case "pct_60d":
		return r.Pct60D
	case "pct_120d":
		return r.Pct120D
	case "pct_250d":
		return r.Pct250D
	case "pos_60d":
		return r.Pos60D
	case "drawdown_20d":
		return r.Drawdown20D
	case "drawdown_60d":
		return r.Drawdown60D
	case "vol_ratio_5d":
		return r.VolRatio5D
	case "vol_ratio_20d":
		return r.VolRatio20D
	case "bias_20":
		return r.Bias20
	case "atr14_pct":
		return r.ATR14Pct
	case "seal_fund":
		return r.SealFund
	case "seal_amount_ratio":
		return r.SealAmountRatio
	case "seal_mv_ratio":
		return r.SealMVRatio
	case "suc_rate":
		return r.SucRate
	case "board_count":
		return intPtrAsFloat(r.BoardCount)
	case "prev_board":
		return intPtrAsFloat(r.PrevBoard)
	case "days":
		return intPtrAsFloat(r.Days)
	case "boards":
		return intPtrAsFloat(r.Boards)
	case "seal_breaks":
		return intPtrAsFloat(r.SealBreaks)
	case "consec_up":
		return intPtrAsFloat(r.ConsecUp)
	case "zt_count_10d":
		return intPtrAsFloat(r.ZTCount10D)
	case "zt_count_20d":
		return intPtrAsFloat(r.ZTCount20D)
	case "list_days":
		return intPtrAsFloat(r.ListDays)
	case "unlock_days":
		return intPtrAsFloat(r.UnlockDays)
	case "inst_survey_30d":
		return intPtrAsFloat(r.InstSurvey30D)
	case "hot_rank":
		return intPtrAsFloat(r.HotRank)
	default:
		return nil
	}
}

func boolFieldVal(r *ScreenerRow, field string) bool {
	switch field {
	case "is_st":
		return r.IsST
	case "suspended":
		return r.Suspended
	case "in_zt":
		return r.InZT
	case "in_zb":
		return r.InZB
	case "in_yzt":
		return r.InYZT
	case "in_dt":
		return r.InDT
	case "in_lhb":
		return r.InLHB
	default:
		return false
	}
}

func optBoolFieldVal(r *ScreenerRow, field string) *bool {
	switch field {
	case "promoted":
		return r.Promoted
	case "again":
		return r.Again
	case "reduce_plan":
		return r.ReducePlan
	case "buyback_active":
		return r.BuybackActive
	default:
		return nil
	}
}

func stringFieldVal(r *ScreenerRow, field string) string {
	switch field {
	case "code":
		return r.Code
	case "name":
		return r.Name
	case "board":
		return r.Board
	case "industry":
		return r.Industry
	case "concept_tags":
		return r.ConceptTags
	case "index_tags":
		return r.IndexTags
	case "earnings_forecast_type":
		return r.EarningsForecastType
	case "reason":
		return r.Reason
	case "board_type":
		return r.BoardType
	case "first_seal":
		return r.FirstSeal
	case "last_seal":
		return r.LastSeal
	case "list_date":
		return r.ListDate
	case "lhb_reason":
		return r.LhbReason
	case "report_date":
		return r.ReportDate
	case "notice_date":
		return r.NoticeDate
	case "quarter":
		return r.Quarter
	case "as_of":
		return r.AsOf
	default:
		return ""
	}
}

func computeScreenerAggregate(rows []ScreenerRow) ScreenerAggregate {
	agg := ScreenerAggregate{}
	pcts := make([]float64, 0, len(rows))
	sumPct := 0.0
	var leader *ScreenerRow
	for i := range rows {
		r := &rows[i]
		if r.InZT {
			agg.LimitUpCount++
		}
		if r.Amount != nil && *r.Amount > 0 {
			agg.TotalAmount += *r.Amount
		}
		if r.ChangePct != nil {
			p := *r.ChangePct
			pcts = append(pcts, p)
			sumPct += p
			switch {
			case p > 0:
				agg.UpCount++
			case p < 0:
				agg.DownCount++
			default:
				agg.FlatCount++
			}
			if leader == nil || *leader.ChangePct < p {
				leader = r
			}
		}
	}
	if len(pcts) > 0 {
		avg := math.Round((sumPct/float64(len(pcts)))*100) / 100
		agg.AvgChangePct = &avg
		sort.Float64s(pcts)
		mid := len(pcts) / 2
		var med float64
		if len(pcts)%2 == 1 {
			med = pcts[mid]
		} else {
			med = (pcts[mid-1] + pcts[mid]) / 2
		}
		med = math.Round(med*100) / 100
		agg.MedianChangePct = &med
	}
	if leader != nil {
		agg.LeaderCode = leader.Code
		agg.LeaderName = leader.Name
		agg.LeaderChangePct = leader.ChangePct
	}
	return agg
}

func sortScreenerRows(rows []ScreenerRow, sortBy string, asc bool) {
	kind := "number"
	if def, ok := screener.FieldByID(sortBy); ok {
		kind = def.Kind
	}
	switch sortBy {
	case "code", "name", "list_date", "lhb_reason", "report_date", "notice_date", "quarter", "as_of":
		kind = "text"
	}
	sortNumber := func(r *ScreenerRow) *float64 {
		if kind != "bool" {
			return numericFieldVal(r, sortBy)
		}
		if sortBy == "promoted" || sortBy == "again" || sortBy == "reduce_plan" || sortBy == "buyback_active" {
			v := optBoolFieldVal(r, sortBy)
			if v == nil {
				return nil
			}
			n := boolToFloat(*v)
			return &n
		}
		n := boolToFloat(boolFieldVal(r, sortBy))
		return &n
	}
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := &rows[i], &rows[j]
		var order int
		var missingA, missingB bool
		switch kind {
		case "time", "text", "enum":
			va, vb := strings.TrimSpace(stringFieldVal(a, sortBy)), strings.TrimSpace(stringFieldVal(b, sortBy))
			missingA, missingB = va == "", vb == ""
			order = cmp.Compare(va, vb)
		default:
			va, vb := sortNumber(a), sortNumber(b)
			missingA = va == nil || math.IsNaN(*va)
			missingB = vb == nil || math.IsNaN(*vb)
			if !missingA && !missingB {
				order = cmp.Compare(*va, *vb)
			}
		}
		if missingA != missingB {
			return missingB
		}
		if order == 0 {
			return a.Code < b.Code
		}
		if asc {
			return order < 0
		}
		return order > 0
	})
}

func buildScreenerHistograms(rows []ScreenerRow) []ScreenerHistogram {
	type histSpec struct {
		field string
		label string
		unit  string
		min   float64
		max   float64
		bins  int
	}
	specs := []histSpec{
		{field: "change_pct", label: "涨跌幅", unit: "%", min: -10, max: 10, bins: 20},
		{field: "turnover", label: "换手率", unit: "%", min: 0, max: 20, bins: 20},
		{field: "amount", label: "成交额", unit: "亿", min: 0, max: 20e8, bins: 20},
		{field: "float_mv", label: "流通市值", unit: "亿", min: 0, max: 500e8, bins: 20},
		{field: "volume_ratio", label: "量比", unit: "倍", min: 0, max: 5, bins: 20},
	}

	out := make([]ScreenerHistogram, 0, len(specs))
	for _, s := range specs {
		step := (s.max - s.min) / float64(s.bins)
		bins := make([]ScreenerHistogramBin, s.bins)
		for i := 0; i < s.bins; i++ {
			bins[i] = ScreenerHistogramBin{
				Min: s.min + float64(i)*step,
				Max: s.min + float64(i+1)*step,
			}
		}
		valid := 0
		for i := range rows {
			vp := numericFieldVal(&rows[i], s.field)
			if vp == nil {
				continue
			}
			valid++
			v := *vp
			idx := int(math.Floor((v - s.min) / step))
			if idx < 0 {
				idx = 0
			}
			if idx >= s.bins {
				idx = s.bins - 1
			}
			bins[idx].Count++
		}
		if valid > 0 {
			out = append(out, ScreenerHistogram{
				Field: s.field,
				Label: s.label,
				Unit:  s.unit,
				Min:   s.min,
				Max:   s.max,
				Bins:  bins,
			})
		}
	}
	return out
}

// screenerBoardMembers 板块范围取东财成分（测试替换它，不联网）。
var screenerBoardMembers = func(code string) BKConstituentsFetch { return board.Constituents(context.Background(), code) }

// Package events provides six independent, lazily-loaded resolve-native event datasets
// (earnings forecast, lockup expiry, holder reduction, share buyback, equity pledge, institution survey).
package events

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
	DatasetForecast = "events.forecast"
	DatasetUnlock   = "events.unlock"
	DatasetReduce   = "events.reduce"
	DatasetBuyback  = "events.buyback"
	DatasetPledge   = "events.pledge"
	DatasetSurvey   = "events.survey"

	UnlockWindowDays = 180
	ReduceWindowDays = 30
	SurveyWindowDays = 30

	SourceEastmoneyForecast = "eastmoney-forecast"
	SourceEastmoneyUnlock   = "eastmoney-unlock"
	SourceEastmoneyReduce   = "eastmoney-reduce"
	SourceEastmoneyBuyback  = "eastmoney-buyback"
	SourceEastmoneyPledge   = "eastmoney-pledge"
	SourceEastmoneySurvey   = "eastmoney-survey"
)

// ForecastRow represents a company's latest net-profit earnings forecast on or before AsOf.
type ForecastRow struct {
	Code         string   `json:"code"`
	Name         string   `json:"name"`
	NoticeDate   string   `json:"notice_date"`
	ReportDate   string   `json:"report_date"`
	ForecastType string   `json:"forecast_type"`        // 预增/略增/扭亏/续盈/预减/首亏/续亏/减亏/增亏/略减
	ProfitYoY    *float64 `json:"profit_yoy,omitempty"` // 预告归母净利增幅中值(%)
}

type ForecastSnapshot struct {
	AsOf     string        `json:"as_of"`
	Complete bool          `json:"complete,omitempty"`
	Rows     []ForecastRow `json:"rows"`
	Provider string        `json:"provider,omitempty"`
}

// UnlockRow represents a stock's nearest upcoming lockup expiry within UnlockWindowDays.
type UnlockRow struct {
	Code       string `json:"code"`
	Name       string `json:"name"`
	UnlockDate string `json:"unlock_date"` // YYYY-MM-DD
	UnlockDays int    `json:"unlock_days"` // >= 0
}

type UnlockSnapshot struct {
	AsOf       string      `json:"as_of"`
	WindowDays int         `json:"window_days"`
	Complete   bool        `json:"complete,omitempty"`
	Rows       []UnlockRow `json:"rows"`
	Provider   string      `json:"provider,omitempty"`
}

// ReduceRow marks a stock with at least one important-holder reduction notice within ReduceWindowDays.
type ReduceRow struct {
	Code             string `json:"code"`
	Name             string `json:"name"`
	LatestNoticeDate string `json:"latest_notice_date"`
	Count            int    `json:"count"`
}

type ReduceSnapshot struct {
	AsOf       string      `json:"as_of"`
	WindowDays int         `json:"window_days"`
	Complete   bool        `json:"complete,omitempty"`
	Rows       []ReduceRow `json:"rows"`
	Provider   string      `json:"provider,omitempty"`
}

// BuybackRow marks a stock with an active share buyback plan (董事会预案/股东大会通过/实施中).
type BuybackRow struct {
	Code         string `json:"code"`
	Name         string `json:"name"`
	Progress     string `json:"progress"`
	ProgressCode string `json:"progress_code"`
	LatestNotice string `json:"latest_notice"`
	PlanStart    string `json:"plan_start,omitempty"`
	PlanEnd      string `json:"plan_end,omitempty"`
}

type BuybackSnapshot struct {
	AsOf     string       `json:"as_of"`
	Complete bool         `json:"complete,omitempty"`
	Rows     []BuybackRow `json:"rows"`
	Provider string       `json:"provider,omitempty"`
}

// PledgeRow represents weekly CSDC equity pledge ratio (%). Covers SH & SZ only (no BJ).
type PledgeRow struct {
	Code        string   `json:"code"`
	Name        string   `json:"name"`
	StatDate    string   `json:"stat_date"`
	PledgeRatio *float64 `json:"pledge_ratio,omitempty"` // 质押股数占总股本 %
}

type PledgeSnapshot struct {
	AsOf           string      `json:"as_of"`
	StatDate       string      `json:"stat_date"`
	AvailableDate  string      `json:"available_date,omitempty"` // 中国结算周频统计公开可用交易日（统计日后下一交易日）
	Complete       bool        `json:"complete,omitempty"`
	Rows           []PledgeRow `json:"rows"`
	Provider       string      `json:"provider,omitempty"`
	CoveredMarkets []string    `json:"covered_markets,omitempty"` // sh / sz
}

// PledgeAvailableDateFor returns the first trading day on which CSDC weekly pledge statistics
// for statDate (typically Friday) are publicly available (published over the weekend / before next session).
// Uses the authoritative trading calendar (Fuyao -> SZSE -> holiday-cn) exclusively; returns "" when unavailable.
func PledgeAvailableDateFor(statDate string, clk resolve.Clock) string {
	if statDate == "" {
		return ""
	}
	if next, err := clk.AddTradingDays(statDate, 1); err == nil && next > statDate {
		return next
	}
	return ""
}

func (s PledgeSnapshot) CoversMarket(code string) bool {
	code = strings.ToLower(strings.TrimSpace(code))
	if len(code) < 2 {
		return false
	}
	mkt := code[:2]
	if len(s.CoveredMarkets) == 0 {
		return mkt == "sh" || mkt == "sz"
	}
	return slices.Contains(s.CoveredMarkets, mkt)
}

// SurveyRow aggregates institution survey events for one stock within SurveyWindowDays.
type SurveyRow struct {
	Code             string `json:"code"`
	Name             string `json:"name"`
	SurveyCount30D   int    `json:"survey_count_30d"`
	LatestNoticeDate string `json:"latest_notice_date"`
}

type SurveySnapshot struct {
	AsOf       string      `json:"as_of"`
	WindowDays int         `json:"window_days"`
	Complete   bool        `json:"complete,omitempty"`
	Rows       []SurveyRow `json:"rows"`
	Provider   string      `json:"provider,omitempty"`
}

// --- Specs ---

func ForecastSpec() resolve.DatasetSpec[ForecastSnapshot] {
	return resolve.DatasetSpec[ForecastSnapshot]{
		ID:            DatasetForecast,
		Basis:         "全市场近180日归母净利润业绩预告：东财 RPT_PUBLIC_OP_NEWPREDICT（PREDICT_FINANCE_CODE=004，按公告日<=求值日防穿越，整轮校验通过后定稿缓存）+code-v2",
		FinalizeAfter: 30 * time.Minute,
		LiveTTL:       func(resolve.Phase) time.Duration { return 6 * time.Hour },
		Budget:        35 * time.Second,
		Validate: func(req resolve.Request, v ForecastSnapshot) resolve.Verdict {
			same := v.AsOf == req.Key.Date && v.Provider != ""
			return resolve.Verdict{Usable: same, Complete: same && v.Complete}
		},
		Empty: func(req resolve.Request) ForecastSnapshot {
			return ForecastSnapshot{AsOf: req.Key.Date, Rows: []ForecastRow{}}
		},
	}
}

func UnlockSpec() resolve.DatasetSpec[UnlockSnapshot] {
	return resolve.DatasetSpec[UnlockSnapshot]{
		ID:              DatasetUnlock,
		SessionSnapshot: true,
		Basis:           "全市场未来180日限售解禁排期：东财 RPT_LIFT_STAGE（仅当日实采并定稿，历史回查仅读当日留档快照以防公告穿越）+code-v2",
		FinalizeAfter:   30 * time.Minute,
		LiveTTL:         func(resolve.Phase) time.Duration { return 6 * time.Hour },
		Budget:          45 * time.Second,
		Validate: func(req resolve.Request, v UnlockSnapshot) resolve.Verdict {
			same := v.AsOf == req.Key.Date && v.Provider != ""
			return resolve.Verdict{Usable: same, Complete: same && v.Complete}
		},
		Empty: func(req resolve.Request) UnlockSnapshot {
			return UnlockSnapshot{AsOf: req.Key.Date, WindowDays: UnlockWindowDays, Rows: []UnlockRow{}}
		},
	}
}

func ReduceSpec() resolve.DatasetSpec[ReduceSnapshot] {
	return resolve.DatasetSpec[ReduceSnapshot]{
		ID:            DatasetReduce,
		Basis:         "全市场近30日重要股东减持公告：东财 RPT_SHARE_HOLDER_INCREASE（DIRECTION=减持，按公告日<=求值日防穿越，整轮校验通过后定稿缓存）+code-v2",
		FinalizeAfter: 30 * time.Minute,
		LiveTTL:       func(resolve.Phase) time.Duration { return 6 * time.Hour },
		Budget:        25 * time.Second,
		Validate: func(req resolve.Request, v ReduceSnapshot) resolve.Verdict {
			same := v.AsOf == req.Key.Date && v.Provider != ""
			return resolve.Verdict{Usable: same, Complete: same && v.Complete}
		},
		Empty: func(req resolve.Request) ReduceSnapshot {
			return ReduceSnapshot{AsOf: req.Key.Date, WindowDays: ReduceWindowDays, Rows: []ReduceRow{}}
		},
	}
}

func BuybackSpec() resolve.DatasetSpec[BuybackSnapshot] {
	return resolve.DatasetSpec[BuybackSnapshot]{
		ID:              DatasetBuyback,
		SessionSnapshot: true,
		Basis:           "全市场活跃股票回购方案：东财 RPTA_WEB_GETHGLIST_NEW（仅当日实采并定稿，历史回查仅读当日留档快照以防进度穿越）+code-v2",
		FinalizeAfter:   30 * time.Minute,
		LiveTTL:         func(resolve.Phase) time.Duration { return 6 * time.Hour },
		Budget:          65 * time.Second,
		Validate: func(req resolve.Request, v BuybackSnapshot) resolve.Verdict {
			same := v.AsOf == req.Key.Date && v.Provider != ""
			return resolve.Verdict{Usable: same, Complete: same && v.Complete}
		},
		Empty: func(req resolve.Request) BuybackSnapshot {
			return BuybackSnapshot{AsOf: req.Key.Date, Rows: []BuybackRow{}}
		},
	}
}

const minPledgeCompleteRows = 1000

func PledgeSpec() resolve.DatasetSpec[PledgeSnapshot] {
	return resolve.DatasetSpec[PledgeSnapshot]{
		ID:            DatasetPledge,
		Basis:         "沪深全市场股权质押比例：中国结算周频统计经东财 RPT_CSDC_LIST（按可用日 available_date<=求值日防穿越，仅覆盖沪深，北交所未知）",
		FinalizeAfter: 30 * time.Minute,
		LiveTTL:       func(resolve.Phase) time.Duration { return 12 * time.Hour },
		Budget:        35 * time.Second,
		Validate: func(req resolve.Request, v PledgeSnapshot) resolve.Verdict {
			usable := v.AsOf == req.Key.Date &&
				v.StatDate != "" &&
				v.AvailableDate != "" &&
				v.StatDate < v.AvailableDate &&
				v.AvailableDate <= req.Key.Date &&
				len(v.Rows) > 0
			return resolve.Verdict{Usable: usable, Complete: usable && v.Complete && len(v.Rows) >= minPledgeCompleteRows}
		},
		Empty: func(req resolve.Request) PledgeSnapshot {
			return PledgeSnapshot{AsOf: req.Key.Date, Rows: []PledgeRow{}, CoveredMarkets: []string{"sh", "sz"}}
		},
	}
}

func SurveySpec() resolve.DatasetSpec[SurveySnapshot] {
	return resolve.DatasetSpec[SurveySnapshot]{
		ID:            DatasetSurvey,
		Basis:         "全市场近30日机构调研次数：东财 RPT_ORG_SURVEYNEW（IS_SOURCE=1, NUMBERNEW=1，按公告日<=求值日聚合，整轮校验去重通过后定稿缓存）+code-v2",
		FinalizeAfter: 30 * time.Minute,
		LiveTTL:       func(resolve.Phase) time.Duration { return 6 * time.Hour },
		Budget:        35 * time.Second,
		Validate: func(req resolve.Request, v SurveySnapshot) resolve.Verdict {
			same := v.AsOf == req.Key.Date && v.Provider != ""
			return resolve.Verdict{Usable: same, Complete: same && v.Complete}
		},
		Empty: func(req resolve.Request) SurveySnapshot {
			return SurveySnapshot{AsOf: req.Key.Date, WindowDays: SurveyWindowDays, Rows: []SurveyRow{}}
		},
	}
}

// --- Resolvers & Accessors ---

var (
	mu               sync.Mutex
	forecastResolver *resolve.Resolver[ForecastSnapshot]
	unlockResolver   *resolve.Resolver[UnlockSnapshot]
	reduceResolver   *resolve.Resolver[ReduceSnapshot]
	buybackResolver  *resolve.Resolver[BuybackSnapshot]
	pledgeResolver   *resolve.Resolver[PledgeSnapshot]
	surveyResolver   *resolve.Resolver[SurveySnapshot]
)

func NewForecastResolver(clock resolve.Clock, get Getter, pace time.Duration) *resolve.Resolver[ForecastSnapshot] {
	if get == nil {
		get = market.SourceJSONGet
	}
	return resolve.New(ForecastSpec(), clock, sources.Cache().Store, pace, forecastProvider{get: get, clock: clock})
}

func NewUnlockResolver(clock resolve.Clock, get Getter, pace time.Duration) *resolve.Resolver[UnlockSnapshot] {
	if get == nil {
		get = market.SourceJSONGet
	}
	return resolve.New(UnlockSpec(), clock, sources.Cache().Store, pace, unlockProvider{get: get, clock: clock})
}

func NewReduceResolver(clock resolve.Clock, get Getter, pace time.Duration) *resolve.Resolver[ReduceSnapshot] {
	if get == nil {
		get = market.SourceJSONGet
	}
	return resolve.New(ReduceSpec(), clock, sources.Cache().Store, pace, reduceProvider{get: get, clock: clock})
}

func NewBuybackResolver(clock resolve.Clock, get Getter, pace time.Duration) *resolve.Resolver[BuybackSnapshot] {
	if get == nil {
		get = market.SourceJSONGet
	}
	return resolve.New(BuybackSpec(), clock, sources.Cache().Store, pace, buybackProvider{get: get, clock: clock})
}

func NewPledgeResolver(clock resolve.Clock, get Getter, pace time.Duration) *resolve.Resolver[PledgeSnapshot] {
	if get == nil {
		get = market.SourceJSONGet
	}
	return resolve.New(PledgeSpec(), clock, sources.Cache().Store, pace, pledgeProvider{get: get, clock: clock})
}

func NewSurveyResolver(clock resolve.Clock, get Getter, pace time.Duration) *resolve.Resolver[SurveySnapshot] {
	if get == nil {
		get = market.SourceJSONGet
	}
	return resolve.New(SurveySpec(), clock, sources.Cache().Store, pace, surveyProvider{get: get, clock: clock})
}

func getForecastResolver() *resolve.Resolver[ForecastSnapshot] {
	mu.Lock()
	defer mu.Unlock()
	if forecastResolver == nil {
		forecastResolver = NewForecastResolver(resolve.SystemClock(), nil, 0)
	}
	return forecastResolver
}

func getUnlockResolver() *resolve.Resolver[UnlockSnapshot] {
	mu.Lock()
	defer mu.Unlock()
	if unlockResolver == nil {
		unlockResolver = NewUnlockResolver(resolve.SystemClock(), nil, 0)
	}
	return unlockResolver
}

func getReduceResolver() *resolve.Resolver[ReduceSnapshot] {
	mu.Lock()
	defer mu.Unlock()
	if reduceResolver == nil {
		reduceResolver = NewReduceResolver(resolve.SystemClock(), nil, 0)
	}
	return reduceResolver
}

func getBuybackResolver() *resolve.Resolver[BuybackSnapshot] {
	mu.Lock()
	defer mu.Unlock()
	if buybackResolver == nil {
		buybackResolver = NewBuybackResolver(resolve.SystemClock(), nil, 0)
	}
	return buybackResolver
}

func getPledgeResolver() *resolve.Resolver[PledgeSnapshot] {
	mu.Lock()
	defer mu.Unlock()
	if pledgeResolver == nil {
		pledgeResolver = NewPledgeResolver(resolve.SystemClock(), nil, 0)
	}
	return pledgeResolver
}

func getSurveyResolver() *resolve.Resolver[SurveySnapshot] {
	mu.Lock()
	defer mu.Unlock()
	if surveyResolver == nil {
		surveyResolver = NewSurveyResolver(resolve.SystemClock(), nil, 0)
	}
	return surveyResolver
}

// UseResolvers replaces any non-nil resolvers for tests and returns a restore function.
func UseResolvers(
	f *resolve.Resolver[ForecastSnapshot],
	u *resolve.Resolver[UnlockSnapshot],
	r *resolve.Resolver[ReduceSnapshot],
	b *resolve.Resolver[BuybackSnapshot],
	p *resolve.Resolver[PledgeSnapshot],
	s *resolve.Resolver[SurveySnapshot],
) func() {
	mu.Lock()
	oldF, oldU, oldR, oldB, oldP, oldS := forecastResolver, unlockResolver, reduceResolver, buybackResolver, pledgeResolver, surveyResolver
	if f != nil {
		forecastResolver = f
	}
	if u != nil {
		unlockResolver = u
	}
	if r != nil {
		reduceResolver = r
	}
	if b != nil {
		buybackResolver = b
	}
	if p != nil {
		pledgeResolver = p
	}
	if s != nil {
		surveyResolver = s
	}
	mu.Unlock()
	return func() {
		mu.Lock()
		forecastResolver, unlockResolver, reduceResolver, buybackResolver, pledgeResolver, surveyResolver = oldF, oldU, oldR, oldB, oldP, oldS
		mu.Unlock()
	}
}

func usableEnvStatus(status string) bool {
	return status == contract.StatusOK || status == contract.StatusPartial || status == contract.StatusEmpty
}

func ForecastAsOf(ctx context.Context, date string) (ForecastSnapshot, bool) {
	return resolveSnapshot(ctx, getForecastResolver(), date, func(v ForecastSnapshot) bool { return v.Provider != "" })
}

func UnlockAsOf(ctx context.Context, date string) (UnlockSnapshot, bool) {
	return resolveSnapshot(ctx, getUnlockResolver(), date, func(v UnlockSnapshot) bool { return v.Provider != "" })
}

func ReduceAsOf(ctx context.Context, date string) (ReduceSnapshot, bool) {
	return resolveSnapshot(ctx, getReduceResolver(), date, func(v ReduceSnapshot) bool { return v.Provider != "" })
}

func BuybackAsOf(ctx context.Context, date string) (BuybackSnapshot, bool) {
	return resolveSnapshot(ctx, getBuybackResolver(), date, func(v BuybackSnapshot) bool { return v.Provider != "" })
}

func PledgeAsOf(ctx context.Context, date string) (PledgeSnapshot, bool) {
	snap, ok := resolveSnapshot(ctx, getPledgeResolver(), date, func(v PledgeSnapshot) bool {
		return v.StatDate != "" && v.AvailableDate != "" && v.AvailableDate <= date && len(v.Rows) > 0
	})
	if ok {
		snap.Complete = snap.Complete && len(snap.Rows) >= minPledgeCompleteRows
	}
	return snap, ok
}

func SurveyAsOf(ctx context.Context, date string) (SurveySnapshot, bool) {
	return resolveSnapshot(ctx, getSurveyResolver(), date, func(v SurveySnapshot) bool { return v.Provider != "" })
}

func resolveSnapshot[T any](ctx context.Context, r *resolve.Resolver[T], date string, valid func(T) bool) (T, bool) {
	if resolve.Offline(ctx) {
		env, ok := r.Cached(ctx, resolve.Key{Date: date})
		if ok && usableEnvStatus(env.Status) && valid(env.Value) {
			return env.Value, true
		}
		var zero T
		return zero, false
	}
	env := r.Resolve(ctx, resolve.Key{Date: date})
	if usableEnvStatus(env.Status) && valid(env.Value) {
		return env.Value, true
	}
	cached, ok := r.Cached(resolve.WithOffline(ctx), resolve.Key{Date: date})
	if ok && usableEnvStatus(cached.Status) && valid(cached.Value) {
		return cached.Value, true
	}
	var zero T
	return zero, false
}

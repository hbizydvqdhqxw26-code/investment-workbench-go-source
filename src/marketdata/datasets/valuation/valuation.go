// Package valuation provides resolve-native daily A-share valuation (PE_TTM / PB_MRQ)
// snapshots and 3-year historical rank computation reusing market.PositionOf.
package valuation

import (
	"context"
	"encoding/json"
	"math"
	"sync"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

const (
	DatasetID       = "valuation.daily"
	Basis           = "全市场每日估值明细（PE_TTM/PE_LAR/PB_MRQ）：东财 RPT_VALUEANALYSIS_DET（严格按单交易日对齐定稿，3年分位基于36个月度末真实交易日截面复算，复用 market.PositionOf 中位秩）+code-v3"
	SourceEastmoney = "eastmoney-valuation"

	HistoryMonths    = 36
	minCompleteRows  = 3500
	calendarBackfill = "monthly-calendar"
)

type Row struct {
	Code     string   `json:"code"`
	Name     string   `json:"name,omitempty"`
	Date     string   `json:"date"`
	PETTM    *float64 `json:"pe_ttm,omitempty"`
	PB       *float64 `json:"pb,omitempty"`
	PEStatic *float64 `json:"pe_static,omitempty"`
}

type DailySnapshot struct {
	Date     string `json:"date"`
	Rows     []Row  `json:"rows"`
	Provider string `json:"provider,omitempty"`
}

// StockHistory holds positive historical PE_TTM and PB samples for one stock strictly before evalDate.
type StockHistory struct {
	PE []market.DatedValue
	PB []market.DatedValue
}

// History3YResult bundles locally cached historical samples across the 3-year monthly anchor grid.
type History3YResult struct {
	ByCode       map[string]StockHistory
	ReadyMonths  int
	TargetMonths int
	AnchorDates  []string
}

func Spec() resolve.DatasetSpec[DailySnapshot] {
	return resolve.DatasetSpec[DailySnapshot]{
		ID:            DatasetID,
		Basis:         Basis,
		FinalizeAfter: 3 * time.Hour, // 收盘后东财估值表于傍晚定稿
		LiveTTL:       func(resolve.Phase) time.Duration { return 30 * time.Minute },
		Budget:        95 * time.Second,
		Validate: func(req resolve.Request, v DailySnapshot) resolve.Verdict {
			if v.Date != req.Key.Date || len(v.Rows) == 0 {
				return resolve.Verdict{Usable: false, Complete: false}
			}
			pe, pb := 0, 0
			for _, row := range v.Rows {
				if row.PETTM != nil {
					pe++
				}
				if row.PB != nil {
					pb++
				}
				if row.Date != req.Key.Date {
					return resolve.Verdict{Usable: false, Complete: false}
				}
			}
			return resolve.Verdict{Usable: true, Complete: len(v.Rows) >= minCompleteRows && pe*2 >= len(v.Rows) && pb*2 >= len(v.Rows)}
		},
		Empty: func(req resolve.Request) DailySnapshot { return DailySnapshot{Date: req.Key.Date, Rows: []Row{}} },
	}
}

var (
	mu         sync.Mutex
	current    *resolve.Resolver[DailySnapshot]
	backfiller *resolve.Backfiller
)

func NewResolver(clock resolve.Clock, get Getter, pace time.Duration) *resolve.Resolver[DailySnapshot] {
	if get == nil {
		get = market.SourceJSONGet
	}
	return resolve.New(Spec(), clock, sources.Cache().Store, pace, eastmoneyProvider{get: get, clock: clock})
}

func defaultResolver() *resolve.Resolver[DailySnapshot] {
	mu.Lock()
	defer mu.Unlock()
	if current == nil {
		current = NewResolver(resolve.SystemClock(), nil, 0)
	}
	return current
}

// Use replaces the resolver and returns a restore function for tests.
func Use(r *resolve.Resolver[DailySnapshot]) func() {
	mu.Lock()
	old := current
	current = r
	mu.Unlock()
	return func() { mu.Lock(); current = old; mu.Unlock() }
}

func Daily(ctx context.Context, date string) (DailySnapshot, resolve.Envelope[DailySnapshot]) {
	env := defaultResolver().Resolve(ctx, resolve.Key{Date: date})
	return env.Value, env
}

// SettledOn reads a locally finalized valuation snapshot for date without network traffic.
func SettledOn(ctx context.Context, date string) (DailySnapshot, bool) {
	env, ok := defaultResolver().Cached(resolve.WithOffline(ctx), resolve.Key{Date: date})
	return env.Value, ok && (env.Status == contract.StatusOK || env.Status == contract.StatusPartial) &&
		len(env.Value.Rows) > 0 && env.Value.Date == date
}

// MonthlyAnchorDatesWithClock aligns each historical month-end to its actual last A-share trading day
// via the authoritative trading calendar (Fuyao -> SZSE -> holiday-cn). Months with unknown calendars are omitted.
func MonthlyAnchorDatesWithClock(clk resolve.Clock, evalDate string, months int) []string {
	t, err := time.Parse(time.DateOnly, evalDate)
	if err != nil || months <= 0 || clk.Calendar == nil {
		return nil
	}
	anchors := make([]string, 0, months)
	seen := make(map[string]bool, months)
	firstOfCurMonth := time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
	for m := 1; m <= months; m++ {
		monthEnd := firstOfCurMonth.AddDate(0, -(m - 1), -1)
		monthEndStr := monthEnd.Format(time.DateOnly)
		days, derr := clk.TradingDaysBack(monthEndStr, 1)
		if derr != nil || len(days) != 1 {
			continue
		}
		d := days[0]
		if d < evalDate && !seen[d] {
			seen[d] = true
			anchors = append(anchors, d)
		}
	}
	return anchors
}

// LoadHistory3Y reads cached 3-year monthly valuation anchors strictly before evalDate.
// Only complete finalized monthly snapshots (StatusOK + >= minCompleteRows) count toward ReadyMonths;
// partial snapshots are re-queued for backfill and never satisfy the 36-month completeness gate.
func LoadHistory3Y(ctx context.Context, evalDate string) History3YResult {
	r := defaultResolver()
	offlineCtx := resolve.WithOffline(ctx)
	clk := r.Clock.ForContext(offlineCtx)
	anchors := MonthlyAnchorDatesWithClock(clk, evalDate, HistoryMonths)
	res := History3YResult{
		ByCode:       map[string]StockHistory{},
		TargetMonths: HistoryMonths,
		AnchorDates:  anchors,
	}
	if _, err := clk.ParseDay(evalDate); err == nil && !resolve.Offline(ctx) && len(anchors) < HistoryMonths {
		enqueueBackfill(resolve.Key{Dataset: DatasetID, Date: evalDate, Params: calendarBackfill})
	}
	stored, _ := r.Stored(offlineCtx, anchors)
	var missing []string
	for _, d := range anchors {
		env, ok := stored[d]
		if !ok && r.Store != nil {
			rec, found, err := r.Store.Get(offlineCtx, resolve.Key{Dataset: DatasetID, Date: d})
			if err == nil && found && rec.Basis == Basis && rec.Status == contract.StatusPartial {
				var preview DailySnapshot
				if json.Unmarshal(rec.Payload, &preview) == nil && r.Spec.Validate(resolve.Request{Key: rec.Key}, preview).Usable {
					env = resolve.Envelope[DailySnapshot]{Key: rec.Key, Value: preview, Status: contract.StatusPartial}
					ok = true
				}
			}
		}
		complete := ok && completeAnchor(r, env)
		if !complete {
			missing = append(missing, d)
			// 残缺月截面可供交互预览，但绝不计入 ReadyMonths，且重新排入补数
			if !ok || (env.Status != contract.StatusOK && env.Status != contract.StatusPartial) || len(env.Value.Rows) == 0 {
				continue
			}
		} else {
			res.ReadyMonths++
		}
		for _, row := range env.Value.Rows {
			h := res.ByCode[row.Code]
			if row.PETTM != nil && !math.IsNaN(*row.PETTM) && !math.IsInf(*row.PETTM, 0) && *row.PETTM > 0 {
				h.PE = append(h.PE, market.DatedValue{Date: row.Date, Value: *row.PETTM})
			}
			if row.PB != nil && !math.IsNaN(*row.PB) && !math.IsInf(*row.PB, 0) && *row.PB > 0 {
				h.PB = append(h.PB, market.DatedValue{Date: row.Date, Value: *row.PB})
			}
			res.ByCode[row.Code] = h
		}
	}
	if !resolve.Offline(ctx) {
		ScheduleBackfill(missing)
	}
	return res
}

func completeAnchor(r *resolve.Resolver[DailySnapshot], env resolve.Envelope[DailySnapshot]) bool {
	return env.Status == contract.StatusOK && r.Spec.Validate(resolve.Request{Key: env.Key}, env.Value).Complete
}

// ScheduleBackfill enqueues missing valuation dates onto a low-rate serial backfiller.
func ScheduleBackfill(dates []string) {
	keys := make([]resolve.Key, 0, len(dates))
	for _, d := range dates {
		keys = append(keys, resolve.Key{Dataset: DatasetID, Date: d})
	}
	enqueueBackfill(keys...)
}

func enqueueBackfill(keys ...resolve.Key) {
	if !sources.Writable() || len(keys) == 0 {
		return
	}
	mu.Lock()
	if backfiller == nil {
		backfiller = resolve.NewBackfiller(2*time.Second, func(ctx context.Context, key resolve.Key) {
			if key.Params != calendarBackfill {
				_, _ = Daily(ctx, key.Date) // The resolver owns the request budget.
				return
			}
			r := defaultResolver()
			anchors := MonthlyAnchorDatesWithClock(r.Clock.ForContext(ctx), key.Date, HistoryMonths)
			stored, _ := r.Stored(resolve.WithOffline(ctx), anchors)
			var missing []string
			for _, day := range anchors {
				if env, ok := stored[day]; !ok || !completeAnchor(r, env) {
					missing = append(missing, day)
				}
			}
			ScheduleBackfill(missing)
		})
	}
	bf := backfiller
	mu.Unlock()
	bf.Enqueue(keys...)
}

// ForEval reads the exact day's finalized PE and PB and arranges to fill a cold
// cache once the source's settlement window has ended.
func ForEval(ctx context.Context, date string) (DailySnapshot, bool) {
	if snap, ok := SettledOn(ctx, date); ok {
		return snap, true
	}
	if !resolve.Offline(ctx) {
		r := defaultResolver()
		if state, known := r.Clock.ForContext(ctx).SettlementOf(date, r.Spec.FinalizeAfter); known && state == resolve.Settled {
			if sources.Writable() {
				ScheduleBackfill([]string{date})
			} else {
				snap, env := Daily(ctx, date)
				return snap, snap.Date == date && (env.Status == contract.StatusOK || env.Status == contract.StatusPartial)
			}
		}
	}
	return DailySnapshot{}, false
}

// Rank3Y computes the 0..100 median-rank position of a positive current valuation (PE_TTM or PB)
// against positive historical samples strictly before evalDate using market.PositionOf.
// Non-positive current values or insufficient history (< market.PositionMinSamples) yield nil.
func Rank3Y(currentVal *float64, hist []market.DatedValue, evalDate string) *float64 {
	if currentVal == nil || math.IsNaN(*currentVal) || math.IsInf(*currentVal, 0) || *currentVal <= 0 {
		return nil
	}
	pos := market.PositionOf(currentVal, "当前估值未知", hist, evalDate, "历史估值样本不足", "valuation.3y")
	if pos == nil || pos.Pct == nil {
		return nil
	}
	v := math.Round(*pos.Pct*100) / 100
	return &v
}

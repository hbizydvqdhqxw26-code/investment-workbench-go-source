// Package breadth implements the settled daily A-share market breadth dataset.
package breadth

import (
	"context"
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

const DatasetID = "breadth.daily"

const (
	Basis           = "当日有成交的沪深京 A 股，涨跌按昨收比较，成交额为个股成交额合计（元），涨跌幅中位数单位 %+code-v2+bins-v1"
	closePhase      = "close"
	minimumSample   = 1000
	tdxBreadthDepth = 260
	backfillPace    = 2 * time.Second
)

// Spec 广度数据集声明。盘后包原始行由 sources 缓存（输入列），涨跌家数算好存下（公式列），Basis 改了就本地重算。
func Spec() resolve.DatasetSpec[market.BreadthHistoryDay] {
	return resolve.DatasetSpec[market.BreadthHistoryDay]{
		ID:            DatasetID,
		Basis:         Basis,
		FinalizeAfter: market.TDXDailyFinalizeAfter,
		Budget:        40 * time.Second,
		Lead:          6 * time.Second,
		Validate:      validate,
		Empty: func(req resolve.Request) market.BreadthHistoryDay {
			return market.BreadthHistoryDay{Date: req.Key.Date}
		},
	}
}

func validate(req resolve.Request, day market.BreadthHistoryDay) resolve.Verdict {
	if day.Date != req.Key.Date {
		return resolve.Verdict{Issues: []contract.Issue{{
			Code: "date_mismatch", Severity: contract.SeverityError,
			Detail: fmt.Sprintf("来源日期 %s 与请求交易日 %s 不符", day.Date, req.Key.Date),
		}}}
	}
	if day.Sample < minimumSample || day.Up < 0 || day.Down < 0 || day.Flat < 0 {
		return resolve.Verdict{Issues: []contract.Issue{{
			Code: "invalid_breadth_sample", Severity: contract.SeverityError,
			Detail: "样本不足或涨跌家数无效",
		}}}
	}
	if len(day.BinCounts) > 0 {
		valid := len(day.BinCounts) == 11
		up, flat, down := 0, 0, 0
		for i, count := range day.BinCounts {
			valid = valid && count >= 0
			switch {
			case i < 5:
				up += count
			case i == 5:
				flat += count
			default:
				down += count
			}
		}
		if !valid || up != day.Up || flat != day.Flat || down != day.Down || up+flat+down != day.Sample {
			return resolve.Verdict{Issues: []contract.Issue{{
				Code: "invalid_breadth_bins", Severity: contract.SeverityError,
				Detail: "涨跌分布必须为 11 个非负计数，且与涨平跌及样本总数守恒",
			}}}
		}
	}
	if day.Status != contract.StatusOK || day.Phase != closePhase || day.Up+day.Down+day.Flat != day.Sample {
		return resolve.Verdict{Usable: true, Issues: []contract.Issue{{
			Code: "incomplete_breadth", Severity: contract.SeverityWarn,
			Detail: "广度来源未完成收盘采集或样本不齐",
		}}}
	}
	return resolve.Verdict{Usable: true, Complete: true}
}

// NewResolver 组装广度解析器（生产与测试共用）：唯一来源是技能端点 tdx_daily_package，经 sources 缓存。
func NewResolver(clock resolve.Clock, pace time.Duration) *resolve.Resolver[market.BreadthHistoryDay] {
	return resolve.New(Spec(), clock, sources.Cache().Store, pace, tdxProvider{fetch: func(ctx context.Context, day string) ([]market.TDXDailyRow, error) {
		return sources.TDXDay(ctx, day, true)
	}})
}

var (
	mu      sync.Mutex
	current *resolve.Resolver[market.BreadthHistoryDay]
)

func configuredResolver() *resolve.Resolver[market.BreadthHistoryDay] {
	mu.Lock()
	defer mu.Unlock()
	if current == nil {
		current = NewResolver(resolve.SystemClock(), backfillPace)
	}
	return current
}

// Use binds a test resolver and returns a function to restore the previous one.
func Use(r *resolve.Resolver[market.BreadthHistoryDay]) func() {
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

func latestSettledDay(clock resolve.Clock, finalizeAfter time.Duration) (string, error) {
	day, err := clock.LatestDay()
	if err != nil {
		return "", err
	}
	if state, _ := clock.SettlementOf(day, finalizeAfter); state == resolve.Settled {
		return day, nil
	}
	return clock.PrevTradingDay(day)
}

// History 已收盘交易日的广度（升序）。准备模式同步取数，其余调用读取本地并按需安排补数。
func History(ctx context.Context, endDay string, n int) market.BreadthHistory {
	r := configuredResolver()
	allowBackfill := sources.Writable() && !resolve.Offline(ctx) && !resolve.Preparing(ctx)
	clock := r.Clock.ForContext(ctx)
	out := market.BreadthHistory{Days: []market.BreadthHistoryDay{}}
	if n <= 0 {
		return out
	}
	latest, err := latestSettledDay(clock, r.Spec.FinalizeAfter)
	if err != nil {
		out.Error = err.Error()
		return out
	}
	if endDay != "" {
		end, err := clock.ParseDay(endDay)
		if err != nil {
			out.Error = err.Error()
			return out
		}
		latest = min(latest, end.Format(resolve.DateLayout))
	}
	dates, err := clock.TradingDaysBack(latest, n)
	if err != nil && len(dates) == 0 {
		out.Error = err.Error()
		return out
	}
	rows, missing := readHistory(ctx, r, dates, allowBackfill)
	out.Days = rows
	if len(missing) > 0 || len(out.Days) < n {
		out.Error = fmt.Sprintf("广度历史 %d/%d 个交易日", len(dates)-len(missing), n)
		if len(missing) > 0 && n <= 30 && (resolve.Preparing(ctx) || resolve.Offline(ctx)) {
			out.Error += "，缺 " + strings.Join(missing, "、")
		}
		if allowBackfill {
			out.Error += "，缺口已加入后台补数"
		}
	}
	return out
}

func readHistory(ctx context.Context, r *resolve.Resolver[market.BreadthHistoryDay], dates []string, allowBackfill bool) ([]market.BreadthHistoryDay, []string) {
	out := make([]market.BreadthHistoryDay, 0, len(dates))
	var pending []resolve.Key
	var missing []string
	for _, date := range dates {
		key := resolve.Key{Dataset: DatasetID, Date: date}
		var env resolve.Envelope[market.BreadthHistoryDay]
		var ok bool
		if resolve.Preparing(ctx) {
			env = r.Resolve(ctx, key)
			ok = env.HasValue()
		} else {
			env, ok = r.Cached(ctx, key)
		}
		if ok {
			out = append(out, env.Value)
		}
		if !ok || env.Status != contract.StatusOK {
			pending = append(pending, key)
			missing = append(missing, date)
		}
	}
	slices.Reverse(out)
	if allowBackfill {
		r.Backfill.Enqueue(pending...)
	}
	return out, missing
}

// Prefetch 把一个收盘日的盘后包放进后台补数（调用方不发网络请求）。
func Prefetch(ctx context.Context, date string) {
	r := configuredResolver()
	if !sources.Writable() {
		return
	}
	if date == "" {
		day, err := latestSettledDay(r.Clock, r.Spec.FinalizeAfter)
		if err == nil {
			readHistory(ctx, r, []string{day}, true)
		}
		return
	}
	day, err := r.Clock.ParseDay(date)
	if err != nil {
		return
	}
	date = day.Format(resolve.DateLayout)
	if settlement, _ := r.Clock.SettlementOf(date, r.Spec.FinalizeAfter); settlement == resolve.Settled {
		readHistory(ctx, r, []string{date}, true)
	}
}

package capability

// prev_metric.go — 阶段 1：11 项核心指标的前一交易日基准（R-WB-205/206，
// 规格《指标带前一交易日》FR-02/FR-05/FR-06）。
//
// 每个指标同时给出今日值（数据本来就在手上，顺手带出）与前一交易日值，
// 并说明对比口径：prev_close 是前一交易日终值，prev_same_time 是前一交易日
// 同一时刻的累计值。取不到时 prev_value 为 null、prev_status=unavailable、
// prev_reason 写原因——不填 0，也不拿昨收盘冒充盘中同期。
//
// 基准日语义（与 trading_calendar.go 的 market.SessionDate/market.PrevTradingDay 配套）：
//   - 当前基准日：情绪/广度在集合竞价开始时切当日，大盘温度在连续竞价开始时切当日；
//     各自切换之前显示上一交易日收盘值；非交易日取之前最近的交易日。
//   - 前一交易日：严格早于基准日的最近交易日（周一取上周五，节后首日取节前最后一天）。

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/breadth"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/index"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/minute"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/pools"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/quotes"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/models"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"

	"gorm.io/gorm"
)

const (
	// PrevStatusOK 前一交易日值可用。
	PrevStatusOK = "ok"
	// PrevStatusUnavailable 前一交易日值不可用，原因写在 prev_reason。
	PrevStatusUnavailable = "unavailable"
)

// PrevMetric 一个指标的今日值与前一交易日基准。数值字段用指针区分「真实 0」与「未知」。
type PrevMetric struct {
	ID          string   `json:"id"`
	CompareMode string   `json:"compare_mode"`
	Value       *float64 `json:"value"`
	ValueReason string   `json:"value_reason,omitempty"`
	PrevValue   *float64 `json:"prev_value"`
	PrevDate    string   `json:"prev_date"`
	PrevAsOf    string   `json:"prev_as_of,omitempty"` // prev_close 只到日期；prev_same_time 到分钟
	PrevAt      string   `json:"prev_at,omitempty"`    // HH:MM；空 = 前一交易日终值，界面按「昨收」标注
	PrevStatus  string   `json:"prev_status"`
	PrevReason  string   `json:"prev_reason,omitempty"`
	Delta       *float64 `json:"delta,omitempty"`
	DeltaPct    *float64 `json:"delta_pct,omitempty"`
	// Position 今日值在本机历史里的位置（分位与样本数），见 metric_position.go。
	Position *MetricPosition `json:"position,omitempty"`
}

// PrevMetricPacket 11 项指标的今昨对比一屏。
type PrevMetricPacket struct {
	AsOf       string            `json:"as_of"`
	TradeDate  string            `json:"trade_date"`
	PrevDate   string            `json:"prev_date"`
	Phase      string            `json:"phase"`
	Metrics    []PrevMetric      `json:"metrics"`
	Units      map[string]string `json:"units"`
	Errors     map[string]string `json:"errors,omitempty"`
	RetryError string            `json:"retry_error,omitempty"`
}

// PrevMetricInputs 组装一屏指标所需的来源。指针为 nil 表示该来源本次不可用，
// 原因写在对应的 Reason 字段；BuildPrevMetrics 只用入参，不自己取数，便于离线夹具。
type PrevMetricInputs struct {
	AsOf      time.Time
	TradeDate time.Time
	PrevDate  time.Time
	Phase     market.TradingPhase

	TodayPool       *market.PoolSnapshot
	TodayPoolReason string
	Overview        *market.MarketOverview
	OverviewReason  string
	Trend           *market.MarketTrend
	TrendReason     string

	PrevPool            *market.PoolSnapshot
	PrevPoolReason      string
	Breadth             []market.BreadthHistoryDay // 同时用于昨值与分位，含基准日
	BreadthReason       string
	AmountHistory       []datedValue
	AmountHistoryReason string
	IndexHistory        []datedValue
	IndexHistoryReason  string

	PoolHistory       []PoolHistoryDay // 早于基准日的四池归档，用于分位
	PoolHistoryReason string
	PrevIndex         *market.IndexTrend
	PrevIndexReason   string

	// 前一交易日同一时刻的盘中留存（intraday_sample.go）：有就把广度与四池改成「昨同期」对比；
	// 没有（还没积累、不在交易时段）时这些指标照旧比昨收。
	PrevSample       *models.IntradayMarketSample
	PrevSampleReason string
	// 前一交易日收盘那一格的留存：只给涨跌中位数当「昨收」（复盘批次不存中位数）。
	PrevCloseSample *models.IntradayMarketSample
}

// PrevTradingDayResult App.PrevTradingDay 的返回：日期或不可用原因。
type PrevTradingDayResult struct {
	AsOf   string `json:"as_of"`
	Date   string `json:"date"`
	Known  bool   `json:"known"`
	Reason string `json:"reason,omitempty"`
}

const prevMetricPreOpenReason = "盘前未开盘，今日值尚未产生"

// ParsePrevMetricTime 解析工作台时点。空串取当前时刻；
// 支持 YYYY-MM-DD[ HH:MM[:SS]]、HH:MM[:SS]（取今天）、RFC3339。
// 只给日期时按当日零点解析：当日尚未开盘，今日值按空处理，前一交易日值照常给。
func ParsePrevMetricTime(raw string) (time.Time, error) {
	raw = strings.TrimSpace(raw)
	now := resolve.SystemClock().Now().In(market.TradingLocation)
	if raw == "" {
		return now, nil
	}
	for _, layout := range []string{"2006-01-02 15:04:05", "2006-01-02 15:04", "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, raw, market.TradingLocation); err == nil {
			return t, nil
		}
	}
	for _, layout := range []string{"15:04:05", "15:04"} {
		if t, err := time.ParseInLocation(layout, raw, market.TradingLocation); err == nil {
			return time.Date(now.Year(), now.Month(), now.Day(), t.Hour(), t.Minute(), t.Second(), 0, market.TradingLocation), nil
		}
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t.In(market.TradingLocation), nil
	}
	return time.Time{}, fmt.Errorf("时点 %q 认不出（支持 YYYY-MM-DD[ HH:MM[:SS]]、HH:MM[:SS]、RFC3339）", raw)
}

// prevMetricDates 定这次指标带的基准日与前一交易日。连续竞价开始前显示上一交易日收盘值，
// 连续竞价开始后恢复当日。
// 非交易日本来就取之前的最近交易日，不在这里再退。失败时 reason 非空。
func prevMetricDates(asOf time.Time) (tradeDate, prevDate time.Time, phase market.TradingPhase, shifted bool, reason string) {
	return prevMetricDatesForPanel(context.Background(), asOf, "markettemp")
}

// prevMetricDatesForPanel 按面板真源的开盘边界定日，所有面板共用回退和前一交易日算法。
func prevMetricDatesForPanel(ctx context.Context, asOf time.Time, panel string) (tradeDate, prevDate time.Time, phase market.TradingPhase, shifted bool, reason string) {
	start := market.MinuteContinuousOpen
	if panel == "sentiment" || panel == "breadth" {
		start = market.MinutePreOpenStart
	}
	read := market.TradingContextAt
	if resolve.Offline(ctx) {
		read = market.LocalTradingContextAt
	}
	dates := read(asOf)
	if !dates.CalendarKnown || dates.SessionDate == nil || dates.PrevTradingDay == nil || dates.TradingPhase == nil {
		return time.Time{}, time.Time{}, market.PhaseClosed, false, "交易日历不可用"
	}
	clock := resolve.SystemClock().ForContext(ctx)
	tradeDate, _ = clock.ParseDay(*dates.SessionDate)
	prevDate, _ = clock.ParseDay(*dates.PrevTradingDay)
	phase = *dates.TradingPhase
	if start == market.MinutePreOpenStart && phase == market.PhasePreOpen {
		phase = market.TradingPhase(resolve.PhaseAuction)
	}
	local := asOf.In(market.TradingLocation)
	if sameCalendarDate(local, tradeDate) && local.Hour()*60+local.Minute() < start {
		tradeDate, phase, shifted = prevDate, market.PhaseClosed, true
		prev, err := clock.PrevTradingDay(*dates.PrevTradingDay)
		if err != nil {
			return tradeDate, time.Time{}, phase, shifted, err.Error()
		}
		prevDate, _ = clock.ParseDay(prev)
	}
	return tradeDate, prevDate, phase, shifted, ""
}

// GetPrevMetricsPacket 按 asOf 组装 11 项指标；dao 是本机盘中留存库（桌面传在用连接，CLI/MCP 传只读连接，nil 时同期基准写明缺口）。取数走现役入口，缓存各入口自己负责。
// asOf 只支持当前交易日或最近一个交易日：今天值来自实时入口，历史回看请显式取历史数据。
// 连续竞价开始前，指标带显示上一交易日收盘值。
func GetPrevMetricsPacket(asOf time.Time, dao *gorm.DB) PrevMetricPacket {
	return getPrevMetricsPacket(context.Background(), asOf, "", dao)
}

// GetMarketTempMetricsPacket reads only the sources the temperature panel needs.
func GetMarketTempMetricsPacket(asOf time.Time, dao *gorm.DB) PrevMetricPacket {
	return getPrevMetricsPacket(context.Background(), asOf, "markettemp", dao)
}

// GetSentimentMetricsPacket reads only the pool and sample sources needed by the sentiment panel,
// so slow full-market quote rebuilds or index trends never block sentiment yesterday deltas.
func GetSentimentMetricsPacket(asOf time.Time, dao *gorm.DB) PrevMetricPacket {
	return getPrevMetricsPacket(context.Background(), asOf, "sentiment", dao)
}

// GetBreadthMetricsPacket reads only the overview, breadth history, and sample sources needed by the breadth panel.
func GetBreadthMetricsPacket(asOf time.Time, dao *gorm.DB) PrevMetricPacket {
	return getPrevMetricsPacket(context.Background(), asOf, "breadth", dao)
}

func getPrevMetricsPacket(ctx context.Context, asOf time.Time, panel string, dao *gorm.DB) PrevMetricPacket {
	tradeDate, prevDate, phase, shifted, reason := prevMetricDatesForPanel(ctx, asOf, panel)
	if reason != "" {
		packet := unavailableMetricPacket(asOf, phase, reason, panel)
		if panel == "markettemp" {
			packet.RetryError = reason
		}
		return packet
	}
	if shifted {
		// 展示的是上一交易日收盘：asOf 也落到那天收盘，指标包的日期与值同源
		asOf = time.Date(tradeDate.Year(), tradeDate.Month(), tradeDate.Day(),
			market.MinuteAfternoonClose/60, market.MinuteAfternoonClose%60, 0, 0, market.TradingLocation)
	}

	in := PrevMetricInputs{
		AsOf:      asOf,
		TradeDate: tradeDate,
		PrevDate:  prevDate,
		Phase:     phase,
	}

	needSentiment := panel == "" || panel == "sentiment"
	needBreadth := panel == "" || panel == "breadth"
	needMarketTemp := panel == "" || panel == "markettemp"
	preOpen := prevMetricPreOpen(in)

	var wg sync.WaitGroup
	if needSentiment {
		wg.Go(func() {
			if preOpen {
				return
			}
			snap := pools.Snapshot(ctx, "")
			if snap.Date == tradeDate.Format("20060102") {
				in.TodayPool = &snap
			} else {
				in.TodayPoolReason = fmt.Sprintf("池子快照日期 %s 与基准日 %s 不一致，今天还没有池子数据", displayPoolDate(snap.Date), tradeDate.Format(time.DateOnly))
			}
		})
		wg.Go(func() {
			snapPrev := prevPoolSnapshot(ctx, prevDate.Format("20060102"))
			in.PrevPool = &snapPrev
		})
		wg.Go(func() {
			in.PoolHistory, in.PoolHistoryReason = loadPoolHistory(ctx, prevDate.Format("20060102"), PositionWindow)
		})
	}
	if needBreadth {
		wg.Go(func() {
			// 仅取全市场广度与指数概览，不再重复计算两市成交额。
			ov := market.OverviewFrom(quotes.Get(ctx))
			// 盘前退到上一交易日时，那份收盘快照本来就会过期（stale），日期对上就要用
			if ov.Date == tradeDate.Format(time.DateOnly) && (!ov.Stale || shifted) {
				in.Overview = &ov
			} else if ov.Date != tradeDate.Format(time.DateOnly) {
				in.OverviewReason = fmt.Sprintf("全市场快照日期 %q 与基准日 %s 不一致", ov.Date, tradeDate.Format(time.DateOnly))
			} else {
				in.OverviewReason = firstNonEmpty(ov.Error, "全市场快照已过期，正在后台刷新")
			}
		})
		if !needMarketTemp {
			wg.Go(func() { loadBreadthPositionHistory(ctx, &in) })
		}
	}
	if needSentiment || needBreadth {
		wg.Go(func() {
			prevStr := prevDate.Format(time.DateOnly)
			in.PrevSample, in.PrevSampleReason = SameTimeSample(dao, prevStr, asOf)
			if needBreadth {
				in.PrevCloseSample = CloseSample(dao, prevStr)
			}
		})
	}
	var trend market.MarketTrend
	if needMarketTemp {
		if needBreadth {
			wg.Go(func() { loadMarketPositionHistory(ctx, &in) })
		} else {
			wg.Go(func() { loadIndexPositionHistory(ctx, &in) })
		}
		wg.Go(func() {
			if resolve.Offline(ctx) {
				trend = storedMarketTrend(ctx, []string{market.ShanghaiCode})
			} else {
				trend = minute.OverviewTrend(ctx)
			}
		})
	}
	wg.Wait()
	if needMarketTemp {
		in.Trend = &trend
		in.TrendReason = trend.Error
		for i := range trend.Indices {
			if trend.Indices[i].Code == "sh000001" {
				idx := trend.Indices[i]
				in.PrevIndex = &idx
				break
			}
		}
		if in.PrevIndex == nil {
			in.PrevIndexReason = "大盘分时里没有上证指数"
			if trend.Error != "" {
				in.PrevIndexReason = trend.Error
			}
		}
	}
	packet := buildPrevMetrics(in, panel)
	if panel == "markettemp" && !prevMetricPreOpen(in) {
		for _, metric := range packet.Metrics {
			if metric.Value == nil {
				packet.RetryError = firstNonEmpty(trend.RetryError, metric.ValueReason)
				break
			}
		}
	}
	return packet
}

func loadBreadthPositionHistory(ctx context.Context, in *PrevMetricInputs) {
	end := in.TradeDate.Format(time.DateOnly)
	history := breadth.History(ctx, end, PositionWindow+1)
	in.Breadth, in.BreadthReason = history.Days, history.Error
}

func loadMarketPositionHistory(ctx context.Context, in *PrevMetricInputs) {
	loadBreadthPositionHistory(ctx, in)
	loadIndexPositionHistory(ctx, in)
}

func loadIndexPositionHistory(ctx context.Context, in *PrevMetricInputs) {
	end := in.TradeDate.Format(time.DateOnly)
	// 指数同时补齐留存窗口；分位计算再剔除基准日并截取最近 250 日。
	days := index.DefaultHistoryDepth + 1
	in.AmountHistory, in.AmountHistoryReason = index.TwoMarketAmount(ctx, end, days)
	in.IndexHistory, in.IndexHistoryReason = index.PctHistory(ctx, index.ShanghaiSymbol, end, days)
}

// BuildPrevMetrics 用给定来源组装 11 项指标。纯计算：不取数、不读时钟。
func BuildPrevMetrics(in PrevMetricInputs) PrevMetricPacket {
	return buildPrevMetrics(in, "")
}

func buildPrevMetrics(in PrevMetricInputs, panel string) PrevMetricPacket {
	tradeDate := in.TradeDate.Format("2006-01-02")
	prevDate := in.PrevDate.Format("2006-01-02")
	packet := PrevMetricPacket{
		AsOf:      in.AsOf.In(market.TradingLocation).Format("2006-01-02 15:04:05"),
		TradeDate: tradeDate,
		PrevDate:  prevDate,
		Phase:     string(in.Phase),
		Units:     map[string]string{},
	}
	preOpen := prevMetricPreOpen(in)
	valueBlockedReason := ""
	if preOpen {
		valueBlockedReason = prevMetricPreOpenReason
	}

	todayPool := in.TodayPool
	todayPoolReason := in.TodayPoolReason
	if preOpen && todayPool != nil {
		todayPool = nil
		todayPoolReason = prevMetricPreOpenReason
	}

	defs := contract.IndicatorDefinitions()
	packet.Metrics = make([]PrevMetric, 0, len(defs))
	for _, def := range defs {
		if panel != "" && def.Panel != panel {
			continue
		}
		m := PrevMetric{
			ID:          def.ID,
			CompareMode: def.CompareMode,
			PrevDate:    prevDate,
			PrevStatus:  PrevStatusUnavailable,
		}
		packet.Units[def.ID] = def.Unit
		if def.CompareMode == contract.ComparePrevClose {
			m.PrevAsOf = prevDate
		}
		switch def.ID {
		case "zt_count":
			setTodayCount(&m, todayPool, todayPoolReason, "ZT", poolZT)
			setPrevCount(&m, in.PrevPool, in.PrevPoolReason, "ZT", poolZT)
		case "zb_count":
			setTodayCount(&m, todayPool, todayPoolReason, "ZB", poolZB)
			setPrevCount(&m, in.PrevPool, in.PrevPoolReason, "ZB", poolZB)
		case "dt_count":
			setTodayCount(&m, todayPool, todayPoolReason, "DT", poolDT)
			setPrevCount(&m, in.PrevPool, in.PrevPoolReason, "DT", poolDT)
		case "seal_rate":
			setTodaySealRate(&m, todayPool, todayPoolReason)
			setPrevSealRate(&m, in.PrevPool, in.PrevPoolReason)
		case "max_board":
			setTodayMaxBoard(&m, todayPool, todayPoolReason)
			setPrevMaxBoard(&m, in.PrevPool, in.PrevPoolReason)
		case "up_count":
			setTodayBreadth(&m, in.Overview, in.OverviewReason, func(o *market.MarketOverview) *float64 { return floatPtr(float64(o.Up)) })
			setPrevBreadth(&m, in.Breadth, in.BreadthReason, prevDate, func(d *market.BreadthHistoryDay) *float64 { return floatPtr(float64(d.Up)) })
		case "flat_count":
			setTodayBreadth(&m, in.Overview, in.OverviewReason, func(o *market.MarketOverview) *float64 { return floatPtr(float64(o.Flat)) })
			setPrevBreadth(&m, in.Breadth, in.BreadthReason, prevDate, func(d *market.BreadthHistoryDay) *float64 { return floatPtr(float64(d.Flat)) })
		case "down_count":
			setTodayBreadth(&m, in.Overview, in.OverviewReason, func(o *market.MarketOverview) *float64 { return floatPtr(float64(o.Down)) })
			setPrevBreadth(&m, in.Breadth, in.BreadthReason, prevDate, func(d *market.BreadthHistoryDay) *float64 { return floatPtr(float64(d.Down)) })
		case "median_pct":
			if in.Overview != nil && in.Overview.Median != nil {
				m.Value = floatPtr(*in.Overview.Median)
			} else {
				m.ValueReason = firstNonEmpty(in.OverviewReason, "全市场快照里没有涨跌中位数")
			}
			m.PrevReason = "广度归档与盘中留存里还没有前一交易日的涨跌中位数"
			if c := in.PrevCloseSample; c != nil && c.Median != nil {
				m.PrevValue = floatPtr(*c.Median)
				m.PrevStatus = PrevStatusOK
				m.PrevReason = ""
			} else {
				for i := range in.Breadth {
					d := &in.Breadth[i]
					if normalizeHistoryDate(d.Date) == prevDate && d.MedianPct != nil {
						m.PrevValue = floatPtr(*d.MedianPct)
						m.PrevStatus = PrevStatusOK
						m.PrevReason = ""
						break
					}
				}
			}
		case "amount_total":
			setAmountMetric(&m, in, tradeDate, prevDate, preOpen)
		case "sh_index_pct":
			setIndexMetric(&m, in, tradeDate, prevDate, preOpen)
		}
		applySameTimeSample(&m, in.PrevSample, prevDate)
		if !preOpen {
			fillFromStoredDays(&m, storedDaily(def.ID, in), tradeDate, prevDate)
		}
		if valueBlockedReason != "" && def.CompareMode != contract.ComparePrevSameTime {
			m.Value = nil
			m.ValueReason = valueBlockedReason
		}
		m.Delta, m.DeltaPct = metricDelta(m.Value, m.PrevValue)
		m.Position = metricPosition(def.ID, m, in, tradeDate)
		packet.Metrics = append(packet.Metrics, m)
	}
	return packet
}

// applySameTimeSample 用前一交易日同一时刻的盘中留存替换「昨收」基准：广度与四池计数在盘中
// 是半天的累计，和昨天全天比会系统性偏低，同刻比才看得出今天是强是弱。该字段没留存就保持原样。
// 成交额与上证涨幅本来就由分时给同刻值，不在这里处理。
func applySameTimeSample(m *PrevMetric, s *models.IntradayMarketSample, prevDate string) {
	if s == nil {
		return
	}
	v := sameTimeValue(m.ID, s)
	if v == nil {
		return
	}
	clock := minuteClock(s.Minute)
	m.CompareMode = contract.ComparePrevSameTime
	m.PrevValue = v
	m.PrevStatus = PrevStatusOK
	m.PrevReason = ""
	m.PrevAt = clock
	m.PrevAsOf = prevDate + " " + clock
}

func sameTimeValue(id string, s *models.IntradayMarketSample) *float64 {
	fromInt := func(v *int) *float64 {
		if v == nil {
			return nil
		}
		return floatPtr(float64(*v))
	}
	switch id {
	case "zt_count":
		return fromInt(s.ZT)
	case "zb_count":
		return fromInt(s.ZB)
	case "dt_count":
		return fromInt(s.DT)
	case "seal_rate":
		return copyFloat(s.SealRate)
	case "max_board":
		return fromInt(s.MaxBoard)
	case "up_count":
		return fromInt(s.Up)
	case "flat_count":
		return fromInt(s.Flat)
	case "down_count":
		return fromInt(s.Down)
	case "median_pct":
		return copyFloat(s.Median)
	}
	return nil
}

func setAmountMetric(m *PrevMetric, in PrevMetricInputs, tradeDate, prevDate string, preOpen bool) {
	if in.Trend == nil {
		m.ValueReason = firstNonEmpty(in.TrendReason, "大盘分时未取到")
		m.PrevReason = firstNonEmpty(in.TrendReason, "大盘分时未取到")
		return
	}
	amount := in.Trend.Amount
	if preOpen {
		m.ValueReason = prevMetricPreOpenReason
	} else if amount.TodayIncomplete != "" {
		m.ValueReason = amount.TodayIncomplete
		m.PrevReason = amount.TodayIncomplete
		return
	} else if amount.TodayDate == tradeDate && len(amount.Today) > 0 {
		m.Value = floatPtr(amount.TodayTotal)
	} else if len(amount.Today) == 0 {
		m.ValueReason = firstNonEmpty(in.Trend.RetryError, "当日分时成交额未取到")
	} else {
		m.ValueReason = fmt.Sprintf("成交额最新日期 %q 与基准日 %s 不一致", amount.TodayDate, tradeDate)
	}
	// 当日分时还没到时（盘前、开盘前数据未刷新），最新一日就是前一交易日：
	// 用它的全天值当「昨收」，prev_at 留空让界面标「昨收」而不是「昨同期」。
	if amount.TodayDate == prevDate && len(amount.Today) > 0 {
		m.PrevValue = floatPtr(amount.TodayTotal)
		m.PrevAsOf = prevDate
		m.PrevAt = ""
		m.PrevStatus = PrevStatusOK
		return
	}
	if amount.PrevDate != prevDate {
		m.PrevReason = fmt.Sprintf("分时里的上一交易日 %q 与交易日历 %s 不一致", amount.PrevDate, prevDate)
		return
	}
	if amount.LastTime == "" {
		m.PrevReason = "今日还没有分钟数据，无法确定昨日同期时点"
		return
	}
	if amount.PrevAtNow <= 0 {
		m.PrevReason = fmt.Sprintf("前一交易日 %s 没有分时数据", prevDate)
		return
	}
	m.PrevValue = floatPtr(amount.PrevAtNow)
	m.PrevAsOf = prevDate + " " + amount.LastTime
	m.PrevAt = amount.LastTime
	m.PrevStatus = PrevStatusOK
}

func setIndexMetric(m *PrevMetric, in PrevMetricInputs, tradeDate, prevDate string, preOpen bool) {
	idx := in.PrevIndex
	if idx == nil {
		m.ValueReason = firstNonEmpty(in.PrevIndexReason, "上证指数分时未取到")
		m.PrevReason = firstNonEmpty(in.PrevIndexReason, "上证指数分时未取到")
		return
	}
	if preOpen {
		m.ValueReason = prevMetricPreOpenReason
	} else if idx.Date == tradeDate {
		m.Value = floatPtr(idx.ChangePct)
	} else {
		m.ValueReason = fmt.Sprintf("指数分时日期 %q 与基准日 %s 不一致", idx.Date, tradeDate)
	}
	// 与成交额同一条回退：最新一日就是前一交易日时，它的全天涨幅当「昨收」。
	if idx.Date == prevDate {
		m.PrevValue = floatPtr(idx.ChangePct)
		m.PrevAsOf = prevDate
		m.PrevAt = ""
		m.PrevStatus = PrevStatusOK
		return
	}
	if idx.PrevDate != prevDate {
		m.PrevReason = fmt.Sprintf("分时里的上一交易日 %q 与交易日历 %s 不一致", idx.PrevDate, prevDate)
		return
	}
	if idx.PrevAtNowTime == "" || idx.PrevChangePctAtNow == nil {
		m.PrevReason = "指数分时不足三日，无法还原前一交易日同一时刻的涨幅基准"
		return
	}
	m.PrevValue = floatPtr(*idx.PrevChangePctAtNow)
	m.PrevAsOf = prevDate + " " + idx.PrevAtNowTime
	m.PrevAt = idx.PrevAtNowTime
	m.PrevStatus = PrevStatusOK
}

func setTodayCount(m *PrevMetric, snap *market.PoolSnapshot, reason, pool string, pick func(market.PoolCounts) int) {
	if snap == nil {
		m.ValueReason = firstNonEmpty(reason, "池子快照未取到")
		return
	}
	if err := snap.Errors[pool]; err != "" {
		m.ValueReason = fmt.Sprintf("今日%s池未取到：%s", poolName(pool), err)
		return
	}
	m.Value = floatPtr(float64(pick(snap.Counts)))
}

func setPrevCount(m *PrevMetric, snap *market.PoolSnapshot, reason, pool string, pick func(market.PoolCounts) int) {
	if snap == nil {
		m.PrevReason = firstNonEmpty(reason, "前一交易日池子快照未取到")
		return
	}
	if err := snap.Errors[pool]; err != "" {
		m.PrevReason = fmt.Sprintf("前一交易日%s池未取到：%s", poolName(pool), err)
		return
	}
	m.PrevValue = floatPtr(float64(pick(snap.Counts)))
	m.PrevStatus = PrevStatusOK
}

func setTodaySealRate(m *PrevMetric, snap *market.PoolSnapshot, reason string) {
	if snap == nil {
		m.ValueReason = firstNonEmpty(reason, "池子快照未取到")
		return
	}
	if err := snap.Errors["ZT"]; err != "" {
		m.ValueReason = "今日涨停池未取到：" + err
		return
	}
	if err := snap.Errors["ZB"]; err != "" {
		m.ValueReason = "今日炸板池未取到：" + err
		return
	}
	m.Value = floatPtr(snap.Counts.SealRate)
}

func setPrevSealRate(m *PrevMetric, snap *market.PoolSnapshot, reason string) {
	if snap == nil {
		m.PrevReason = firstNonEmpty(reason, "前一交易日池子快照未取到")
		return
	}
	if err := snap.Errors["ZT"]; err != "" {
		m.PrevReason = "前一交易日涨停池未取到：" + err
		return
	}
	if err := snap.Errors["ZB"]; err != "" {
		m.PrevReason = "前一交易日炸板池未取到：" + err
		return
	}
	m.PrevValue = floatPtr(snap.Counts.SealRate)
	m.PrevStatus = PrevStatusOK
}

func setTodayMaxBoard(m *PrevMetric, snap *market.PoolSnapshot, reason string) {
	if snap == nil {
		m.ValueReason = firstNonEmpty(reason, "池子快照未取到")
		return
	}
	if err := snap.Errors["ZT"]; err != "" {
		m.ValueReason = "今日涨停池未取到：" + err
		return
	}
	m.Value = floatPtr(float64(snap.Counts.MaxBoard))
}

func setPrevMaxBoard(m *PrevMetric, snap *market.PoolSnapshot, reason string) {
	if snap == nil {
		m.PrevReason = firstNonEmpty(reason, "前一交易日池子快照未取到")
		return
	}
	if err := snap.Errors["ZT"]; err != "" {
		m.PrevReason = "前一交易日涨停池未取到：" + err
		return
	}
	m.PrevValue = floatPtr(float64(snap.Counts.MaxBoard))
	m.PrevStatus = PrevStatusOK
}

func setTodayBreadth(m *PrevMetric, ov *market.MarketOverview, reason string, pick func(*market.MarketOverview) *float64) {
	if ov == nil {
		m.ValueReason = firstNonEmpty(reason, "全市场快照未取到")
		return
	}
	if ov.Sample <= 0 {
		m.ValueReason = "全市场快照没有可参与涨跌计算的有效样本"
		return
	}
	m.Value = pick(ov)
}

func setPrevBreadth(m *PrevMetric, days []market.BreadthHistoryDay, reason, prevDate string, pick func(*market.BreadthHistoryDay) *float64) {
	for i := range days {
		if normalizeHistoryDate(days[i].Date) == prevDate {
			m.PrevValue = pick(&days[i])
			m.PrevStatus = PrevStatusOK
			return
		}
	}
	m.PrevReason = firstNonEmpty(reason, "广度定稿库没有该日记录")
}

func prevMetricPreOpen(in PrevMetricInputs) bool {
	local := in.AsOf.In(market.TradingLocation)
	if !sameCalendarDate(local, in.TradeDate) {
		return false
	}
	return local.Hour()*60+local.Minute() < market.MinutePreOpenStart
}

func sameCalendarDate(a, b time.Time) bool {
	a = a.In(market.TradingLocation)
	b = b.In(market.TradingLocation)
	return a.Year() == b.Year() && a.Month() == b.Month() && a.Day() == b.Day()
}

func normalizeHistoryDate(s string) string {
	s = strings.TrimSpace(s)
	if len(s) == 8 && !strings.Contains(s, "-") {
		return s[:4] + "-" + s[4:6] + "-" + s[6:]
	}
	return s
}

func displayPoolDate(date string) string {
	if len(date) == 8 && !strings.Contains(date, "-") {
		return date[:4] + "-" + date[4:6] + "-" + date[6:]
	}
	return date
}

func unavailableMetricPacket(asOf time.Time, phase market.TradingPhase, reason, panel string) PrevMetricPacket {
	if reason == "" {
		reason = "交易日历不可用"
	}
	packet := PrevMetricPacket{
		AsOf:   asOf.In(market.TradingLocation).Format("2006-01-02 15:04:05"),
		Phase:  string(phase),
		Units:  map[string]string{},
		Errors: map[string]string{"calendar": reason},
	}
	for _, def := range contract.IndicatorDefinitions() {
		if panel != "" && def.Panel != panel {
			continue
		}
		packet.Units[def.ID] = def.Unit
		packet.Metrics = append(packet.Metrics, PrevMetric{
			ID:          def.ID,
			CompareMode: def.CompareMode,
			PrevStatus:  PrevStatusUnavailable,
			PrevReason:  reason,
		})
	}
	return packet
}

func metricDelta(value, prev *float64) (*float64, *float64) {
	if value == nil || prev == nil {
		return nil, nil
	}
	delta := *value - *prev
	var deltaPct *float64
	if *prev != 0 {
		pct := (*value / *prev - 1) * 100
		deltaPct = &pct
	}
	return &delta, deltaPct
}

func poolName(pool string) string {
	switch pool {
	case "ZT":
		return "涨停"
	case "ZB":
		return "炸板"
	case "DT":
		return "跌停"
	case "YZT":
		return "昨涨停"
	}
	return pool
}

func poolZT(c market.PoolCounts) int { return c.ZT }
func poolZB(c market.PoolCounts) int { return c.ZB }
func poolDT(c market.PoolCounts) int { return c.DT }

const prevPoolTTL = 10 * time.Minute

var (
	prevPoolMu    sync.Mutex
	prevPoolCache struct {
		date string
		at   time.Time
		snap *market.PoolSnapshot
	}
)

// prevPoolSnapshot 前一交易日的池子快照：按日期缓存 10 分钟，只要没有取数错误就复用。
// 前一交易日的收盘数据当天不再变化，10 分钟是防呆上限。
func prevPoolSnapshot(ctx context.Context, date string) market.PoolSnapshot {
	if resolve.Preparing(ctx) || resolve.Offline(ctx) {
		return pools.Snapshot(ctx, date)
	}
	prevPoolMu.Lock()
	defer prevPoolMu.Unlock()
	if prevPoolCache.snap != nil && prevPoolCache.date == date && resolve.SystemClock().Now().Sub(prevPoolCache.at) < prevPoolTTL {
		return *prevPoolCache.snap
	}
	snap := pools.Snapshot(ctx, date)
	if len(snap.Errors) == 0 {
		cached := snap
		prevPoolCache.date, prevPoolCache.at, prevPoolCache.snap = date, resolve.SystemClock().Now(), &cached
	}
	return snap
}

// metricPosition 用调用方给出的定稿序列计算指标在历史中的位置。
func metricPosition(id string, m PrevMetric, in PrevMetricInputs, tradeDate string) *MetricPosition {
	poolNote := firstNonEmpty(in.PoolHistoryReason, "四池归档里没有更早的交易日")
	breadthNote := firstNonEmpty(in.BreadthReason, "广度定稿库里没有可比的收盘日")
	pool := func(pools []string, pick func(market.PoolCounts) float64) *MetricPosition {
		return positionOf(m.Value, m.ValueReason, poolHistoryValues(in.PoolHistory, pools, pick), tradeDate, poolNote)
	}
	switch id {
	case "zt_count":
		return pool([]string{"ZT"}, func(c market.PoolCounts) float64 { return float64(c.ZT) })
	case "zb_count":
		return pool([]string{"ZB"}, func(c market.PoolCounts) float64 { return float64(c.ZB) })
	case "dt_count":
		return pool([]string{"DT"}, func(c market.PoolCounts) float64 { return float64(c.DT) })
	case "seal_rate":
		return pool([]string{"ZT", "ZB"}, func(c market.PoolCounts) float64 { return c.SealRate })
	case "max_board":
		return pool([]string{"ZT"}, func(c market.PoolCounts) float64 { return float64(c.MaxBoard) })
	case "up_count", "flat_count", "down_count":
		return positionOf(m.Value, m.ValueReason, storedDaily(id, in), tradeDate, breadthNote)
	case "median_pct":
		return positionOf(m.Value, m.ValueReason, storedDaily(id, in), tradeDate, firstNonEmpty(in.BreadthReason, "广度归档里没有含涨跌中位数的历史收盘日"))
	case "amount_total":
		return positionOf(m.Value, m.ValueReason, storedDaily(id, in), tradeDate, firstNonEmpty(in.AmountHistoryReason, "指数日线库缺少两市成交额"))
	case "sh_index_pct":
		return positionOf(m.Value, m.ValueReason, storedDaily(id, in), tradeDate, firstNonEmpty(in.IndexHistoryReason, "指数日线历史不可用"))
	}
	return &MetricPosition{Basis: positionBasisClose, Reason: "本机没有该指标可比的逐日历史"}
}

// storedDaily 是指标在本地已定稿的逐日序列（含基准日）：分位用它，实时取不到时的当日值 / 昨值也用它。
func storedDaily(id string, in PrevMetricInputs) []datedValue {
	switch id {
	case "up_count":
		return breadthHistoryValues(in.Breadth, func(d *market.BreadthHistoryDay) float64 { return float64(d.Up) })
	case "flat_count":
		return breadthHistoryValues(in.Breadth, func(d *market.BreadthHistoryDay) float64 { return float64(d.Flat) })
	case "down_count":
		return breadthHistoryValues(in.Breadth, func(d *market.BreadthHistoryDay) float64 { return float64(d.Down) })
	case "median_pct":
		return breadthMedianHistoryValues(in.Breadth)
	case "amount_total":
		return in.AmountHistory
	case "sh_index_pct":
		return in.IndexHistory
	}
	return nil
}

// fillFromStoredDays：在线为准——实时取到的值不动；实时取不到（断网、来源不可达）时，
// 用本地已存的定稿序列补当日值与昨收。两者末几位可能不同：本地日线来源只给到万元，分时累计到元。
func fillFromStoredDays(m *PrevMetric, days []datedValue, tradeDate, prevDate string) {
	for _, d := range days {
		switch normalizeHistoryDate(d.Date) {
		case tradeDate:
			if m.Value == nil {
				m.Value, m.ValueReason = floatPtr(d.Value), ""
			}
		case prevDate:
			if m.PrevValue == nil {
				m.PrevValue, m.PrevStatus, m.PrevReason = floatPtr(d.Value), PrevStatusOK, ""
				m.PrevAsOf, m.PrevAt = prevDate, ""
				m.CompareMode = contract.ComparePrevClose
			}
		}
	}
}

// intradaySameTimeTolerance 「同一时刻」最多容许差多少分钟的连续竞价时间：差两格以内（漏采一两次）
// 仍算同刻；更远就不拿来比，免得昨天上午关了软件、今天下午拿 10 点的值冒充同期。
const intradaySameTimeTolerance = 2 * IntradaySampleStep

// IntradaySampleStep 桌面盘中留存（intraday_market_samples）的时间格（分钟）：采集按它分桶，读取按它判断同刻。
const IntradaySampleStep = 5

// SameTimeSample 前一交易日与 at 同一时刻的留存行：取 prevDate 当天不晚于 at 钟点的最后一格，
// 并要求两者相差不超过 intradaySameTimeTolerance 分钟的连续竞价时间。
// at 不在交易时段内（开盘前、收盘后）不做同刻对比，返回 nil 与原因。
func SameTimeSample(dao *gorm.DB, prevDate string, at time.Time) (*models.IntradayMarketSample, string) {
	local := at.In(market.TradingLocation)
	minute := local.Hour()*60 + local.Minute()
	elapsed, inSession := market.ContinuousElapsed(minute)
	if !inSession {
		return nil, "不在交易时段，不做同刻对比"
	}
	if dao == nil {
		return nil, "本机盘中留存库未打开"
	}
	var row models.IntradayMarketSample
	err := dao.Where("trade_date = ? AND minute <= ?", prevDate, minute).Order("minute DESC").Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, fmt.Sprintf("本机没有 %s 盘中留存（盘中留存从启用当天起积累）", prevDate)
	}
	if err != nil {
		return nil, "读取盘中留存失败：" + err.Error()
	}
	prevElapsed, _ := market.ContinuousElapsed(row.Minute)
	if elapsed-prevElapsed > intradaySameTimeTolerance {
		return nil, fmt.Sprintf("%s 的盘中留存只到 %s，与此刻相差太远，不算同期", prevDate, minuteClock(row.Minute))
	}
	return &row, ""
}

// CloseSample 前一交易日收盘那一格的留存（全市场涨跌中位数只有这里有逐日值）。
func CloseSample(dao *gorm.DB, date string) *models.IntradayMarketSample {
	if dao == nil {
		return nil
	}
	var row models.IntradayMarketSample
	if err := dao.Where("trade_date = ? AND minute = ?", date, market.MinuteAfternoonClose).Take(&row).Error; err != nil {
		return nil
	}
	return &row
}

// minuteClock 当天第几分钟 → HH:MM。
func minuteClock(m int) string {
	return fmt.Sprintf("%02d:%02d", m/60, m%60)
}

func copyFloat(v *float64) *float64 {
	if v == nil {
		return nil
	}
	c := *v
	return &c
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

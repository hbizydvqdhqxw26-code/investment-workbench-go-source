package market

// 大盘温度走势：五个指数的当日分时 + 两市成交额今日/昨日累计对比。
// 数据都来自「当日分时」数据集（datasets/minute，见 minute_series.go）；这里只放结果类型与合并算法。
// 两市口径：沪 = 上证指数 1.000001，深 = 深证综指 0.399106（东财指数行情里的成交额即全市场），
// 不含北交所，与同花顺「两市成交额」一致。

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/tidwall/gjson"
)

// TrendPoint 指数分时的一个点。
type TrendPoint struct {
	Time   string   `json:"time"`   // HH:MM
	Price  float64  `json:"price"`  // 指数点位
	Amount *float64 `json:"amount"` // 该分钟成交额（元）；未提供时为 null
}

// IndexTrend 一个指数的当日分时。
type IndexTrend struct {
	Code      string       `json:"code"` // sh000001 …
	Name      string       `json:"name"`
	Date      string       `json:"date"` // 数据所属交易日
	PreClose  float64      `json:"preclose"`
	Price     float64      `json:"price"`
	ChangePct float64      `json:"change_pct"`
	Points    []TrendPoint `json:"points"`
	Provider  string       `json:"provider,omitempty"`

	// 前一交易日同一时刻（FR-06）。分时不足两日时留空，由消费方按 unavailable 处理。
	PrevDate           string   `json:"prev_date,omitempty"`
	PrevAtNow          *float64 `json:"prev_at_now,omitempty"`            // 前一交易日同一分钟的点位
	PrevAtNowTime      string   `json:"prev_at_now_time,omitempty"`       // 匹配到的分钟 HH:MM
	PrevChangePctAtNow *float64 `json:"prev_change_pct_at_now,omitempty"` // 前一交易日同一分钟的涨幅（%）
}

// AmountPoint 截至某分钟的两市累计成交额。
type AmountPoint struct {
	Time string  `json:"time"`
	Cum  float64 `json:"cum"` // 元
}

// AmountTrend 两市成交额今日与上一交易日的累计曲线。
type AmountTrend struct {
	Today      []AmountPoint `json:"today"`
	Prev       []AmountPoint `json:"prev"`
	TodayTotal float64       `json:"today_total"`
	TodaySH    float64       `json:"today_sh"`
	TodaySZ    float64       `json:"today_sz"`
	PrevTotal  float64       `json:"prev_total"`  // 上一交易日全天
	PrevAtNow  float64       `json:"prev_at_now"` // 上一交易日同一分钟累计
	DiffPct    float64       `json:"diff_pct"`    // 今日 vs 昨日同期，百分数
	TodayDate  string        `json:"today_date"`
	PrevDate   string        `json:"prev_date"`
	LastTime        string        `json:"last_time"` // 今日最后一个分钟，收盘后为 15:00
	Provider        string        `json:"provider,omitempty"`
	TodayIncomplete string        `json:"today_incomplete,omitempty"` // 当日成交额缺段或收盘未到尾点时的原因（仅缺前一日时为空）
}

// MarketTrend 大盘温度走势一屏。
type MarketTrend struct {
	FetchedAt string       `json:"fetched_at,omitempty"`
	Indices   []IndexTrend `json:"indices"`
	Amount    AmountTrend  `json:"amount"`
	AsOf      string       `json:"as_of"`
	Provider  string       `json:"provider,omitempty"`
	Error     string       `json:"error,omitempty"`
	Stale     bool         `json:"stale,omitempty"`
	// RetryError 仅包含本轮取数失败；历史覆盖不足保留在 Error 中。
	RetryError string `json:"retry_error"`
}

// 分时来源名（逐只保留在 IndexTrend / AmountTrend / MinuteSpark 的 Provider 里）。
const (
	TrendProviderTencent   = "腾讯"
	TrendProviderEastmoney = "东财"
)

// ErrTrendPreviousIncomplete 前一交易日两市成交额不齐：只影响昨同期对比，不算取数失败、不触发重试。
var ErrTrendPreviousIncomplete = errors.New("前一交易日两市成交额不齐")

type mtMinuteAmount struct {
	time string
	amt  float64
}

func mtMergeAmounts(shDays, szDays map[string][]mtMinuteAmount) (AmountTrend, error) {
	dates := make([]string, 0, len(shDays))
	for date := range shDays {
		dates = append(dates, date)
	}
	sort.Strings(dates)
	if len(dates) == 0 {
		return AmountTrend{}, fmt.Errorf("没有分时数据")
	}

	build := func(date string) ([]AmountPoint, float64, float64, float64, bool) {
		var cum, shSum, szSum float64
		sh, sz := shDays[date], szDays[date]
		common := min(len(sh), len(sz))
		pts := make([]AmountPoint, 0, common)
		wantMod := minuteContinuousAMStart
		// 两边盘中尾点可以不同。共同区间里任何一边缺分钟时，后续累计都没有完整依据。
		for i, x := range sh[:common] {
			mod, ok := minuteOfClock(x.time)
			if !ok || mod != wantMod || sz[i].time != x.time || math.IsNaN(x.amt) || math.IsNaN(sz[i].amt) {
				break
			}
			z := sz[i].amt
			cum += x.amt + z
			shSum += x.amt
			szSum += z
			pts = append(pts, AmountPoint{Time: x.time, Cum: cum})
			if mod == minuteMorningClose {
				wantMod = minuteAfternoonOpen + 1
			} else {
				wantMod = mod + 1
			}
		}
		return pts, cum, shSum, szSum, len(pts) > 0 && len(pts) == common
	}

	todayDate := dates[len(dates)-1]
	today, total, shSum, szSum, completeToday := build(todayDate)
	if len(today) == 0 {
		return AmountTrend{}, fmt.Errorf("两市 %s 没有可匹配的成交额分钟", todayDate)
	}
	out := AmountTrend{Today: today, TodayTotal: total, TodaySH: shSum, TodaySZ: szSum, TodayDate: todayDate}
	out.LastTime = today[len(today)-1].Time
	if len(dates) >= 2 {
		prevDate := dates[len(dates)-2]
		prev, prevTotal, _, _, completePrev := build(prevDate)
		if completePrev && mtAtMarketClose(prev[len(prev)-1].Time) {
			out.PrevDate, out.Prev, out.PrevTotal = prevDate, prev, prevTotal
			out.PrevAtNow = PrevAmountAt(out.Prev, out.LastTime)
			if out.PrevAtNow > 0 && out.TodayTotal > 0 {
				out.DiffPct = (out.TodayTotal/out.PrevAtNow - 1) * 100
			}
		}
	}
	if !completeToday {
		out.TodayIncomplete = fmt.Sprintf("两市 %s 成交额分钟不齐，累计截至 %s", todayDate, out.LastTime)
		return out, errors.New(out.TodayIncomplete)
	}
	if out.PrevDate == "" {
		return out, ErrTrendPreviousIncomplete
	}
	return out, nil
}

// TwoMarketAmounts 两市成交额 = 上证 sh000001 + 深证综指 sz399106 的当日分时累计，就是大盘温度用的那份；
// 概览与 MCP 都从这里取（同一时点、同一来源）。当日没有分时或当日分时不完整就不给数，不拿顶栏报价（深证成指）或截断金额凑。
func TwoMarketAmounts(a AmountTrend) (sh, sz, total *float64, asOf string) {
	if len(a.Today) == 0 || a.TodayDate == "" || a.LastTime == "" || a.TodayIncomplete != "" {
		return nil, nil, nil, ""
	}
	s, z, t := a.TodaySH, a.TodaySZ, a.TodayTotal
	return &s, &z, &t, a.TodayDate + " " + a.LastTime + ":00"
}

// mtPrevAt 昨日到同一分钟为止的累计；没有这一分钟就取不晚于它的最后一点。
func PrevAmountAt(prev []AmountPoint, hhmm string) float64 {
	var v float64
	for _, p := range prev {
		if p.Time > hhmm {
			break
		}
		v = p.Cum
	}
	return v
}

func mtFetchRawCtx(ctx context.Context, secid string, ndays int, fields2 string) ([]byte, error) {
	hosts := []string{"https://push2his.eastmoney.com", "https://push2delay.eastmoney.com"}
	startIdx := int(Trends2HostIndex.Load())
	var body []byte
	var err error
	var partialBody []byte
	partialDays := 0
	for i := 0; i < len(hosts); i++ {
		if ctx.Err() != nil {
			err = ctx.Err()
			break
		}
		hostIdx := (startIdx + i) % len(hosts)
		u := fmt.Sprintf("%s/api/qt/stock/trends2/get?secid=%s&ndays=%d&iscr=0"+
			"&fields1=f1,f2,f3,f4,f5,f6,f7,f8&fields2=%s",
			hosts[hostIdx], secid, ndays, fields2)
		attemptCtx, cancel := mtHostAttemptCtx(ctx, len(hosts)-i)
		body, err = marketJSONGet(attemptCtx, u, omRef)
		cancel()
		if err != nil {
			continue
		}
		rows, _, perr := mtParseTrends(body)
		if perr != nil {
			err = perr
			continue
		}
		// push2delay 对 ndays=2 只回当日一根（实测 121 行），不能当成功；
		// 先留住这份降级数据，继续换域要完整多日，拿不到再用它。
		if ndays > 1 && mtTrendDays(rows) < ndays {
			if days := mtTrendDays(rows); days > partialDays {
				partialBody, partialDays = body, days
			}
			err = fmt.Errorf("只返回 %d 个交易日", mtTrendDays(rows))
			continue
		}
		Trends2HostIndex.Store(int32(hostIdx))
		return body, nil
	}
	if partialBody != nil {
		return partialBody, nil
	}
	return nil, err
}

// mtHostAttemptCtx 在剩余预算内给当前东财域分摊超时，避免首个域挂满整轮单源超时把备域饿死。
func mtHostAttemptCtx(ctx context.Context, remainingHosts int) (context.Context, context.CancelFunc) {
	if deadline, ok := ctx.Deadline(); ok {
		if remainingHosts > 1 {
			if rem := time.Until(deadline); rem > 0 {
				return context.WithTimeout(ctx, rem/time.Duration(remainingHosts))
			}
		}
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, marketRequestTimeout)
}

// mtParseTrends 解析 trends2 回包；没有分时数据按失败处理，不返回空数组冒充成功。
func mtParseTrends(body []byte) ([][]string, float64, error) {
	data := gjson.GetBytes(body, "data")
	trends := data.Get("trends")
	if !trends.IsArray() || len(trends.Array()) == 0 {
		return nil, 0, fmt.Errorf("返回没有分时数据")
	}
	arr := trends.Array()
	rows := make([][]string, 0, len(arr))
	for _, v := range arr {
		rows = append(rows, strings.Split(v.String(), ","))
	}
	return rows, data.Get("preClose").Float(), nil
}

// mtTrendDays 分时行覆盖的交易日数（行首是 "YYYY-MM-DD HH:MM"）。
func mtTrendDays(rows [][]string) int {
	days := make(map[string]struct{}, 2)
	for _, r := range rows {
		if len(r) == 0 {
			continue
		}
		if d := mtDate(r[0]); d != "" {
			days[d] = struct{}{}
		}
	}
	return len(days)
}

// "2026-11-05 09:30" → "2026-11-05" / "09:30"
func mtDate(s string) string {
	if len(s) >= 10 {
		return s[:10]
	}
	return ""
}

func mtHHMM(s string) string {
	if len(s) >= 16 {
		return s[11:16]
	}
	return ""
}

func mtAtMarketClose(clock string) bool {
	t, err := time.Parse("15:04", clock)
	return err == nil && t.Hour()*60+t.Minute() == MinuteAfternoonClose
}

func mtFloat(s string) float64 {
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil {
		return 0
	}
	return v
}

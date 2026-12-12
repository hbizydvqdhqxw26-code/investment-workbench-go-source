package market

import (
	"context"
	"fmt"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"math"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/tidwall/gjson"
)

// 当日分时（指数、个股同一种数据）：每分钟的价格、该分钟成交量（手）与成交额（元），最多取近几个交易日。
// 这里只按指定来源取一次、解析成同一结构；先用哪个来源由 datasets/minute 的解析器决定。
// 大盘温度的指数曲线、两市成交额、自选小分时都由它算出（IndexTrendFrom / TwoMarketAmountTrend / SparkFrom）。

// 两市成交额用的两只指数（上证 + 深证综指；深证综指不在顶栏五个指数里）。
const (
	ShanghaiCode          = "sh000001"
	ShenzhenCompositeCode = "sz399106"
)

// IndexName 指数中文名，没有登记就返回代码。
func IndexName(code string) string {
	if name := msIndexNames[code]; name != "" {
		return name
	}
	return code
}

// IsSparkCode 小分时只接受 sh / sz / bj 加 6 位数字。
func IsSparkCode(code string) bool {
	normalized, ok := contract.NormalizeCode(code)
	return ok && len(normalized) == 8 && normalized == code
}

const tencentMarketDayURL = "https://web.ifzq.gtimg.cn/appstock/app/day/query" // 技能 tencent 分时（近 5 日）

// MinuteRow 一分钟。Volume / Amount 没给就是 nil，不补 0。
type MinuteRow struct {
	Date   string   `json:"date"` // YYYY-MM-DD
	Time   string   `json:"time"` // HH:MM
	Price  float64  `json:"price"`
	Volume *float64 `json:"volume,omitempty"`
	Amount *float64 `json:"amount,omitempty"`
}

// MinuteSeries 一只证券近几个交易日的分时，按时间升序；PreClose 是最新一日的昨收。
type MinuteSeries struct {
	Code     string      `json:"code"`
	PreClose float64     `json:"pre_close"`
	Rows     []MinuteRow `json:"rows"`
}

// Days 升序列出分时覆盖的交易日。
func (s MinuteSeries) Days() []string {
	var days []string
	for _, r := range s.Rows {
		if len(days) == 0 || days[len(days)-1] != r.Date {
			days = append(days, r.Date)
		}
	}
	return days
}

// LatestDay 最新一个交易日，没有分时为空。
func (s MinuteSeries) LatestDay() string {
	if len(s.Rows) == 0 {
		return ""
	}
	return s.Rows[len(s.Rows)-1].Date
}

// DayRows 返回指定交易日的分时行（按原顺序）。
func (s MinuteSeries) DayRows(date string) []MinuteRow { return s.day(date) }

func (s MinuteSeries) day(date string) []MinuteRow {
	var out []MinuteRow
	for _, r := range s.Rows {
		if r.Date == date {
			out = append(out, r)
		}
	}
	return out
}

func minuteOfClock(clock string) (int, bool) {
	if len(clock) != 5 || clock[2] != ':' {
		return 0, false
	}
	h, err1 := strconv.Atoi(clock[:2])
	m, err2 := strconv.Atoi(clock[3:])
	if err1 != nil || err2 != nil || h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, false
	}
	return h*60 + m, true
}

func isRegularTradingMinute(mod int) bool {
	return (mod >= minuteContinuousAMStart && mod <= minuteMorningClose) ||
		(mod > minuteAfternoonOpen && mod <= MinuteAfternoonClose)
}

// MinuteDayComplete 检查单日分时在连续竞价网格内是否完整无缺段：
//   - 上午连续竞价到上午收盘、下午连续竞价首分钟到下午收盘构成 241 个常规交易分钟；
//   - 允许腾讯附带的午间开盘标记分钟（零成交额）与上交所盘后固定价格时段（晚于收盘分钟），不把它们算成缺段；
//   - requireClose=true 时（收盘定稿日）要求常规段走到收盘分钟；
//   - requireAmount=true 时（两市成交额指数）要求每个常规分钟都带有效成交额。
func MinuteDayComplete(rows []MinuteRow, requireClose, requireAmount bool) (bool, string) {
	return MinuteDayCompleteWithStart(rows, false, requireClose, requireAmount)
}

// MinuteDayCompleteWithStart 同 MinuteDayComplete，allowNextStart=true 时允许 1 分钟 K 线源
// 以连续竞价后一分钟（首根 K 线收盘时刻，240 根）作为当日网格起点，仍严格检查中途缺段与收盘尾点。
func MinuteDayCompleteWithStart(rows []MinuteRow, allowNextStart, requireClose, requireAmount bool) (bool, string) {
	present := make(map[int]MinuteRow, len(rows))
	lastReg := -1
	for _, r := range rows {
		mod, ok := minuteOfClock(r.Time)
		if !ok || !isRegularTradingMinute(mod) {
			continue
		}
		if r.Price <= 0 {
			return false, fmt.Sprintf("%s 分钟价格无效", r.Time)
		}
		if requireAmount && (r.Amount == nil || math.IsNaN(*r.Amount) || math.IsInf(*r.Amount, 0)) {
			return false, fmt.Sprintf("%s 分钟缺少成交额", r.Time)
		}
		present[mod] = r
		if mod > lastReg {
			lastReg = mod
		}
	}
	if lastReg < 0 {
		return false, "没有连续竞价分钟"
	}
	if requireClose && lastReg < MinuteAfternoonClose {
		return false, fmt.Sprintf("分时仅截至 %02d:%02d，未到收盘", lastReg/60, lastReg%60)
	}
	startMod := minuteContinuousAMStart
	if allowNextStart {
		if _, hasOpen := present[minuteContinuousAMStart]; !hasOpen {
			if _, hasNext := present[minuteContinuousAMStart+1]; hasNext {
				startMod = minuteContinuousAMStart + 1
			}
		}
	}
	for mod := startMod; mod <= lastReg; mod++ {
		if mod > minuteMorningClose && mod <= minuteAfternoonOpen {
			continue
		}
		if _, ok := present[mod]; !ok {
			return false, fmt.Sprintf("分时缺少 %02d:%02d 分钟", mod/60, mod%60)
		}
	}
	return true, ""
}

// MinuteSecid 东财 secid：沪市 1.，深市与北交所 0.。
func MinuteSecid(code string) (string, bool) {
	if len(code) != 8 {
		return "", false
	}
	secid := contract.EastmoneySecID(code)
	return secid, secid != ""
}

// FetchEastmoneyMinutes 东财 trends2：f51 时间、f53 价格、f56 该分钟量（手）、f57 该分钟额（元）。
// 原始返回经 recordedFetch 取，缓存键只含证券、日数与字段（不含易变时间戳与主机名），便于收盘后离线重算。
func FetchEastmoneyMinutes(ctx context.Context, code string, days int) (MinuteSeries, error) {
	secid, ok := MinuteSecid(code)
	if !ok {
		return MinuteSeries{}, fmt.Errorf("无法识别市场代码 %s", code)
	}
	const fields2 = "f51,f53,f56,f57"
	rawKey := fmt.Sprintf("%s|ndays=%d|fields=%s", secid, days, fields2)
	body, err := recordedFetch(ctx, "minute.eastmoney", rawKey, func(ctx context.Context) ([]byte, error) {
		return mtFetchRawCtx(ctx, secid, days, fields2)
	})
	if err != nil {
		return MinuteSeries{}, err
	}
	rows, pre, err := mtParseTrends(body)
	if err != nil {
		return MinuteSeries{}, err
	}
	out := MinuteSeries{Code: code, PreClose: pre}
	for _, r := range rows {
		if len(r) < 2 {
			continue
		}
		date, clock, price := mtDate(r[0]), mtHHMM(r[0]), mtFloat(r[1])
		if date == "" || clock == "" || price <= 0 {
			continue
		}
		row := MinuteRow{Date: date, Time: clock, Price: price}
		if len(r) > 2 {
			row.Volume = minuteNumber(r[2])
		}
		if len(r) > 3 {
			row.Amount = minuteNumber(r[3])
		}
		out.Rows = append(out.Rows, row)
	}
	if len(out.Rows) == 0 {
		return MinuteSeries{}, fmt.Errorf("东财没有返回 %s 分时数据", code)
	}
	return out, nil
}

// FetchTencentMinutes 腾讯 day/query：日内行是「HHMM 点位 累计手数 [累计成交额元]」，按相邻两分钟相减得到该分钟量额。
// 原始返回经 recordedFetch 取，缓存键为证券代码；调用方已给 deadline 时沿用外层预算。
func FetchTencentMinutes(ctx context.Context, code string, days int) (MinuteSeries, error) {
	body, err := recordedFetch(ctx, "minute.tencent", code, func(ctx context.Context) ([]byte, error) {
		if _, hasDeadline := ctx.Deadline(); !hasDeadline {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, marketRequestTimeout)
			defer cancel()
		}
		return marketJSONGet(ctx, tencentMarketDayURL+"?"+url.Values{"code": {code}}.Encode(), "https://gu.qq.com")
	})
	if err != nil {
		return MinuteSeries{}, err
	}
	if c := gjson.GetBytes(body, "code"); c.Type != gjson.Number || c.Int() != 0 {
		return MinuteSeries{}, fmt.Errorf("腾讯分时接口返回 code=%s", c.Raw)
	}
	return parseTencentMinutes(gjson.GetBytes(body, "data."+code), code, days)
}

func parseTencentMinutes(stock gjson.Result, code string, days int) (MinuteSeries, error) {
	data := stock.Get("data").Array()
	sort.SliceStable(data, func(i, j int) bool { return data[i].Get("date").String() > data[j].Get("date").String() })
	out := MinuteSeries{Code: code}
	used, lastDay := 0, ""
	for _, d := range data {
		day, err := time.Parse("20060102", d.Get("date").String())
		if err != nil {
			continue
		}
		date := day.Format(time.DateOnly)
		if date == lastDay {
			continue
		}
		lastDay = date
		var cumVolume, cumAmount float64
		start, lastMinute := len(out.Rows), -1
		lastVolumeKnown, lastAmountKnown := true, true // 每日累计从零开始
		for _, point := range d.Get("data").Array() {
			fields := strings.Fields(point.String())
			if len(fields) < 2 || len(fields[0]) != 4 {
				continue
			}
			clock := fields[0][:2] + ":" + fields[0][2:]
			mod, ok := minuteOfClock(clock)
			if !ok || mod <= lastMinute {
				continue
			}
			row := MinuteRow{Date: date, Time: clock, Price: mtFloat(fields[1])}
			adjacent := lastMinute < 0 || mod == lastMinute+1 ||
				(lastMinute == minuteMorningClose && (mod == minuteAfternoonOpen || mod == minuteAfternoonOpen+1))
			// 跨过缺段或无效累计时仍保留价格，但累计差不能归给单个分钟。
			volumeKnown, amountKnown := false, false
			if len(fields) >= 3 {
				if v := minuteNumber(fields[2]); v != nil && *v >= cumVolume {
					if adjacent && lastVolumeKnown {
						delta := *v - cumVolume
						if strings.HasPrefix(code, "sh688") || strings.HasPrefix(code, "sh689") {
							delta /= 100 // 腾讯科创板累计量为股，MinuteRow 使用手。
						}
						row.Volume = &delta
					}
					cumVolume, volumeKnown = *v, true
				}
			}
			if len(fields) >= 4 {
				if v := minuteNumber(fields[3]); v != nil && *v >= cumAmount {
					if adjacent && lastAmountKnown {
						delta := math.Round((*v-cumAmount)*100) / 100
						row.Amount = &delta
					}
					cumAmount, amountKnown = *v, true
				}
			}
			out.Rows = append(out.Rows, row)
			lastMinute, lastVolumeKnown, lastAmountKnown = mod, volumeKnown, amountKnown
		}
		if len(out.Rows) > start {
			if used++; used == days {
				break
			}
		}
	}
	if len(out.Rows) == 0 {
		return MinuteSeries{}, fmt.Errorf("腾讯没有返回 %s 分时数据", code)
	}
	sort.SliceStable(out.Rows, func(i, j int) bool {
		a, b := out.Rows[i], out.Rows[j]
		return a.Date < b.Date || a.Date == b.Date && a.Time < b.Time
	})
	latest := out.LatestDay()
	quote := stock.Get("qt." + code)
	if q := quote.Get("30").String(); len(q) >= 8 && q[:8] == strings.ReplaceAll(latest, "-", "") {
		if pre := quote.Get("4").Float(); pre > 0 {
			out.PreClose = pre
			return out, nil
		}
	}
	// 腾讯行情里没有对应日的昨收时，用前一日的收盘分钟。
	for i := len(out.Rows) - 1; i >= 0; i-- {
		if r := out.Rows[i]; r.Date < latest {
			if mtAtMarketClose(r.Time) {
				out.PreClose = r.Price
			}
			break
		}
	}
	return out, nil
}

func minuteNumber(s string) *float64 {
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return nil
	}
	return &v
}

// MinuteDayClosePrice 返回单日分时在下午收盘分钟的价格。没有到达收盘分钟或价格无效时返回 false，
// 避免把未到收盘的半截尾点误当收盘价算错昨同期涨幅。
func MinuteDayClosePrice(rows []MinuteRow) (float64, bool) {
	for i := len(rows) - 1; i >= 0; i-- {
		if mtAtMarketClose(rows[i].Time) && rows[i].Price > 0 {
			return rows[i].Price, true
		}
	}
	return 0, false
}

// IndexTrendFrom 一个指数的大盘温度曲线：最新一日分时；前一日同一分钟的点位；
// 再前一日收盘作前一日的昨收，还原前一日同一时刻的涨幅（分时不足三日或再前一日缺收盘分钟时留空）。
func IndexTrendFrom(s MinuteSeries, provider string) (IndexTrend, error) {
	days := s.Days()
	if len(days) == 0 {
		return IndexTrend{}, fmt.Errorf("没有分时数据")
	}
	today := days[len(days)-1]
	it := IndexTrend{Code: s.Code, Name: msIndexNames[s.Code], Date: today, PreClose: s.PreClose, Provider: provider}
	for _, r := range s.day(today) {
		it.Points = append(it.Points, TrendPoint{Time: r.Time, Price: r.Price, Amount: r.Amount})
	}
	last := it.Points[len(it.Points)-1]
	it.Price = last.Price
	if s.PreClose > 0 {
		it.ChangePct = (last.Price/s.PreClose - 1) * 100
	}
	if len(days) >= 2 {
		it.PrevDate = days[len(days)-2]
		for _, p := range s.day(it.PrevDate) {
			if p.Time > last.Time {
				break
			}
			v := p.Price
			it.PrevAtNow, it.PrevAtNowTime = &v, p.Time
		}
		if it.PrevAtNow != nil && len(days) >= 3 {
			if closePrice, ok := MinuteDayClosePrice(s.day(days[len(days)-3])); ok {
				pct := (*it.PrevAtNow/closePrice - 1) * 100
				it.PrevChangePctAtNow = &pct
			}
		}
	}
	return it, nil
}

// TwoMarketAmountTrend 两市成交额 = 上证 sh000001 + 深证综指 sz399106：同一交易日、同一分钟才累加（mtMergeAmounts）。
func TwoMarketAmountTrend(sh, sz MinuteSeries, provider string) (AmountTrend, error) {
	out, err := mtMergeAmounts(minuteAmounts(sh), minuteAmounts(sz))
	if len(out.Today) > 0 {
		out.Provider = provider
	}
	return out, err
}

func minuteAmounts(s MinuteSeries) map[string][]mtMinuteAmount {
	out := map[string][]mtMinuteAmount{}
	for _, r := range s.Rows {
		// 午间零额占位和常规收盘之后的点留在原分时，不参与两市连续竞价口径对齐。
		if mod, ok := minuteOfClock(r.Time); ok && (mod > MinuteAfternoonClose ||
			(mod == minuteAfternoonOpen && r.Amount != nil && *r.Amount == 0)) {
			continue
		}
		amount := math.NaN()
		if r.Amount != nil {
			amount = *r.Amount
		}
		out[r.Date] = append(out[r.Date], mtMinuteAmount{time: r.Time, amt: amount})
	}
	return out
}

// SparkFrom 自选小分时：最新一日每分钟的价格与该分钟成交量；价格无效记 null。
func SparkFrom(s MinuteSeries, provider string) (MinuteSpark, error) {
	if s.PreClose <= 0 {
		return MinuteSpark{}, fmt.Errorf("分时缺少有效昨收")
	}
	out := MinuteSpark{Code: s.Code, Date: s.LatestDay(), PreClose: s.PreClose, Provider: provider}
	valid := false
	for _, r := range s.day(out.Date) {
		if !minuteClock.MatchString(r.Time) {
			continue
		}
		var price *float64
		if r.Price > 0 {
			p := r.Price
			price, valid = &p, true
		}
		out.Points = append(out.Points, MinutePoint{Time: r.Time, Price: price, Volume: r.Volume})
	}
	if !valid {
		return MinuteSpark{}, fmt.Errorf("分时没有有效价格")
	}
	return out, nil
}

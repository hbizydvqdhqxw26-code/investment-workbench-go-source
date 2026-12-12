package data

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/pools"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/tidwall/gjson"
	"golang.org/x/sync/singleflight"
)

// 在线指标：自选表 p1/p2 列的数据源。四池复用共享数据集与它的定稿库，
// 其余字段走公开接口。取不到就是 nil（前端显示"—"）。
//
// 来源与回查窗口（2026-11-05 实测）：
//   - 东财 push2 ulist.np：批量行情 + 换手/市值/PE/PB + 主力资金，一次请求覆盖全部代码
//   - 共享四池：涨停、炸板、跌停、昨涨停及涨停原因、板型
//   - 东财 push2his kline（日线，前复权）：每只股票一次请求，用于 5/10/20 日区间
//   - 东财 datacenter 龙虎榜：按日期可回溯多年，一次请求批量查多只股票

const (
	omUA          = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/125.0.0.0 Safari/537.36"
	omRef         = "https://quote.eastmoney.com/"
	omKlineTTL    = 10 * time.Minute
	omKlineMaxAge = 70               // 日线取 70 根，够算 60 日高点与 20 日均线
	omBoardsTTL   = 30 * time.Minute // 板块归属变化很慢，半小时一次就够
)

// OnlineMetrics 一只股票的在线字段。指针类型是刻意的：nil = 确实取不到，
// 与"取到 0"必须能区分（表头硬规矩）。
type OnlineMetrics struct {
	Code string `json:"code"`

	// 行情派生（东财批量）
	TurnoverRate *float64 `json:"turnover_rate,omitempty"`
	TotalMV      *float64 `json:"total_mv,omitempty"`
	FloatMV      *float64 `json:"float_mv,omitempty"`
	PE           *float64 `json:"pe_ttm,omitempty"`
	PB           *float64 `json:"pb,omitempty"`

	// 基础（东财批量 + 板块归属）
	ListDate    string   `json:"list_date,omitempty"`    // 上市日期 YYYYMMDD（东财 f26）
	ListDays    *int     `json:"list_days,omitempty"`    // 上市天数（自然日）
	IsST        *bool    `json:"is_st,omitempty"`        // 名称带 ST/*ST
	Board       *string  `json:"board,omitempty"`        // 主板/创业板/科创板/北交所
	AvgPrice    *float64 `json:"avg_price,omitempty"`    // 均价 = 成交额 ÷（成交量×100）
	TotalShares *float64 `json:"total_shares,omitempty"` // 总股本（股）= 总市值 ÷ 现价
	FloatShares *float64 `json:"float_shares,omitempty"` // 流通股本（股）
	Concept     string   `json:"concept,omitempty"`      // 概念（东财 slist，按板块涨幅取前几个）
	Industry    string   `json:"industry,omitempty"`     // 行业（东财二级行业，与行业板块面板同表）

	// 主力资金（东财批量，元）
	MainNet      *float64 `json:"main_net,omitempty"`
	MainNetPct   *float64 `json:"main_net_pct,omitempty"`
	BigNet       *float64 `json:"big_net,omitempty"`
	MainNetRatio *float64 `json:"main_net_ratio,omitempty"`
	Main3        *float64 `json:"main_3,omitempty"`    // 3 日主力净额（f267）
	Main5        *float64 `json:"main_5,omitempty"`    // 5 日主力净额（f164）
	Main10       *float64 `json:"main_10,omitempty"`   // 10 日主力净额（f174）
	SmallNet     *float64 `json:"small_net,omitempty"` // 小单净额（f84）

	// 涨停与情绪
	ZTYesterday *bool    `json:"zt_yesterday,omitempty"`
	BoardCount  *int     `json:"board_count,omitempty"`
	PrevBoard   *int     `json:"prev_board,omitempty"`
	SealFund    *float64 `json:"seal_fund,omitempty"`
	SealRatio   *float64 `json:"seal_ratio,omitempty"`
	SealFloat   *float64 `json:"seal_float_ratio,omitempty"`
	SealFirst   *string  `json:"seal_first,omitempty"`
	SealLast    *string  `json:"seal_last,omitempty"`
	SealBreaks  *int     `json:"seal_breaks,omitempty"`
	Yizi        *bool    `json:"yizi,omitempty"`
	BoardType   *string  `json:"board_type,omitempty"`
	LimitReason *string  `json:"limit_reason,omitempty"`
	Damian      *bool    `json:"damian,omitempty"`

	// 龙虎榜（近 20 个交易日）
	ZT20 *int `json:"zt_20,omitempty"`
	ZB20 *int `json:"zb_20,omitempty"`

	Lhb20   *int     `json:"lhb_20,omitempty"`
	LhbLast *string  `json:"lhb_last,omitempty"`
	LhbNet  *float64 `json:"lhb_net,omitempty"`

	// 区间与波动（日线，前复权）
	Pct5       *float64 `json:"pct_5,omitempty"`
	Pct10      *float64 `json:"pct_10,omitempty"`
	Pct20      *float64 `json:"pct_20,omitempty"`
	Max20      *float64 `json:"max_20,omitempty"`
	Amp5       *float64 `json:"amp_5,omitempty"`
	Dist20High *float64 `json:"dist_20h,omitempty"`
	Dist60High *float64 `json:"dist_60h,omitempty"`
	MATrend    *string  `json:"ma_trend,omitempty"`
	VolRatio5  *float64 `json:"vol_ratio_5,omitempty"`
	Turnover5  *float64 `json:"turnover_5,omitempty"`
	Vol20      *float64 `json:"vol_20,omitempty"`
	UpDays     *int     `json:"up_days,omitempty"`
	DownDays   *int     `json:"down_days,omitempty"`

	// 数据时点：日线截至哪一天、资金流是哪天的快照
	DailyAsOf string `json:"daily_as_of,omitempty"`
	FlowAsOf  string `json:"flow_as_of,omitempty"`

	amount float64 // 当日成交额，只在进程内用来算封成比，不导出
}

// OnlineMetricsApi 在线指标聚合。不持有数据库，进程内只做短期缓存，避免同一批代码反复请求。
type OnlineMetricsApi struct {
	mu        sync.RWMutex
	klines    map[string]omCachedKline
	boards    map[string]omCachedBoards
	indSet    map[string]bool // 东财行业板块 BK 码（一级 ∪ 二级），用来把 slist 结果分成行业/概念
	indSecond map[string]bool // 其中二级行业（与行业板块面板同一张表），行业列优先显示它
	indAt     time.Time
	resAt     time.Time
	res       []OnlineMetrics
	resKey    string
	flight    singleflight.Group
}

type omCachedBoards struct {
	at       time.Time
	concept  string
	industry string
}

type omCachedKline struct {
	at   time.Time
	rows []omKlineRow
	name string
}

type omKlineRow struct {
	Date     string
	Open     float64
	Close    float64
	High     float64
	Low      float64
	Volume   float64
	Amount   float64
	Pct      float64
	Change   float64 // 涨跌额，用来还原昨收：preClose = close - change
	Turnover float64
}

func NewOnlineMetricsApi() *OnlineMetricsApi {
	return &OnlineMetricsApi{klines: make(map[string]omCachedKline), boards: make(map[string]omCachedBoards)}
}

var sharedOnlineMetrics = NewOnlineMetricsApi()

// GetWatchMetrics 批量取自选表在线字段。任一来源失败只影响对应字段，不影响其它来源。
func GetWatchMetrics(codes []string) []OnlineMetrics {
	return sharedOnlineMetrics.GetWatchMetrics(codes)
}

func (o *OnlineMetricsApi) GetWatchMetrics(codes []string) []OnlineMetrics {
	clean := make([]string, 0, len(codes))
	seen := make(map[string]bool, len(codes))
	for _, raw := range codes {
		quote, ok := contract.NormalizeCode(raw)
		if !ok {
			continue
		}
		code := contract.BareCode(quote)
		if !seen[code] {
			seen[code] = true
			clean = append(clean, code)
		}
	}
	if len(clean) == 0 {
		return []OnlineMetrics{}
	}
	// 同一批代码合并并发请求（singleflight），盘后定稿期 10 分钟复用，盘中 15 秒复用。
	key := strings.Join(clean, ",")
	ttl := 15 * time.Second
	if TradingPhaseAt(time.Now()) == PhaseClosed {
		ttl = 10 * time.Minute
	}
	o.mu.RLock()
	if o.resKey == key && time.Since(o.resAt) < ttl && o.res != nil {
		cached := o.res
		o.mu.RUnlock()
		return cached
	}
	o.mu.RUnlock()

	val, _, _ := o.flight.Do(key, func() (any, error) {
		o.mu.RLock()
		if o.resKey == key && time.Since(o.resAt) < ttl && o.res != nil {
			cached := o.res
			o.mu.RUnlock()
			return cached, nil
		}
		o.mu.RUnlock()

		byCode := make(map[string]*OnlineMetrics, len(clean))
		for _, c := range clean {
			byCode[c] = &OnlineMetrics{Code: c}
		}
		clock := resolve.SystemClock()
		tradeDate, _ := clock.LatestDay()
		since := ""
		if dates, _ := clock.TradingDaysBack(tradeDate, 20); len(dates) == 20 {
			since = dates[len(dates)-1]
		}

		o.fillBatchQuote(byCode, clean)
		o.fillPools(byCode, tradeDate)
		o.fillLhb(byCode, clean, since)
		o.fillKline(byCode, clean, since)
		o.fillBoards(byCode, clean)

		out := make([]OnlineMetrics, 0, len(clean))
		for _, c := range clean {
			// 封成比、封单占流通比由已有字段直接算，不额外请求
			m := byCode[c]
			if m.SealFund != nil && m.amount > 0 {
				v := *m.SealFund / m.amount * 100
				m.SealRatio = &v
			}
			if m.SealFund != nil && m.FloatMV != nil && *m.FloatMV > 0 {
				v := *m.SealFund / *m.FloatMV * 100
				m.SealFloat = &v
			}
			out = append(out, *m)
		}
		o.mu.Lock()
		o.resKey, o.res, o.resAt = key, out, time.Now()
		o.mu.Unlock()
		return out, nil
	})
	return val.([]OnlineMetrics)
}

// 东财 push2 估值字段号：f9 = 动态市盈率，f23 = 市净率（同一版本数据）。
// 个股（本文件）与板块成分（bk_constituents_api.go）共用这一对常量：
// 请求字段列表取 eastmoneyMetricFields，解读取 market.EastmoneyMetricPair，不各写一份（C10）。
const eastmoneyMetricFields = market.EastmoneyMetricFields

// fillBatchQuote 东财批量：换手、市值、PE/PB、主力资金。一次请求覆盖全部代码。
func (o *OnlineMetricsApi) fillBatchQuote(byCode map[string]*OnlineMetrics, codes []string) {
	for start := 0; start < len(codes); start += omBatchMax {
		end := start + omBatchMax
		if end > len(codes) {
			end = len(codes)
		}
		o.fillBatchQuoteChunk(byCode, codes[start:end])
	}
}

// omBatchMax ulist.np 单次请求的代码数。实测 450 只还能过，1500 只整批返回空
// （URL 长度/服务端上限），按 400 分片留余量。
const omBatchMax = 400

func (o *OnlineMetricsApi) fillBatchQuoteChunk(byCode map[string]*OnlineMetrics, codes []string) {
	secids := make([]string, 0, len(codes))
	for _, c := range codes {
		secids = append(secids, contract.EastmoneySecID(c))
	}
	url := "https://push2.eastmoney.com/api/qt/ulist.np/get?fltt=2&invt=2" +
		"&fields=f12,f14,f2,f5,f6,f8," + market.EastmoneyFieldPETTM + "," + market.EastmoneyFieldPB + ",f20,f21,f26,f62,f66,f72,f78,f84,f164,f174,f184,f267" +
		"&secids=" + strings.Join(secids, ",")
	body, err := onlineGet(url)
	if err != nil {
		return
	}
	now := time.Now().In(market.TradingLocation)
	stamp := now.Format("15:04")
	gjson.GetBytes(body, "data.diff").ForEach(func(_, v gjson.Result) bool {
		code := v.Get("f12").String()
		m := byCode[code]
		if m == nil {
			return true
		}
		m.TurnoverRate = omFptr(v.Get("f8"))
		m.TotalMV = omFptr(v.Get("f20"))
		m.FloatMV = omFptr(v.Get("f21"))
		m.PE, m.PB = omFptr(v.Get(market.EastmoneyFieldPETTM)), omFptr(v.Get(market.EastmoneyFieldPB))
		m.MainNet = omFptr(v.Get("f62"))
		m.MainNetPct = omFptr(v.Get("f184"))
		m.BigNet = omFptr(v.Get("f72"))
		m.Main3 = omFptr(v.Get("f267"))
		m.Main5 = omFptr(v.Get("f164"))
		m.Main10 = omFptr(v.Get("f174"))
		m.SmallNet = omFptr(v.Get("f84"))

		// 名称带 ST 即风险警示股（*ST 也算）
		name := v.Get("f14").String()
		if name != "" {
			isST := strings.Contains(strings.ToUpper(name), "ST")
			m.IsST = &isST
		}
		// 股本由市值÷现价得到，不再单独请求
		price := omFptr(v.Get("f2"))
		if price != nil && *price > 0 {
			if m.TotalMV != nil {
				sh := *m.TotalMV / *price
				m.TotalShares = &sh
			}
			if m.FloatMV != nil {
				sh := *m.FloatMV / *price
				m.FloatShares = &sh
			}
		}
		// 均价 = 成交额 ÷（成交量 手 × 100），成交量为 0 时不写
		if amount, vol := omFptr(v.Get("f6")), omFptr(v.Get("f5")); amount != nil && vol != nil && *vol > 0 {
			avg := *amount / (*vol * 100)
			m.AvgPrice = &avg
		}
		// 上市日期与天数：f26 是 YYYYMMDD 整数
		if ld := v.Get("f26"); ld.Exists() && ld.Int() > 19000101 {
			raw := strconv.FormatInt(ld.Int(), 10)
			if t, err := time.ParseInLocation("20060102", raw, market.TradingLocation); err == nil {
				m.ListDate = t.Format("2006-01-02")
				days := int(now.Sub(t).Hours() / 24)
				m.ListDays = &days
			}
		}
		if board := omMarketBoard(code); board != "" {
			m.Board = &board
		}
		if amount := omFptr(v.Get("f6")); amount != nil && m.MainNet != nil {
			m.amount = *amount
			if *amount > 0 {
				ratio := *m.MainNet / *amount * 100
				m.MainNetRatio = &ratio
			}
		}
		m.FlowAsOf = stamp
		return true
	})
}

// omMarketBoard 交易板块：创业板 300/301/302、科创板 688/689、北交所 4/8/92，其余主板。
// 302 是创业板新号段（302132 中航成飞），漏了会按主板 10% 判涨跌停。
func omMarketBoard(code string) string {
	return contract.BoardForCode(contract.NormalizeQuoteInput(code))
}

// fillBoards 板块归属（东财 slist，逐只一次）。行业 = 东财行业板块（一级 ∪ 二级），显示优先二级
// （与「行业板块」面板同一张表）；地域板块、风格板块、三级行业不算概念；其余概念按当日板块涨幅
// 取前四个——当天在炒的题材自然排在前面。
func (o *OnlineMetricsApi) fillBoards(byCode map[string]*OnlineMetrics, codes []string) {
	all, second := o.industrySets()
	for _, code := range codes {
		m := byCode[code]
		if m == nil {
			continue
		}
		c, i, ok := o.boardsFor(code, all, second)
		if !ok {
			continue
		}
		m.Concept, m.Industry = c, i
	}
}

type omBoard struct {
	name string
	pct  float64
}

func (o *OnlineMetricsApi) boardsFor(code string, ind, indSecond map[string]bool) (string, string, bool) {
	o.mu.RLock()
	if cb, ok := o.boards[code]; ok && time.Since(cb.at) < omBoardsTTL {
		o.mu.RUnlock()
		return cb.concept, cb.industry, true
	}
	o.mu.RUnlock()

	url := "https://push2.eastmoney.com/api/qt/slist/get?spt=3&fltt=2&invt=2&fields=f12,f14,f3&pn=1&pz=100&secid=" +
		contract.EastmoneySecID(code)
	body, err := onlineGet(url)
	if err != nil {
		return "", "", false
	}
	time.Sleep(80 * time.Millisecond) // 与日线同一节奏，避免连续打东财
	var inds2, inds1, cons []omBoard
	gjson.GetBytes(body, "data.diff").ForEach(func(_, v gjson.Result) bool {
		bk, name := v.Get("f12").String(), v.Get("f14").String()
		if !strings.HasPrefix(bk, "BK") || name == "" {
			return true
		}
		switch {
		case indSecond[bk]:
			inds2 = append(inds2, omBoard{name, v.Get("f3").Float()})
		case ind[bk]:
			inds1 = append(inds1, omBoard{name, v.Get("f3").Float()})
		case strings.HasSuffix(name, "板块"): // 地域板块（广东板块/浙江板块…）
		case omIsStyleBoard(name): // 交易属性/指数成分，不是题材
		case omIsIndustryLevel(name): // 电机Ⅲ 这类三级行业，没进任何行业表
		default:
			cons = append(cons, omBoard{name, v.Get("f3").Float()})
		}
		return true
	})
	sort.Slice(cons, func(i, j int) bool { return cons[i].pct > cons[j].pct })
	if len(cons) > 4 {
		cons = cons[:4]
	}
	cn := make([]string, 0, len(cons))
	for _, c := range cons {
		cn = append(cn, c.name)
	}
	shown := inds2
	if len(shown) == 0 {
		shown = inds1 // 没有二级行业时退回一级
	}
	in := make([]string, 0, len(shown))
	for _, c := range shown {
		in = append(in, c.name)
	}
	concept, industry := strings.Join(cn, "·"), strings.Join(in, "·")
	o.mu.Lock()
	o.boards[code] = omCachedBoards{at: time.Now(), concept: concept, industry: industry}
	o.mu.Unlock()
	return concept, industry, true
}

// omStyleBoards 交易属性/指数成分类板块：不是题材，概念列里不显示。
var omStyleBoards = map[string]bool{
	"融资融券": true, "沪股通": true, "深股通": true, "港股通": true, "AH股": true, "B股": true,
	"转债标的": true, "机构重仓": true, "基金重仓": true, "QFII重仓": true, "社保重仓": true,
	"证金持股": true, "汇金持股": true, "养老金": true, "券商重仓": true, "保险重仓": true,
	"信托重仓": true, "预盈预增": true, "预亏预减": true, "高送转": true, "送转预期": true,
	"破净股": true, "百元股": true, "低价股": true, "次新股": true, "注册制次新股": true,
	"MSCI中国": true, "富时罗素": true, "标准普尔": true, "央视50_": true,
	"沪深300_": true, "上证50_": true, "中证500_": true, "创业板综": true, "深成500": true,
	"题材股": true, "东方财富热股": true, "最近多板": true, "机构调研": true,
	"小盘股": true, "小盘成长": true, "小盘价值": true, "中盘股": true, "中盘成长": true, "中盘价值": true,
	"大盘股": true, "大盘成长": true, "大盘价值": true, "基金减仓": true, "基金增仓": true,
	"股权转让": true, "参股银行": true, "参股券商": true, "参股保险": true, "参股期货": true,
}

// omIsStyleBoard 昨日涨停/昨日连板这类既有独立列，也不进概念。
func omIsStyleBoard(name string) bool {
	return strings.HasPrefix(name, "昨日") || omStyleBoards[name]
}

// omIsIndustryLevel 带罗马数字级别后缀的是东财行业分级（电机Ⅱ/电机Ⅲ），没命中行业表就丢掉。
func omIsIndustryLevel(name string) bool {
	return strings.HasSuffix(name, "Ⅰ") || strings.HasSuffix(name, "Ⅱ") || strings.HasSuffix(name, "Ⅲ")
}

// industrySets 返回东财行业板块的 BK 码：all = 一级(行业板块 t:2) ∪ 二级(资金流行业 m:90+s:4)，
// second = 二级（与「行业板块」面板同一张表）。缓存 6 小时；取不到就退回空集，此时行业会漏进概念，
// 但不会把一只票的板块归属整个丢掉。
func (o *OnlineMetricsApi) industrySets() (map[string]bool, map[string]bool) {
	o.mu.RLock()
	all, second, at := o.indSet, o.indSecond, o.indAt
	o.mu.RUnlock()
	if all != nil && time.Since(at) < 6*time.Hour {
		return all, second
	}
	all = make(map[string]bool, 220)
	second = make(map[string]bool, 128)
	collect := func(url string, into map[string]bool) {
		body, err := onlineGet(url)
		if err != nil {
			return
		}
		gjson.GetBytes(body, "data.diff").ForEach(func(_, v gjson.Result) bool {
			if bk := v.Get("f12").String(); strings.HasPrefix(bk, "BK") {
				into[bk] = true
			}
			return true
		})
	}
	collect("https://push2.eastmoney.com/api/qt/clist/get?pn=1&pz=200&po=1&np=1&fltt=2&invt=2&fid=f3&fs=m:90+t:2&fields=f12,f14", all)
	collect("https://data.eastmoney.com/dataapi/bkzj/getbkzj?key=f62&code=m%3A90%2Bs%3A4", second)
	for bk := range second {
		all[bk] = true
	}
	if len(all) > 0 {
		o.mu.Lock()
		o.indSet, o.indSecond, o.indAt = all, second, time.Now()
		o.mu.Unlock()
	}
	return all, second
}

// fillPools 从共享四池快照投影自选表请求的证券。
func (o *OnlineMetricsApi) fillPools(byCode map[string]*OnlineMetrics, day string) {
	if day == "" {
		return
	}
	snap := pools.Snapshot(context.Background(), day)
	if snap.Date != strings.ReplaceAll(day, "-", "") {
		return
	}
	one := 1
	for _, r := range snap.ZT {
		m := byCode[contract.BareCode(r.Code)]
		if m == nil {
			continue
		}
		m.BoardCount, m.SealFund, m.SealBreaks = cmp.Or(r.BoardCount, &one), r.SealFund, r.SealBreaks
		if r.FirstSeal != "" {
			m.SealFirst = &r.FirstSeal
		}
		if r.LastSeal != "" {
			m.SealLast = &r.LastSeal
		}
		if reason := strings.TrimSpace(r.Reason); reason != "" {
			m.LimitReason = &reason
		}
		if bt := strings.TrimSpace(r.BoardType); bt != "" {
			m.BoardType = &bt
			y := bt == "一字板"
			m.Yizi = &y
		}
	}
	for _, r := range snap.ZB {
		if m := byCode[contract.BareCode(r.Code)]; m != nil {
			m.SealBreaks = r.SealBreaks
		}
	}
	for _, r := range snap.DT {
		if m := byCode[contract.BareCode(r.Code)]; m != nil {
			drop := true
			m.Damian = &drop
		}
	}
	for _, r := range snap.YZT {
		if m := byCode[contract.BareCode(r.Code)]; m != nil {
			previous := true
			m.ZTYesterday, m.PrevBoard = &previous, cmp.Or(r.PrevBoard, &one)
		}
	}
}

// fillLhb 龙虎榜：近 20 个交易日上榜次数、最近上榜日、最近净买入。一次请求批量查。
func (o *OnlineMetricsApi) fillLhb(byCode map[string]*OnlineMetrics, codes []string, since string) {
	// 列头是「20日上榜」，按市场交易日取窗口；自然日 -40 天≈27 个交易日，会把窗口外也数进来。
	if since == "" {
		since = time.Now().In(market.TradingLocation).AddDate(0, 0, -40).Format("2006-01-02")
	}
	// 代码多时把 IN 列表分片：单条 URL 太长会失败，且每片各自有 500 行配额，不容易被截断。
	counts := make(map[string]int, len(codes))
	for start := 0; start < len(codes); start += omLhbMax {
		end := start + omLhbMax
		if end > len(codes) {
			end = len(codes)
		}
		o.fillLhbChunk(byCode, codes[start:end], since, counts)
	}
	for code, n := range counts {
		if m := byCode[code]; m != nil {
			c := n
			m.Lhb20 = &c
		}
	}
}

// omLhbMax 单次龙虎榜查询的代码数上限（一条 filter 里 SECURITY_CODE in 的长度）。
const omLhbMax = 100

func (o *OnlineMetricsApi) fillLhbChunk(byCode map[string]*OnlineMetrics, codes []string, since string, counts map[string]int) {
	quoted := make([]string, 0, len(codes))
	for _, c := range codes {
		quoted = append(quoted, `"`+c+`"`)
	}
	filter := fmt.Sprintf(`(TRADE_DATE>='%s')(SECURITY_CODE in (%s))`, since, strings.Join(quoted, ","))
	url := "https://datacenter-web.eastmoney.com/api/data/v1/get?reportName=RPT_DAILYBILLBOARD_DETAILSNEW" +
		"&columns=SECURITY_CODE,TRADE_DATE,BILLBOARD_NET_AMT&pageNumber=1&pageSize=500" +
		"&sortColumns=TRADE_DATE&sortTypes=-1&client=WEB&filter=" + omURLEncode(filter)
	body, err := onlineGet(url)
	if err != nil {
		return
	}
	// 接口失败时 result 为 null（success=false），不能当成「一次都没上榜」
	if !gjson.GetBytes(body, "result").Exists() {
		return
	}
	gjson.GetBytes(body, "result.data").ForEach(func(_, v gjson.Result) bool {
		code := v.Get("SECURITY_CODE").String()
		m := byCode[code]
		if m == nil {
			return true
		}
		counts[code]++
		if m.LhbLast == nil {
			if day := v.Get("TRADE_DATE").String(); len(day) >= 10 {
				d := day[:10]
				m.LhbLast = &d
				m.LhbNet = omFptr(v.Get("BILLBOARD_NET_AMT"))
				// 东财返回单位是元，前端按元格式化
			}
		}
		return true
	})
	// 这一片查成功时，没出现的代码就是真实的 0 次上榜（区别于接口失败时的未知）
	for _, c := range codes {
		if _, ok := counts[c]; !ok {
			counts[c] = 0
		}
	}
}

// fillKline 日线：前复权算区间，不复权算涨停/炸板（涨停价要按真实价格四舍五入到分，
// 复权后的价格四舍五入会差一分钱，把涨停判成炸板）。结果按股票缓存 10 分钟。
func (o *OnlineMetricsApi) fillKline(byCode map[string]*OnlineMetrics, codes []string, since string) {
	// 停牌日东财日线是缺行不是 0 量行，所以「近 20 日」必须按市场交易日对齐，
	// 不能直接取该股最后 20 根 K 线（停牌越久窗口越往前拉）。
	for _, code := range codes {
		m := byCode[code]
		qfq, _ := o.klineFor(code, 1)
		raw, name := o.klineFor(code, 0)
		if len(qfq) >= 2 {
			fillRangeMetrics(m, qfq)
			m.DailyAsOf = qfq[len(qfq)-1].Date
		}
		if len(raw) >= 2 {
			fillLimitStats(m, raw, name, since, omExRightsPrev(qfq, raw))
		}
	}
}

// omExRightsPrev 除权日的交易所口径昨收（按日期）。东财 fqt=0 的涨跌额在除权日是「收盘 − 未除权前收盘」，
// 用它算停板价整段是错的（002560 2026-05-13：涨跌额推出 16.50，交易所昨收 11.73）。
// 前复权序列在除权日连续，把它的昨收按当天 raw/qfq 比例换回来就是交易所口径：
//
//	昨收 = qfq昨收 × raw收盘 ÷ qfq收盘
//
// 普通日子这个值和「收盘 − 涨跌额」只差四舍五入（≤半分），差到 1 分以上才认为是除权日，避免误改。
func omExRightsPrev(qfq, raw []omKlineRow) map[string]float64 {
	if len(qfq) < 2 || len(raw) < 2 {
		return nil
	}
	qc := make(map[string]float64, len(qfq))
	for _, r := range qfq {
		qc[r.Date] = r.Close
	}
	var out map[string]float64
	for i := 1; i < len(raw); i++ {
		cur, prev := raw[i], raw[i-1]
		qCur, ok1 := qc[cur.Date]
		qPrev, ok2 := qc[prev.Date]
		if !ok1 || !ok2 || qCur <= 0 || qPrev <= 0 {
			continue
		}
		implied := math.Round(qPrev*cur.Close/qCur*100) / 100
		plain := math.Round((cur.Close-cur.Change)*100) / 100
		if math.Abs(implied-plain) > 0.011 {
			if out == nil {
				out = make(map[string]float64, 4)
			}
			out[cur.Date] = implied
		}
	}
	return out
}

func (o *OnlineMetricsApi) klineFor(code string, fqt int) ([]omKlineRow, string) {
	key := code + "|" + strconv.Itoa(fqt)
	o.mu.RLock()
	c, ok := o.klines[key]
	o.mu.RUnlock()
	if ok && time.Since(c.at) < omKlineTTL {
		return c.rows, c.name
	}
	rows, name := o.fetchKline(code, fqt)
	if len(rows) > 0 {
		o.mu.Lock()
		o.klines[key] = omCachedKline{at: time.Now(), rows: rows, name: name}
		o.mu.Unlock()
	}
	time.Sleep(80 * time.Millisecond) // 东财限流：串行、慢一点，不并发
	return rows, name
}

func (o *OnlineMetricsApi) fetchKline(code string, fqt int) ([]omKlineRow, string) {
	// fqt=1（前复权）取两年算区间与均线；fqt=0（不复权）只取三个多月，够 20 个交易日
	months := -24
	if fqt == 0 {
		months = -4
	}
	beg := time.Now().In(market.TradingLocation).AddDate(0, months, 0).Format("20060102")
	url := "https://push2his.eastmoney.com/api/qt/stock/kline/get?ut=fa5fd1943c7b386f172d6893dbfba10b" +
		"&klt=101&fqt=" + strconv.Itoa(fqt) + "&beg=" + beg + "&end=20500101&lmt=500" +
		"&fields1=f1,f2,f3,f4,f5,f6&fields2=f51,f52,f53,f54,f55,f56,f57,f58,f59,f60,f61" +
		"&secid=" + contract.EastmoneySecID(code)
	body, err := onlineGet(url)
	if err != nil {
		return nil, ""
	}
	rows := make([]omKlineRow, 0, 70)
	gjson.GetBytes(body, "data.klines").ForEach(func(_, v gjson.Result) bool {
		parts := strings.Split(v.String(), ",")
		if len(parts) < 11 {
			return true
		}
		rows = append(rows, omKlineRow{
			Date:     parts[0],
			Open:     omAtof(parts[1]),
			Close:    omAtof(parts[2]),
			High:     omAtof(parts[3]),
			Low:      omAtof(parts[4]),
			Volume:   omAtof(parts[5]),
			Amount:   omAtof(parts[6]),
			Pct:      omAtof(parts[8]),
			Change:   omAtof(parts[9]),
			Turnover: omAtof(parts[10]),
		})
		return true
	})
	return rows, gjson.GetBytes(body, "data.name").String()
}

// fillLimitStats 近 20 个交易日的涨停天数与炸板（触板未封）天数。
// 口径对齐 trading/tsys/l2_metrics/marks.py（现役标注口径）：
//   - 限幅：创业板/科创板 20%，北交所 30%，主板 ST 在 2026-07-06 前 5%、之后 10%，其余 10%
//   - 涨停价：北交所向下取整到分，其余四舍五入到分（整数分运算，不用浮点 round）
//   - 上市初期无涨跌幅限制的交易日不进窗口（北交所首 1 日；主板 2023-04-10 注册制后首 5 日；创业板/科创板首 5 日）
//
// 盘中开板后又回封的日子只算涨停（日线看不到回封，回封次数只有当日池子的 zbc 有）。
// ST 状态按当前简称判，与取数侧（东财名称）和 marks.py（stock_basic 名称）一致。
// since 是市场 20 个交易日窗口的起始日（空串表示没取到日历，退回最后 20 根）。
// alt 是除权日的交易所口径昨收（见 omExRightsPrev），没有就用「收盘 − 涨跌额」。
func fillLimitStats(m *OnlineMetrics, rows []omKlineRow, name string, since string, alt map[string]float64) {
	if len(rows) == 0 || m.Code == "" {
		return
	}
	// 名字还带 N/C 时正处在无涨跌幅期，整段不统计
	if strings.HasPrefix(name, "N") || strings.HasPrefix(name, "C") {
		return
	}
	// 退市整理（简称带「退」）首日无涨跌幅、之后口径另算，和 marks.py 的 is_delist 一样整段不统计
	if strings.Contains(name, "退") {
		return
	}
	start := len(rows) - 20
	if start < 0 {
		start = 0
	}
	// 停牌是缺行：窗口按市场交易日对齐，停牌期不占「20 日」的名额
	if since != "" {
		for start < len(rows) && rows[start].Date < since {
			start++
		}
	}
	// 拉到的 K 线里就含上市初期时，从第一个有涨跌幅限制的交易日算起。
	// 停牌会让“前 K 根”多于“前 K 个交易日”，这里按根数近似，宁可少算也不把无限制日当成炸板。
	if m.ListDate != "" && m.ListDate >= rows[0].Date {
		idx := 0
		for idx < len(rows) && rows[idx].Date < m.ListDate {
			idx++
		}
		if s := idx + omNoLimitBars(m.Code, m.ListDate); s > start && s <= len(rows) {
			start = s
		}
	}
	// 窗口内一根可判定的 K 线都没有（长期停牌、退市前最后一段、或整段还在无涨跌幅期）：
	// 留空而不是写 0——0 的意思是「这 20 个交易日没涨停」，和「窗口里没有交易日」不是一件事。
	if start >= len(rows) {
		return
	}
	zt, zb := 0, 0
	for i := start; i < len(rows); i++ {
		r := rows[i]
		preClose := math.Round((r.Close-r.Change)*100) / 100
		if v, ok := alt[r.Date]; ok {
			preClose = v // 除权日：涨跌额是对未除权前收盘的差，换成交易所口径昨收
		}
		if preClose <= 0 {
			continue
		}
		limitPrice := omLimitPrice(preClose, omLimitPct(m.Code, name, r.Date))
		switch {
		case math.Abs(r.Close-limitPrice) < 0.005:
			zt++
		case r.High >= limitPrice-0.005:
			zb++
		}
	}
	m.ZT20, m.ZB20 = &zt, &zb
}

// omLimitPct 涨跌幅限制（百分数）。口径唯一实现在 market.LimitPctFor（R-WB-357）。
func omLimitPct(code, name, date string) int64 {
	return int64(market.LimitPctFor(code, name, date))
}

// omNoLimitBars 上市初期无涨跌幅限制的交易日数：北交所 1 日；主板注册制（2023-04-10）后 5 日、
// 之前 1 日；创业板/科创板 5 日。
func omNoLimitBars(code, listDate string) int {
	switch omMarketBoard(code) {
	case "北交所":
		return 1
	case "主板":
		if listDate != "" && listDate < "2023-04-10" {
			return 1
		}
	}
	return 5
}

// omLimitPrice 涨停价：口径唯一实现在 market.LimitPriceFromPct（R-WB-357），这里只做薄转发。
func omLimitPrice(preClose float64, pct int64) float64 {
	return market.LimitPriceFromPct(preClose, int(pct))
}

// fillRangeMetrics 由日线算区间列。样本不够就不算，留 nil。
func fillRangeMetrics(m *OnlineMetrics, rows []omKlineRow) {
	n := len(rows)
	last := rows[n-1].Close
	if last <= 0 {
		return
	}
	pctSince := func(k int) *float64 {
		if n <= k || rows[n-1-k].Close <= 0 {
			return nil
		}
		v := (last/rows[n-1-k].Close - 1) * 100
		return &v
	}
	m.Pct5, m.Pct10, m.Pct20 = pctSince(5), pctSince(10), pctSince(20)

	if n >= 21 {
		base := rows[n-21].Close
		hi := 0.0
		for _, r := range rows[n-20:] {
			if r.High > hi {
				hi = r.High
			}
		}
		if base > 0 && hi > 0 {
			v := (hi/base - 1) * 100
			m.Max20 = &v
		}
	}
	if n >= 6 {
		worst := 0.0
		for i := n - 5; i < n; i++ {
			prev := rows[i-1].Close
			if prev > 0 && rows[i].High > 0 && rows[i].Low > 0 {
				amp := (rows[i].High - rows[i].Low) / prev * 100
				if amp > worst {
					worst = amp
				}
			}
		}
		m.Amp5 = &worst
	}
	highSince := func(k int) *float64 {
		if n < k {
			return nil
		}
		hi := 0.0
		for _, r := range rows[n-k:] {
			if r.High > hi {
				hi = r.High
			}
		}
		if hi <= 0 {
			return nil
		}
		v := (last/hi - 1) * 100
		return &v
	}
	m.Dist20High = highSince(20)
	m.Dist60High = highSince(60)

	if n >= 20 {
		ma := func(k int) float64 {
			sum := 0.0
			for _, r := range rows[n-k:] {
				sum += r.Close
			}
			return sum / float64(k)
		}
		ma5, ma10, ma20 := ma(5), ma(10), ma(20)
		trend := "纠缠"
		switch {
		case ma5 > ma10 && ma10 > ma20:
			trend = "多头"
		case ma5 < ma10 && ma10 < ma20:
			trend = "空头"
		}
		m.MATrend = &trend
	}
	if n >= 6 {
		sum := 0.0
		for i := n - 6; i < n-1; i++ {
			sum += rows[i].Volume
		}
		avg := sum / 5
		if avg > 0 {
			v := rows[n-1].Volume / avg
			m.VolRatio5 = &v
		}
	}
	if n >= 5 {
		sum := 0.0
		cnt := 0
		for _, r := range rows[n-5:] {
			if r.Turnover > 0 {
				sum += r.Turnover
				cnt++
			}
		}
		if cnt == 5 {
			v := sum / 5
			m.Turnover5 = &v
		}
	}
	if n >= 21 {
		mean := 0.0
		rets := make([]float64, 0, 20)
		for _, r := range rows[n-20:] {
			rets = append(rets, r.Pct)
			mean += r.Pct
		}
		mean /= 20
		varSum := 0.0
		for _, r := range rets {
			varSum += (r - mean) * (r - mean)
		}
		sd := omSqrt(varSum / 19)
		m.Vol20 = &sd
	}
	up, down := 0, 0
	for i := n - 1; i > 0; i-- {
		if rows[i].Close > rows[i-1].Close {
			if down > 0 {
				break
			}
			up++
			continue
		}
		if rows[i].Close < rows[i-1].Close {
			if up > 0 {
				break
			}
			down++
			continue
		}
		break
	}
	if up > 0 {
		m.UpDays = &up
	}
	if down > 0 {
		m.DownDays = &down
	}
}

func onlineGet(url string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return market.SourceJSONGet(ctx, url, omRef)
}

// —— 小工具：gjson → 指针，缺字段/空串/非数字一律 nil ——

func omFptr(v gjson.Result) *float64 { return market.QuoteNumber(v) }

func omAtof(s string) float64 {
	f, _ := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return f
}

func omSqrt(v float64) float64 {
	return math.Sqrt(v)
}

func omURLEncode(s string) string {
	// 只保留字母数字与少量安全字符，其余全部百分号编码（东财 filter 里含引号、括号、逗号）
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9',
			c == '-', c == '_', c == '.', c == '~':
			b.WriteByte(c)
		default:
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

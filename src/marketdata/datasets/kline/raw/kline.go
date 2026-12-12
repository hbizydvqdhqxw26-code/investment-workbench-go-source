// Package kline 是「A 股日 K」数据集的统一路由与验收层（走 backend/resolve）：
// - 候选排序、熔断、对冲、预算、单源超时全部声明在 DatasetSpec 与 Provider.Supports 中，替代旧的 chooseOnlineKLineProvider；
// - 逐根历史持久化、同源 12 根增量与重叠四价核对保留在调用方逐根存储中（不把整窗锁成 resolve_records 单条定稿，避免卡住隔天增量与缺额补齐）；
// - 次新股历史完整必须由上游明确见底信号（HistoryExhausted）证实，不依赖本地 tushare_stock_basic 表，也不把短回包或分页超时误判为完整；
// - 输出结构化五态（Status）与 Issues，供前端与模型直接消费，不再对中文说明做正则。
package raw

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

const (
	DatasetID = "kline.day"
	Basis     = "A 股日 K（个股 / 指数 / ETF，支持 none / qfq / hfq）；同源完整序列、明确上游见底判定与结构化五态"

	SourceTickFlow  = "tickflow"
	SourceFuyao     = "fuyao"
	SourceTencent   = "tencent"
	SourceTDXStock  = "tdx-online"
	SourceTDXIndex  = "tdx-index-online"
	SourceTDXLegacy = "tdx-index-cache"

	MaxCount = 5000

	DefaultBudget = 14 * time.Second
	RepairBudget  = 40 * time.Second
	DefaultLead   = 4 * time.Second
	SettleAfter   = 90 * time.Minute // 收盘后日线/换手定稿等待时长

	TickFlowTimeout = 8 * time.Second
	FuyaoTimeout    = 8 * time.Second
	TencentTimeout  = 13700 * time.Millisecond
	TDXTimeout      = 10 * time.Second
)

// Bar 单根日 K 数据（与 data.KLineData 字段一一对应，避免包循环引用）。
type Bar struct {
	Day               string
	Source            string
	Provisional       bool
	Open              string
	Close             string
	High              string
	Low               string
	Volume            string
	VolumeUnit        string
	VolumeAdjusted    bool
	Amount            string
	AvgPrice          string
	AvgPriceEstimated bool
	RawOpen           string
	RawHigh           string
	RawLow            string
	RawClose          string
	PreClose          string
	ChangePercent     string
	ChangeValue       string
	Amplitude         string
	TurnoverRate      string
	TurnoverSource    string
	VolumeRatio       string
}

// Series 单源返回的一段日 K 序列。
type Series struct {
	Code             string
	Source           string
	Adjustment       string
	Bars             []Bar
	Note             string
	HistoryExhausted bool // 仅在零网络错误且上游明确见底时为 true（绝不因短回包或分页超时置 true）
	OriginalQFQ      bool
	Provisional      bool
}

// Query 一次日 K 路由请求参数，编码进 resolve.Key.Params。
type Query struct {
	Code       string
	Adjust     string // none | qfq | hfq
	Count      int
	Asked      int // 实际向上游请求的根数（盘中可能比 Count 多 1 根留给暂定柱）
	Before     string
	OnlySource string
	ClosedDay  string
	UpperDay   string // 允许的最高日期（上海当日），用于拦截未来日期
	Repair     bool
}

// EncodeParams 把查询参数编码为规范化 Params 字符串。
func (q Query) EncodeParams() string {
	v := url.Values{}
	v.Set("adjust", q.Adjust)
	v.Set("count", strconv.Itoa(q.Count))
	if q.Asked > 0 && q.Asked != q.Count {
		v.Set("asked", strconv.Itoa(q.Asked))
	}
	if q.Before != "" {
		v.Set("before", q.Before)
	}
	if q.OnlySource != "" {
		v.Set("only", q.OnlySource)
	}
	if q.ClosedDay != "" {
		v.Set("closed", q.ClosedDay)
	}
	if q.UpperDay != "" {
		v.Set("upper", q.UpperDay)
	}
	if q.Repair {
		v.Set("repair", "1")
	}
	return v.Encode()
}

// DecodeQuery 从 resolve.Request 还原 Query。
func DecodeQuery(req resolve.Request) Query {
	v, _ := url.ParseQuery(req.Key.Params)
	count, _ := strconv.Atoi(v.Get("count"))
	asked, _ := strconv.Atoi(v.Get("asked"))
	if asked <= 0 {
		asked = count
	}
	return Query{
		Code:       req.Key.Subject,
		Adjust:     v.Get("adjust"),
		Count:      count,
		Asked:      asked,
		Before:     v.Get("before"),
		OnlySource: v.Get("only"),
		ClosedDay:  v.Get("closed"),
		UpperDay:   v.Get("upper"),
		Repair:     v.Get("repair") == "1",
	}
}

// Coverage 窗口覆盖与量额完整性统计。
type Coverage struct {
	Last             string
	Rows             int
	AmountVolumeRows int
	AmountRows       int
	VolumeAdjusted   bool
	HistoryExhausted bool
}

// Complete 当窗口内量额完整且（根数达标或上游已明确见底）时为 true。
func (c Coverage) Complete(limit int) bool {
	return c.Rows > 0 && c.AmountVolumeRows == c.Rows && (c.Rows >= limit || c.HistoryExhausted)
}

// BetterThan 同轮对冲两个 partial 结果的择优顺序：更新日期 > 量额齐全根数 > 有成交额根数 > 总根数。
func (c Coverage) BetterThan(other Coverage) bool {
	if c.Last != other.Last {
		return c.Last > other.Last
	}
	if c.AmountVolumeRows != other.AmountVolumeRows {
		return c.AmountVolumeRows > other.AmountVolumeRows
	}
	if c.AmountRows != other.AmountRows {
		return c.AmountRows > other.AmountRows
	}
	return c.Rows > other.Rows
}

func parseNonnegative(raw string) (float64, bool) {
	v, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	return v, err == nil && !math.IsNaN(v) && !math.IsInf(v, 0) && v >= 0
}

// EvaluateCoverage 统计截至 settledThrough 窗口内最多 limit 根已收盘日线的量额覆盖。
func EvaluateCoverage(bars []Bar, settledThrough string, limit int, exhausted bool) Coverage {
	end := len(bars)
	if settledThrough != "" {
		for end > 0 && bars[end-1].Day > settledThrough {
			end--
		}
	}
	if end == 0 {
		return Coverage{}
	}
	if limit <= 0 {
		limit = end
	}
	window := bars[max(0, end-limit):end]
	cov := Coverage{
		Last:             window[len(window)-1].Day,
		Rows:             len(window),
		HistoryExhausted: exhausted,
	}
	for _, bar := range window {
		if bar.VolumeAdjusted {
			cov.VolumeAdjusted = true
		}
		amount, amountOK := parseNonnegative(bar.Amount)
		volume, volumeOK := parseNonnegative(bar.Volume)
		if amountOK && (amount > 0 || (volumeOK && volume == 0)) {
			cov.AmountRows++
		}
		if !bar.VolumeAdjusted && amountOK && volumeOK && (amount > 0) == (volume > 0) &&
			(bar.VolumeUnit == "hands" || bar.VolumeUnit == "shares") {
			cov.AmountVolumeRows++
		}
	}
	return cov
}

func validSeries(s Series, upper string) bool {
	if len(s.Bars) == 0 {
		return false
	}
	prev := ""
	for _, bar := range s.Bars {
		if bar.Day == "" || bar.Day <= prev || (upper != "" && bar.Day > upper) {
			return false
		}
		if _, err := time.Parse(time.DateOnly, bar.Day); err != nil {
			return false
		}
		prev = bar.Day
	}
	return true
}

// BuildIssues 按统一规则把覆盖质量转成结构化 contract.Issue（不再靠中文正则猜状态）。
func BuildIssues(q Query, s Series, cov Coverage) []contract.Issue {
	var issues []contract.Issue
	if q.Before == "" && q.ClosedDay != "" && cov.Last != "" && cov.Last < q.ClosedDay {
		issues = append(issues, contract.Issue{
			Code:     "kline_stale",
			Severity: contract.SeverityWarn,
			Detail:   fmt.Sprintf("已收盘日线仅截至 %s（期望 %s）", cov.Last, q.ClosedDay),
		})
	}
	if cov.Rows < q.Count && !cov.HistoryExhausted {
		issues = append(issues, contract.Issue{
			Code:     "kline_short_history",
			Severity: contract.SeverityWarn,
			Detail:   fmt.Sprintf("已收盘日线 %d 根（请求 %d 根）", cov.Rows, q.Count),
		})
	}
	if missing := cov.Rows - cov.AmountVolumeRows; missing > 0 {
		if s.Source == SourceTencent && cov.AmountRows == 0 {
			issues = append(issues, contract.Issue{
				Code:     "kline_missing_amount",
				Severity: contract.SeverityWarn,
				Detail:   "腾讯历史日线缺成交额",
			})
		} else {
			issues = append(issues, contract.Issue{
				Code:     "kline_missing_activity",
				Severity: contract.SeverityWarn,
				Detail:   fmt.Sprintf("%d 根已收盘日线缺成交量或成交额", missing),
			})
		}
	}
	if cov.VolumeAdjusted {
		issues = append(issues, contract.Issue{
			Code:     "kline_volume_adjusted",
			Severity: contract.SeverityInfo,
			Detail:   "复权成交量已按复权因子调整，不用于换手率与均价计算",
		})
	}
	return issues
}

// Spec 返回日 K 数据集声明。LiveTTL=0：不与逐根历史缓存重复做内存缓存；仅复用统一对冲、熔断、时钟与结构化校验。
func Spec() resolve.DatasetSpec[Series] {
	return resolve.DatasetSpec[Series]{
		ID:            DatasetID,
		Basis:         Basis,
		FinalizeAfter: 10 * time.Minute,
		LiveTTL:       func(resolve.Phase) time.Duration { return 0 },
		Budget:        DefaultBudget,
		Lead:          DefaultLead,
		Validate:      validate,
		Prefer:        prefer,
	}
}

func validate(req resolve.Request, s Series) resolve.Verdict {
	q := DecodeQuery(req)
	upper := q.UpperDay
	if upper == "" {
		upper = req.Key.Date
	}
	if s.Adjustment != q.Adjust {
		return resolve.Verdict{Issues: []contract.Issue{{
			Code: "kline_invalid", Severity: contract.SeverityError,
			Detail: fmt.Sprintf("%s 日线口径无效（请求 %s，返回 %s）", q.Code, q.Adjust, s.Adjustment),
		}}}
	}
	if len(s.Bars) == 0 && s.HistoryExhausted && q.Before != "" {
		return resolve.Verdict{Usable: true, Empty: true}
	}
	if !validSeries(s, upper) {
		return resolve.Verdict{Issues: []contract.Issue{{
			Code: "kline_invalid", Severity: contract.SeverityError,
			Detail: fmt.Sprintf("%s 日线日期或序列无效（请求 %s，返回 %s）", q.Code, q.Adjust, s.Adjustment),
		}}}
	}
	if q.Before != "" && s.Bars[len(s.Bars)-1].Day >= q.Before {
		return resolve.Verdict{Issues: []contract.Issue{{
			Code: "kline_before_mismatch", Severity: contract.SeverityError,
			Detail: fmt.Sprintf("%s 历史续页末根 %s 未早于游标 %s", q.Code, s.Bars[len(s.Bars)-1].Day, q.Before),
		}}}
	}
	cov := EvaluateCoverage(s.Bars, q.ClosedDay, q.Count, s.HistoryExhausted)
	issues := BuildIssues(q, s, cov)
	complete := q.OnlySource != "" || (cov.Complete(q.Count) && (q.ClosedDay == "" || cov.Last >= q.ClosedDay))
	return resolve.Verdict{Usable: true, Complete: complete, Issues: issues}
}

func prefer(req resolve.Request, candidate, current Series) bool {
	q := DecodeQuery(req)
	c := EvaluateCoverage(candidate.Bars, q.ClosedDay, q.Count, candidate.HistoryExhausted)
	cur := EvaluateCoverage(current.Bars, q.ClosedDay, q.Count, current.HistoryExhausted)
	return c.BetterThan(cur)
}

// ProviderSpec 声明一个日 K 上游来源的能力与取数函数。
type ProviderSpec struct {
	Name          string
	Priority      int
	Timeout       time.Duration
	RepairTimeout time.Duration
	Supports      func(Query, resolve.Request) bool
	Fetch         func(context.Context, Query, resolve.Request) (Series, error)
}

type provider struct{ spec ProviderSpec }

// NewProvider 构造符合 resolve.Provider[Series] 接口的日 K 来源。
func NewProvider(spec ProviderSpec) resolve.Provider[Series] { return provider{spec: spec} }

func (p provider) Name() string { return p.spec.Name }

func (p provider) Supports(req resolve.Request) (resolve.Capability, bool) {
	q := DecodeQuery(req)
	if q.OnlySource != "" && q.OnlySource != p.spec.Name {
		return resolve.Capability{}, false
	}
	if p.spec.Supports != nil && !p.spec.Supports(q, req) {
		return resolve.Capability{}, false
	}
	timeout := p.spec.Timeout
	if q.Repair && p.spec.RepairTimeout > 0 {
		timeout = p.spec.RepairTimeout
	}
	return resolve.Capability{Priority: p.spec.Priority, Timeout: timeout}, true
}

var errEmptySeries = errors.New("上游未返回有效日线")

func (p provider) Fetch(ctx context.Context, req resolve.Request) (Series, resolve.Meta, error) {
	q := DecodeQuery(req)
	s, err := p.spec.Fetch(ctx, q, req)
	if err != nil {
		return Series{}, resolve.Meta{}, err
	}
	if s.Source == "" {
		s.Source = p.spec.Name
	}
	if s.Code == "" {
		s.Code = q.Code
	}
	if len(s.Bars) == 0 {
		if s.HistoryExhausted {
			return s, resolve.Meta{Provider: s.Source}, nil
		}
		return Series{}, resolve.Meta{}, errEmptySeries
	}
	return s, resolve.Meta{Provider: s.Source, AsOf: s.Bars[len(s.Bars)-1].Day}, nil
}

// SupportsTickFlow TickFlow 支持沪深京全部个股、指数与 ETF 的 none/qfq/hfq 日线与翻页。
func SupportsTickFlow(q Query, _ resolve.Request) bool {
	_, kind, ok := contract.ClassifyCode(q.Code)
	if !ok || kind == contract.KindBoard || q.Count <= 0 || q.Count > MaxCount {
		return false
	}
	if kind == contract.KindIndex && q.Adjust != "none" {
		return false
	}
	return q.Adjust == "none" || q.Adjust == "qfq" || q.Adjust == "hfq"
}

// SupportsFuyao 扶摇仅在配置 Key 时可用，且 ETF 端点仅支持前复权（qfq）、指数仅支持不复权（none）。
func SupportsFuyao(hasKey func() bool) func(Query, resolve.Request) bool {
	return func(q Query, _ resolve.Request) bool {
		if hasKey != nil && !hasKey() {
			return false
		}
		_, kind, ok := contract.ClassifyCode(q.Code)
		if !ok || q.Count <= 0 || q.Count > MaxCount {
			return false
		}
		switch kind {
		case contract.KindIndex, contract.KindBoard:
			return q.Adjust == "none"
		case contract.KindETF:
			return q.Adjust == "qfq"
		default:
			return q.Adjust == "none" || q.Adjust == "qfq" || q.Adjust == "hfq"
		}
	}
}

// SupportsTencent 腾讯仅支持沪深（不含北交所：实测北交所仅返 1 根），支持 none/qfq/hfq 与翻页。
func SupportsTencent(q Query, _ resolve.Request) bool {
	code, kind, ok := contract.ClassifyCode(q.Code)
	if !ok || kind == contract.KindBoard || strings.HasPrefix(code, "bj") || q.Count <= 0 || q.Count > MaxCount {
		return false
	}
	if kind == contract.KindIndex && q.Adjust != "none" {
		return false
	}
	return q.Adjust == "none" || q.Adjust == "qfq" || q.Adjust == "hfq"
}

// SupportsTDXStock 通达信官方个股日线包仅支持不复权最新窗口（无 before 游标）。
func SupportsTDXStock(q Query, _ resolve.Request) bool {
	_, kind, ok := contract.ClassifyCode(q.Code)
	return ok && kind == contract.KindStock && q.Adjust == "none" && q.Before == ""
}

// SupportsTDXIndex 通达信官方指数日线包仅支持不复权且在支持清单内的指数。
func SupportsTDXIndex(isSupported func(string) bool) func(Query, resolve.Request) bool {
	return func(q Query, _ resolve.Request) bool {
		code, kind, ok := contract.ClassifyCode(q.Code)
		return ok && kind == contract.KindIndex && q.Adjust == "none" && (isSupported == nil || isSupported(code))
	}
}

// ResolveDay 通过统一解析器执行一轮日 K 路由（共享熔断器；Repair 模式自动放宽预算至 RepairBudget）。
// 使用最近交易日作为 resolve.Key.Date，确保周末与盘前也能正常拉取已收盘日线，并用 UpperDay 拦截未来日期。
func ResolveDay(ctx context.Context, r *resolve.Resolver[Series], q Query, upperDay string) resolve.Envelope[Series] {
	target := r
	if q.Repair {
		repairSpec := r.Spec
		repairSpec.Budget = RepairBudget
		copyR := resolve.New(repairSpec, r.Clock, nil, 0, r.Providers...)
		copyR.Breaker = r.Breaker
		copyR.Store = r.Store
		target = copyR
	}
	if q.UpperDay == "" {
		q.UpperDay = upperDay
	}
	sessionDay := target.Clock.SessionDay(target.Spec.FinalizeAfter)
	if sessionDay == "" {
		sessionDay = q.ClosedDay
	}
	if sessionDay == "" {
		sessionDay = upperDay
	}
	// 日 K 查询覆盖历史窗口：若解析键日期落在今日开盘前或非交易日（如日历不可用时回退到今日 08:30），
	// 向前回退到最近可解析工作日，避免解析器把「今日未开盘」短路成 StatusEmpty 而跳过全部历史源。
	if state, _ := target.Clock.SettlementOf(sessionDay, target.Spec.FinalizeAfter); state == resolve.BeforeOpen || state == resolve.NoSession {
		if t, err := target.Clock.ParseDay(sessionDay); err == nil {
			for i := 1; i <= 14; i++ {
				cand := t.AddDate(0, 0, -i)
				if cand.Weekday() == time.Saturday || cand.Weekday() == time.Sunday {
					continue
				}
				candDay := cand.Format(resolve.DateLayout)
				if candState, _ := target.Clock.SettlementOf(candDay, target.Spec.FinalizeAfter); candState == resolve.Settled || candState == resolve.Live {
					sessionDay = candDay
					break
				}
			}
		}
	}
	key := resolve.Key{Dataset: DatasetID, Subject: q.Code, Date: sessionDay, Params: q.EncodeParams()}
	return target.Resolve(ctx, key)
}

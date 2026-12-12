package minute

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/bensema/gotdx/proto"
	"golang.org/x/sync/errgroup"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

// 全市场分时特征：像 Excel，原始历史分时是输入列，分时特征是公式列。拉某天的分时就同时算出当天特征并存下；
// 原始分时只留最近 RawRetentionDays 个交易日，特征一直留。公式改了（改 FeaturesBasis）：留存期内用本地原始分时重算，
// 更早的日子重新在线取。这是对「重算只用本地原始返回、不重新下载」的有意例外：通达信历史分时免 Key、不限频、
// 可回溯到个股上市首日（2026-12-08 Windows 实测：600519 到 2001-08-27），全市场一天 24–80 秒，重新取比长期存原始便宜。
const (
	FeaturesDataset = "minute.features"
	FeaturesBasis   = "分时特征 v2：输入为通达信历史分时（每分钟价、供应商累计均价、量，09:31–15:00 共 240 点）；" +
		"分时最高/最低所在分钟、收盘距分时最高、09:31→10:00 与 14:30→15:00 涨跌、价在均价上方的分钟占比、14:30 后成交量占比；" +
		"缺口分 failed（批次未取到）与 missing（当天无完整分时），无 failed 即完整（v1 以覆盖率 ≥98% 判完整，单只出错整批记缺，v1 记录作废重算）"
	FeaturesSource = "tdx-history-minute-batch"
	// RawRetentionDays 原始分时留存的交易日数（含当天）。
	RawRetentionDays = 10
	// 2026-12-08 实测：单连接每只约 13 ms，4 条连接并发 200 只不到 1 秒，全市场一天 24–80 秒；留足余量。
	featuresBudget = 10 * time.Minute
	featuresBatch  = 100
	featuresConns  = 4
)

// FeatureRow 一只股票一天的分时特征。分钟序号：09:31 为 1，10:00 为 30，11:30 为 120，13:01 为 121，14:30 为 210，15:00 为 240。
// 百分数 3.5 表示 3.5%。价在分时图上取每分钟价，不是 1 分钟 K 的最高最低。
type FeatureRow struct {
	Code              string   `json:"code"`
	HighMinute        int      `json:"high_minute"`
	LowMinute         int      `json:"low_minute"`
	CloseFromHighPct  float64  `json:"close_from_high_pct"`
	First30Pct        float64  `json:"first30_pct"`
	Last30Pct         float64  `json:"last30_pct"`
	AboveAvgShare     *float64 `json:"above_avg_share,omitempty"`
	Last30VolumeShare *float64 `json:"last30_volume_share,omitempty"`
}

// FeatureDay 一个交易日的全市场分时特征。Requested 为当天有成交、请求了分时的股票数。
// Failed 为所在批次没取到（连不上等），下次重取；Missing 为来源当天没有完整 240 点分时的（盘中停牌、通达信空包等），
// 是数据事实，重取也不会变。Failed 为空就是完整的一天，不按覆盖率门槛判断。
type FeatureDay struct {
	Date      string       `json:"date"`
	Requested int          `json:"requested"`
	Rows      []FeatureRow `json:"rows"`
	Missing   []string     `json:"missing,omitempty"`
	Failed    []string     `json:"failed,omitempty"`
}

const (
	minuteFirst30 = 30  // 10:00
	minuteLast30  = 210 // 14:30
)

// DeriveFeatures 由一只股票当天完整的 240 个分时点算出分时特征；点数不对返回 false。
func DeriveFeatures(code string, points []TDXHistoryPoint) (FeatureRow, bool) {
	if len(points) != minuteLast30+minuteFirst30 {
		return FeatureRow{}, false
	}
	row := FeatureRow{Code: code}
	high, low := points[0], points[0]
	var volume, lateVolume float64
	above := 0
	for _, p := range points {
		if p.Price > high.Price {
			high = p
		}
		if p.Price < low.Price {
			low = p
		}
		volume += float64(p.Volume)
		if p.Seq > minuteLast30 {
			lateVolume += float64(p.Volume)
		}
		if p.Price > p.VendorAvg+1e-8 {
			above++
		}
	}
	row.HighMinute, row.LowMinute = high.Seq, low.Seq
	last := points[len(points)-1]
	row.CloseFromHighPct = round4(100 * (last.Price/high.Price - 1))
	row.First30Pct = round4(100 * (points[minuteFirst30-1].Price/points[0].Price - 1))
	row.Last30Pct = round4(100 * (last.Price/points[minuteLast30-1].Price - 1))
	// 供应商均价须落在当天分时高低之间才拿来比（个别品种的均价口径不同）。
	if last.VendorAvg >= low.Price*0.99 && last.VendorAvg <= high.Price*1.01 {
		row.AboveAvgShare = ptr(round4(100 * float64(above) / float64(len(points))))
	}
	if volume > 0 {
		row.Last30VolumeShare = ptr(round4(100 * lateVolume / volume))
	}
	return row, true
}

func round4(v float64) float64 { return math.Round(v*1e4) / 1e4 }
func ptr(v float64) *float64   { return &v }

// featuresProvider 当天有成交的股票按代码排序、每 100 只一批，4 条连接并发取历史分时；每批原始返回解析通过后才留存。
// 单只没有完整分时记为缺失，不让整批失败；连不上整批记为失败、不留存，下次重取。
type featuresProvider struct {
	cache    resolve.RawCache
	universe func(context.Context, string) ([]string, error)
	fetch    func(context.Context, []string, string) ([]byte, error)
}

func (featuresProvider) Name() string { return FeaturesSource }

func (featuresProvider) Supports(req resolve.Request) (resolve.Capability, bool) {
	return resolve.Capability{Priority: 1, Timeout: featuresBudget, OfflineCache: true}, req.Settlement == resolve.Settled
}

type featuresBatchResult struct {
	rows    []FeatureRow
	missing []string
	err     error
}

func (p featuresProvider) Fetch(ctx context.Context, req resolve.Request) (FeatureDay, resolve.Meta, error) {
	day := req.Key.Date
	ctx, fetched := resolve.WithFetchRecord(ctx)
	codes, err := p.universe(ctx, day)
	if err != nil {
		return FeatureDay{}, resolve.Meta{}, fmt.Errorf("%s 当日股票名单：%w", day, err)
	}
	var batches [][]string
	for start := 0; start < len(codes); start += featuresBatch {
		batches = append(batches, codes[start:min(start+featuresBatch, len(codes))])
	}
	results := make([]featuresBatchResult, len(batches))
	var work errgroup.Group
	work.SetLimit(featuresConns)
	for i, batch := range batches {
		work.Go(func() error {
			results[i] = p.fetchBatch(ctx, batch, day)
			return nil
		})
	}
	_ = work.Wait()
	out := FeatureDay{Date: day, Requested: len(codes), Rows: []FeatureRow{}}
	var firstErr error
	for i, r := range results {
		if r.err != nil {
			firstErr = cmp.Or(firstErr, r.err)
			out.Failed = append(out.Failed, batches[i]...)
			continue
		}
		out.Rows = append(out.Rows, r.rows...)
		out.Missing = append(out.Missing, r.missing...)
	}
	if len(out.Rows) == 0 && firstErr != nil {
		return FeatureDay{}, resolve.Meta{}, firstErr
	}
	return out, resolve.Meta{Provider: FeaturesSource, AsOf: day, FetchedAt: fetched.Latest()}, nil
}

func (p featuresProvider) fetchBatch(ctx context.Context, batch []string, day string) featuresBatchResult {
	if err := ctx.Err(); err != nil {
		return featuresBatchResult{err: err}
	}
	key := day + ":" + strings.Join(batch, ",")
	body, cached, err := p.cache.GetVerified(ctx, FeaturesSource, day, key, true, func(ctx context.Context) ([]byte, error) {
		return p.fetch(ctx, batch, day)
	})
	var replies map[string]proto.GetHistoryMinuteTimeDataReply
	if err == nil {
		err = json.Unmarshal(body, &replies)
	}
	if err == nil && len(replies) != len(batch) {
		err = fmt.Errorf("通达信历史分时批量返回 %d 只，请求 %d 只", len(replies), len(batch))
	}
	if err != nil {
		return featuresBatchResult{err: err}
	}
	if !cached {
		_ = p.cache.Keep(ctx, FeaturesSource, day, key, body)
	}
	var r featuresBatchResult
	for _, code := range batch {
		reply, ok := replies[code]
		if !ok {
			return featuresBatchResult{err: fmt.Errorf("通达信历史分时批量缺少 %s", code)}
		}
		points, err := tdxHistoryPoints(reply, code, day)
		row, derived := FeatureRow{}, false
		if err == nil {
			row, derived = DeriveFeatures(code, points)
		}
		if derived {
			r.rows = append(r.rows, row)
		} else {
			r.missing = append(r.missing, code)
		}
	}
	return r
}

// tdxTradedStocks 当天通达信盘后日线里有成交的 A 股（指数、停牌除外）。
func tdxTradedStocks(ctx context.Context, day string) ([]string, error) {
	rows, err := sources.TDXDay(ctx, day, true)
	if err != nil {
		return nil, err
	}
	var codes []string
	for _, r := range rows {
		code, kind, ok := contract.ClassifyCode(r.Market + r.Code)
		if ok && kind == contract.KindStock && r.Volume > 0 && r.Close > 0 {
			codes = append(codes, code)
		}
	}
	slices.Sort(codes)
	codes = slices.Compact(codes)
	if len(codes) == 0 {
		return nil, fmt.Errorf("%s 通达信日线没有有成交的股票", day)
	}
	return codes, nil
}

// FeaturesSpec 分时特征的数据集定义（采集按它的定稿延迟排期）。
func FeaturesSpec() resolve.DatasetSpec[FeatureDay] {
	return resolve.DatasetSpec[FeatureDay]{
		ID: FeaturesDataset, Basis: FeaturesBasis, FinalizeAfter: finalizeAfter, Budget: featuresBudget,
		Validate: func(_ resolve.Request, v FeatureDay) resolve.Verdict {
			verdict := resolve.Verdict{Usable: len(v.Rows) > 0, Complete: len(v.Failed) == 0}
			if verdict.Usable && !verdict.Complete {
				verdict.Issues = []contract.Issue{{Code: "minute_features_gap", Severity: contract.SeverityWarn,
					Detail: fmt.Sprintf("分时特征 %d 只所在批次未取到，下次重取；已取到 %d/%d 只", len(v.Failed), len(v.Rows), v.Requested)}}
			}
			return verdict
		},
	}
}

// NewFeaturesResolver 供测试替换名单与取数。
func NewFeaturesResolver(clock resolve.Clock, store resolve.Store,
	universe func(context.Context, string) ([]string, error), fetch func(context.Context, []string, string) ([]byte, error)) *resolve.Resolver[FeatureDay] {
	if universe == nil {
		universe = tdxTradedStocks
	}
	if fetch == nil {
		fetch = market.FetchTDXHistoryMinuteBatch
	}
	p := featuresProvider{cache: resolve.RawCache{Store: store, Now: clock.Now}, universe: universe, fetch: fetch}
	return resolve.New(FeaturesSpec(), clock, store, 0, p)
}

var (
	featuresMu      sync.Mutex
	currentFeatures *resolve.Resolver[FeatureDay]
)

func featuresResolver() *resolve.Resolver[FeatureDay] {
	featuresMu.Lock()
	defer featuresMu.Unlock()
	if currentFeatures == nil {
		currentFeatures = NewFeaturesResolver(resolve.SystemClock(), sources.Cache().Store, nil, nil)
	}
	return currentFeatures
}

// UseFeatures 替换特征解析器并返回还原函数（测试用；nil 恢复默认）。
func UseFeatures(r *resolve.Resolver[FeatureDay]) func() {
	featuresMu.Lock()
	old := currentFeatures
	currentFeatures = r
	featuresMu.Unlock()
	return func() { featuresMu.Lock(); currentFeatures = old; featuresMu.Unlock() }
}

// Features 取某个已收盘交易日的全市场分时特征：本地有同公式版本的就直接用，否则用本地或在线的历史分时现算并存下。
func Features(ctx context.Context, day string) resolve.Envelope[FeatureDay] {
	return featuresResolver().Resolve(ctx, resolve.Key{Date: day})
}

// FeaturesCached 只用本地得到某日特征（不联网），复盘读历史与采集判断是否已取齐用；Status 为 ok 才是完整的一天。
func FeaturesCached(ctx context.Context, day string) (resolve.Envelope[FeatureDay], bool) {
	env, ok := featuresResolver().Cached(ctx, resolve.Key{Date: day})
	return env, ok && env.HasValue()
}

// PruneRawBefore 删掉早于 before 的原始分时；特征不受影响。
func PruneRawBefore(ctx context.Context, before string) (int64, error) {
	return resolve.RawCache{Store: featuresResolver().Store}.PruneBefore(ctx, FeaturesSource, before)
}

// Package universe 是证券名单数据集：沪深京 A 股的代码、名称、市场，每个交易日一份。
// 来源是扶摇全市场名单（有 Key 时）与通达信代码表（market.FetchUniverseFrom）；收盘定稿后存库，断网时用最近一份存档并写明日期。
// 不再退回本地 tushare_stock_basic 表或静态名单文件——那些依赖用户自己的环境。
package universe

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

const (
	DatasetID = "universe.day"
	Basis     = "沪深京 A 股证券名单（代码、名称、市场）；沪深京齐全且不少于 4000 只"

	fallbackDays = 10 // 在线取不到时，往回找最近一份存档的交易日数
)

// Spec 名单一天内变化很少：盘中 30 分钟内复用同一份；收盘定稿后存库。
// Budget 必须明显短于 quotes provider 的 15 秒超时，避免通达信 TCP 卡住时把上游行情预算耗尽、连存档兜底都来不及。
func Spec() resolve.DatasetSpec[[]market.UniverseSecurity] {
	return resolve.DatasetSpec[[]market.UniverseSecurity]{
		ID: DatasetID, Basis: Basis,
		FinalizeAfter: 10 * time.Minute,
		LiveTTL:       func(resolve.Phase) time.Duration { return 30 * time.Minute },
		Budget:        8 * time.Second,
		Validate: func(_ resolve.Request, list []market.UniverseSecurity) resolve.Verdict {
			v := market.ValidateUniverse(list)
			verdict := resolve.Verdict{Usable: v.ValidCount > 0, Complete: v.Complete}
			if !v.Complete {
				verdict.Issues = []contract.Issue{{Code: "incomplete_universe", Severity: contract.SeverityWarn, Detail: v.Note}}
			}
			return verdict
		},
	}
}

type provider struct {
	name   string
	prio   int
	usable func() bool // 需要 Key 的来源没配 Key 时不参与
	fetch  func(context.Context, string) ([]market.UniverseSecurity, error)
}

func (p provider) Name() string { return p.name }

// Supports 名单来源只给当前名单：只接今天（最近交易日），过去的日子只读存档。
func (p provider) Supports(req resolve.Request) (resolve.Capability, bool) {
	return resolve.Capability{Priority: p.prio, Timeout: 8 * time.Second},
		req.Key.Subject == "" && req.Age == 0 && (p.usable == nil || p.usable())
}

func (p provider) Fetch(ctx context.Context, _ resolve.Request) ([]market.UniverseSecurity, resolve.Meta, error) {
	if resolve.Offline(ctx) {
		return nil, resolve.Meta{}, resolve.ErrNotCached
	}
	list, err := p.fetch(ctx, p.name)
	return list, resolve.Meta{Provider: p.name}, err
}

// NewResolver 扶摇全市场名单（配了 Key 才参与，HTTPS 约 1 秒）在前，通达信代码表（TCP，代理环境下易超时）在后。
func NewResolver(clock resolve.Clock, store resolve.Store, fetch func(context.Context, string) ([]market.UniverseSecurity, error)) *resolve.Resolver[[]market.UniverseSecurity] {
	return resolve.New(Spec(), clock, store, 0,
		provider{name: market.UniverseSourceFuyao, prio: 1, fetch: fetch,
			usable: func() bool { return market.ProviderAPIKey(market.ProviderKeyFuyao) != "" }},
		provider{name: market.UniverseSourceTDX, prio: 2, fetch: fetch},
	)
}

var (
	mu      sync.Mutex
	current *resolve.Resolver[[]market.UniverseSecurity]
)

func defaultResolver() *resolve.Resolver[[]market.UniverseSecurity] {
	mu.Lock()
	defer mu.Unlock()
	if current == nil {
		current = NewResolver(resolve.SystemClock(), sources.Cache().Store, market.FetchUniverseFrom)
	}
	return current
}

// Use 替换当前解析器（测试用），返回还原函数。
func Use(r *resolve.Resolver[[]market.UniverseSecurity]) func() {
	mu.Lock()
	old := current
	current = r
	mu.Unlock()
	return func() { mu.Lock(); current = old; mu.Unlock() }
}

// Get returns the current complete universe, the latest complete archive, or a partial preview with a gap note.
func Get(ctx context.Context) (list []market.UniverseSecurity, note string, err error) {
	r := defaultResolver()
	clk := r.Clock.ForContext(ctx)
	day, err := clk.LatestDay()
	if err != nil {
		return nil, "", err
	}
	env := r.Resolve(ctx, resolve.Key{Date: day})
	if env.Status == contract.StatusOK && len(env.Value) > 0 {
		return env.Value, "", nil
	}
	reason := resolve.IssueText(env.Issues)
	if reason == "" {
		reason = "当日证券名单未取得完整结果"
	}
	days, _ := clk.TradingDaysBack(day, fallbackDays)
	stored, _ := r.Stored(context.WithoutCancel(ctx), days)
	for _, d := range days { // TradingDaysBack 从近到远
		if e, ok := stored[d]; ok && e.Status == contract.StatusOK && len(e.Value) > 0 {
			return e.Value, fmt.Sprintf("按 %s 存档的证券名单取行情，可能缺少近期变动。%s", d, reason), nil
		}
	}
	if env.Status == contract.StatusPartial && len(env.Value) > 0 {
		return env.Value, reason, nil
	}
	return nil, "", fmt.Errorf("证券名单未取到：%s", reason)
}

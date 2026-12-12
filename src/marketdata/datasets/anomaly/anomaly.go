// Package anomaly 是盘口异动流数据集：东财 push2ex getAllStockChanges 的实时异动。
//
// 取代旧 data.StockChangesApi 的裸 HTTP 重试链：来源顺序、超时、熔断、盘中缓存、失败回退全部交给
// resolve.Resolver。解析器接入 sources.Cache().Store：盘中按节流间隔落 IntradayDraft 草稿，
// 重启或断网时仍可回退当日最近一次成功快照（stale），绝不伪装成空表。
package anomaly

import (
	"context"
	"sync"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

const (
	// DatasetID 定稿库里的数据集名（本数据集不写定稿库，仅作解析器身份与 Key）。
	DatasetID = "anomaly.changes"

	// Basis 口径：随结果透传给前端与模型。
	Basis = "盘中东财 push2ex getAllStockChanges 实时异动流（最新一页，按类型过滤）；失败回退当日最近一次成功快照并标 stale，不伪装成空表"

	// SourceEastmoney 复用四池的东财 push2ex 来源名，共享同一个熔断器。
	SourceEastmoney = market.ProviderEastmoney
)

// Change 一条盘口异动（字段与旧 data.StockChangeItem 对齐，前端/模型同一份口径）。
type Change struct {
	Time       string  `json:"time"`
	Code       string  `json:"code"`
	Name       string  `json:"name"`
	Market     int     `json:"market"`
	ChangeType int     `json:"changeType"`
	TypeName   string  `json:"typeName"`
	Volume     int64   `json:"volume"`
	Price      float64 `json:"price"`
	ChangeRate float64 `json:"changeRate"`
	Amount     float64 `json:"amount"`
	Industry   string  `json:"industry"`
	Concept    string  `json:"concept"`
}

// Snapshot 某交易日的最新一页异动流。
type Snapshot struct {
	Date string   `json:"date"`
	Rows []Change `json:"rows"`
}

// Spec 异动流数据集声明——口径、缓存、预算、校验只写这一次。
// 异动是事件流：盘中允许保存同日草稿，收盘后仍可读当日观测。
func Spec() resolve.DatasetSpec[Snapshot] {
	return resolve.DatasetSpec[Snapshot]{
		ID:        DatasetID,
		Basis:     Basis,
		DraftOnly: true,
		LiveTTL:   func(resolve.Phase) time.Duration { return 10 * time.Second },
		Budget:    12 * time.Second,
		Validate:  validate,
		Empty: func(req resolve.Request) Snapshot {
			return Snapshot{Date: req.Key.Date}
		},
	}
}

// validate 日期必须对得上请求交易日；成功回包（哪怕 0 条）都算可用，0 条是「确实没有」。
func validate(req resolve.Request, snap Snapshot) resolve.Verdict {
	if snap.Date != req.Key.Date {
		return resolve.Verdict{Issues: []contract.Issue{{Code: "date_mismatch", Severity: contract.SeverityError,
			Detail: "来源日期 " + snap.Date + " 与请求交易日 " + req.Key.Date + " 不符"}}}
	}
	return resolve.Verdict{Usable: true, Complete: len(snap.Rows) > 0, Empty: len(snap.Rows) == 0}
}

// ---------------------------------------------------------------- 解析器单例

var (
	mu      sync.Mutex
	current *resolve.Resolver[Snapshot]
)

// NewResolver 组装异动流解析器（生产与测试共用一套组装逻辑），复用 sources.Cache().Store 以支持盘中草稿与重启恢复。
func NewResolver(clock resolve.Clock, get market.JSONGetter) *resolve.Resolver[Snapshot] {
	return resolve.New(Spec(), clock, sources.Cache().Store, 0, eastmoneyProvider{get: get, clock: clock})
}

func defaultResolver() *resolve.Resolver[Snapshot] {
	mu.Lock()
	defer mu.Unlock()
	if current == nil {
		current = NewResolver(resolve.SystemClock(), market.SourceJSONGet)
	}
	return current
}

// Use 替换解析器（测试用），返回还原函数。
func Use(r *resolve.Resolver[Snapshot]) func() {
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

// Changes 取最新交易日的实时异动流。changeTypes 空时按默认全集；返回带五态的信封。
func Changes(ctx context.Context, changeTypes []int, pageIndex, pageSize int) resolve.Envelope[Snapshot] {
	return defaultResolver().Resolve(ctx, resolve.Key{Params: paramsKey(changeTypes, pageIndex, pageSize)})
}

// ChangesWith 用指定 Getter 与时钟解析（测试与显式端点注入用），同样走 resolve 熔断和回退。
func ChangesWith(ctx context.Context, clock resolve.Clock, get market.JSONGetter, changeTypes []int, pageIndex, pageSize int) resolve.Envelope[Snapshot] {
	r := NewResolver(clock, get)
	return r.Resolve(ctx, resolve.Key{Params: paramsKey(changeTypes, pageIndex, pageSize)})
}

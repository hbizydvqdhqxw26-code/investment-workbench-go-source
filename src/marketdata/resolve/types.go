// Package resolve 是观澜取数层的统一解析器：所有数据集按同一个算法决定「从哪取、取不到怎么办、能不能定稿」。
//
// 业务代码只做两件事：声明 DatasetSpec、实现 Provider。优先级、缓存、超时、熔断、定稿、补数、五态
// 全部在这里完成。设计依据：docs/取数层重构方案.md；约束：仓库根 AGENTS.md。
package resolve

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
)

// Key 定位一份数据：数据集 + 主体（代码/板块，全市场为空）+ 交易日 + 规范化参数。
type Key struct {
	Dataset string `json:"dataset"`
	Subject string `json:"subject,omitempty"`
	Date    string `json:"date"` // YYYY-MM-DD；解析前可为空（表示最新）
	Params  string `json:"params,omitempty"`
}

func (k Key) String() string {
	return strings.Join([]string{k.Dataset, k.Subject, k.Date, k.Params}, "|")
}

// Verdict 是 Validator 对一份结果的结论。
type Verdict struct {
	Usable   bool // 能不能返回给用户（false = 当作这个源失败）
	Complete bool // 能不能定稿（只有完整结果才写成 finalized）
	Empty    bool // 来源确认「确实没有」
	Issues   []contract.Issue
}

// Meta 由 Provider 随数据一起返回。
type Meta struct {
	Provider  string // 实际命中的源（可细化，如 "eastmoney-push2ex+ths-limit_up_pool"）
	AsOf      string
	FetchedAt string
	Issues    []contract.Issue
}

// Capability 是 Provider 对某个 Key 的能力声明，路由只看这里，不在业务代码里写源顺序。
type Capability struct {
	Priority     int           // 越小越优先
	Timeout      time.Duration // 单源超时（0 = 用数据集预算）
	Pace         time.Duration // 补数时两次请求的最小间隔（东财类 WAF 源必须 ≥1s）
	OfflineCache bool          // Fetch 严格遵守 resolve.Offline(ctx)：离线时只读本地 RawCache，绝不联网
}

// Request 是解析器交给 Provider 的上下文：已经解析好的交易日、定稿状态、距今交易日数与本地自然日。
type Request struct {
	Key           Key
	Settlement    Settlement
	Phase         Phase
	Age           int    // 距今交易日数（今天=0）
	LatestSession bool   // Key.Date is the latest trading session for a SessionSnapshot dataset.
	Today         string // 解析器当前上海自然日（YYYY-MM-DD），纯本地时钟计算，不触发网络日历
}

// Provider 一个上游来源。Supports 不得发网络请求。
type Provider[T any] interface {
	Name() string
	Supports(req Request) (Capability, bool)
	Fetch(ctx context.Context, req Request) (T, Meta, error)
}

// DatasetSpec 数据集声明：口径、定稿时刻、缓存、预算、校验全部写在这里，且只写这一次。
type DatasetSpec[T any] struct {
	ID                 string
	Basis              string                    // 口径说明（透传给前端与模型）
	SessionSnapshot    bool                      // Unversioned snapshots fetched across local dates are previews.
	DraftOnly          bool                      // No settled records. Persist only same-day live drafts.
	FinalizeAfter      time.Duration             // 收盘后多久可以定稿
	LiveTTL            func(Phase) time.Duration // 今日未定稿数据的缓存时长
	DraftWriteInterval time.Duration             // 同一 Key 的异步草稿写入最小间隔，默认 15 秒
	SettledPartialTTL  time.Duration             // 可选：收盘日仅拿到 partial 时的短暂冷却，防止盘后轮询空打上游；到期或 WithFresh/Backfill 时重试升级
	Budget             time.Duration             // 一次回源请求的总预算
	Lead               time.Duration             // 主源超过多久未返回就并行启动备源（对冲）
	Validate           func(req Request, value T) Verdict
	// Prefer 在同一轮在线对冲都只拿到 partial 结果时，决定 candidate 是否优于当前后备（可选）。
	Prefer func(req Request, candidate, current T) bool
	Merge  func(req Request, prev, next T) T // 可选：收盘日重取/补算时把同日已确认字段合并进新结果，避免补到新字段却丢掉旧档已有字段
	Empty  func(req Request) T               // 非交易日 / 未开盘时的「确实没有」值
}

func (s DatasetSpec[T]) ttl(p Phase) time.Duration {
	if s.LiveTTL == nil {
		return 30 * time.Second
	}
	return s.LiveTTL(p)
}

func (s DatasetSpec[T]) budget() time.Duration {
	if s.Budget <= 0 {
		return 10 * time.Second
	}
	return s.Budget
}

// Attempt 记录一个候选源这次的表现，排障先看它。
type Attempt = contract.Attempt

// Layer 数据来自哪一层。
const (
	LayerLive   = "live"
	LayerFrozen = "frozen"
	LayerMemo   = "memo"
	LayerStale  = "stale-cache"
)

// Envelope 解析结果：值 + 五态 + 出处 + 结构化问题 + 尝试记录。
type Envelope[T any] struct {
	Key       Key              `json:"key"`
	Value     T                `json:"value"`
	Status    string           `json:"status"`
	Provider  string           `json:"provider,omitempty"`
	Basis     string           `json:"basis,omitempty"`
	AsOf      string           `json:"as_of,omitempty"`
	FetchedAt string           `json:"fetched_at,omitempty"`
	Layer     string           `json:"layer,omitempty"`
	Issues    []contract.Issue `json:"issues,omitempty"`
	Tried     []Attempt        `json:"tried,omitempty"`
}

// HasValue 是否带回了可用的值（ok / partial / stale）。
func (e Envelope[T]) HasValue() bool {
	return e.Status == contract.StatusOK || e.Status == contract.StatusPartial || e.Status == contract.StatusStale
}

func issue(code, severity, format string, args ...any) contract.Issue {
	return contract.Issue{Code: code, Severity: severity, Detail: fmt.Sprintf(format, args...)}
}

// IssueText 把问题拼成一句给人看的话（仅用于兼容旧的 Note 字段）。
func IssueText(issues []contract.Issue) string {
	parts := make([]string, 0, len(issues))
	for _, it := range issues {
		if it.Severity == contract.SeverityInfo || it.Detail == "" {
			continue
		}
		parts = append(parts, it.Detail)
	}
	return strings.Join(parts, "；")
}

package contract

// 五态（C01–C12）与结构化问题：状态进 Status，原因进 Issues，前端不再对说明文字做正则判断。

const (
	StatusOK          = "ok"          // 数据完整可信
	StatusEmpty       = "empty"       // 来源确认「确实没有」（非交易日、当天无涨停……）
	StatusPartial     = "partial"     // 有数据但缺项（某池失败、历史不足……），缺什么写在 Issues
	StatusStale       = "stale"       // 在线全失败，返回的是旧值
	StatusUnavailable = "unavailable" // 什么都没有
)

const (
	SeverityInfo  = "info"  // 口径说明，不算缺失（例：已覆盖上市日）
	SeverityWarn  = "warn"  // 缺项或降级，数据仍可用
	SeverityError = "error" // 该项不可用
)

// Issue 一条结构化问题。Code 稳定可判断；Detail 给人看，可随时改写。
type Issue struct {
	Code     string `json:"code"`
	Severity string `json:"severity"`
	Detail   string `json:"detail,omitempty"`
}

// Attempt 记录来源本次取数的结果和耗时。
type Attempt struct {
	Provider string `json:"provider"`
	Outcome  string `json:"outcome"`
	Detail   string `json:"detail,omitempty"`
	Millis   int64  `json:"ms"`
}

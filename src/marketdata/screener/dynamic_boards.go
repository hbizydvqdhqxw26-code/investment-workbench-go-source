package screener

// DynamicBoardEventKind 动态板块成员变动类型。
type DynamicBoardEventKind string

const (
	DynamicBoardEventEnter DynamicBoardEventKind = "enter"
	DynamicBoardEventExit  DynamicBoardEventKind = "exit"
)

// DynamicBoardMember 动态板块当前已确认的在池成员。
type DynamicBoardMember struct {
	Code       string   `json:"code"`
	Name       string   `json:"name"`
	EnteredAt  string   `json:"enteredAt"`
	EnterDate  string   `json:"enterDate"`
	EnterPrice *float64 `json:"enterPrice,omitempty"`
	LastPrice  *float64 `json:"lastPrice,omitempty"`
	ChangePct  *float64 `json:"changePct,omitempty"`
	HitReasons []string `json:"hitReasons,omitempty"`
}

// DynamicBoardEvent 单条入池/出池变动事件。
type DynamicBoardEvent struct {
	ID         string                `json:"id"`
	BoardID    string                `json:"boardId"`
	BoardName  string                `json:"boardName"`
	Kind       DynamicBoardEventKind `json:"kind"`
	Code       string                `json:"code"`
	Name       string                `json:"name"`
	TradeDate  string                `json:"tradeDate"`
	At         string                `json:"at"`
	Price      *float64              `json:"price,omitempty"`
	ChangePct  *float64              `json:"changePct,omitempty"`
	HitReasons []string              `json:"hitReasons,omitempty"`
	Settled    bool                  `json:"settled,omitempty"`
}

// DynamicBoardState 单个动态板块的持久化成员状态与最近变动事件（与板块配置同文件原子提交）。
type DynamicBoardState struct {
	BoardID          string                        `json:"boardId"`
	BoardName        string                        `json:"boardName"`
	SpecHash         string                        `json:"specHash"`
	BaselineSpecHash string                        `json:"baselineSpecHash,omitempty"` // Members 对应的规则指纹
	LastAppliedAsOf  string                        `json:"lastAppliedAsOf,omitempty"`  // 已确认成员使用的数据时点
	LastTargetDate   string                        `json:"lastTargetDate,omitempty"`   // 最近尝试的目标日，用于同日补算
	LastEvalAt       string                        `json:"lastEvalAt,omitempty"`
	LastDataStatus   string                        `json:"lastDataStatus,omitempty"`
	LastSettledDate  string                        `json:"lastSettledDate,omitempty"`
	SettledSpecHash  string                        `json:"settledSpecHash,omitempty"`
	Members          map[string]DynamicBoardMember `json:"members"`
	RecentEvents     []DynamicBoardEvent           `json:"recentEvents,omitempty"`
}

// DynamicBoardsDocument is the on-disk document. State can be decoded separately
// when a read-only consumer needs to recover intact boards from a damaged file.
type DynamicBoardsDocument[State any] struct {
	Version             int              `json:"version"`
	BuiltInSyncVersion  int              `json:"builtInSyncVersion,omitempty"`
	LegacyStateMigrated bool             `json:"legacyStateMigrated,omitempty"`
	Boards              []ScreenSpec     `json:"boards"`
	States              map[string]State `json:"states,omitempty"`
}

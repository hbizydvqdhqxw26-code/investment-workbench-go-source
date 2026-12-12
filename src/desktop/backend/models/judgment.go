package models

import "time"

// 判断卡与次日对账（R-WB-205 / R-WB-206 / R-WB-269 / R-WB-284，WB-STAGE4-JUDGMENT-CARD-SETTLE-20261111-01）。
//
// 三段式：
//   - JudgmentCandidate：AI 产出的候选卡，初始状态 candidate，未获用户确认前不进正式账本；
//   - JudgmentRecord：用户确认后冻结的判断，只追加、不更新（DB 触发器拒绝 UPDATE/DELETE），
//     更正只能以 SupersedesID 追加新版本；
//   - JudgmentSettlement：到期交易日按固定题面程序结算的结果与 Brier 误差，单独一张表，
//     不写回冻结记录。

// JudgmentCandidate AI 提议的候选判断卡。
type JudgmentCandidate struct {
	ID        uint      `json:"id" gorm:"primarykey"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`

	CandidateID string `json:"candidateId" gorm:"size:40;uniqueIndex"`
	SessionID   string `json:"sessionId" gorm:"size:64;index"`
	RequestID   string `json:"requestId" gorm:"size:64"`

	// Target 固定题面的观察对象：个股按 C02 归一（sh|sz|bj + 6 位），板块题面写板块名，
	// 全市场写 market。
	Target     string `json:"target" gorm:"size:40"`
	TargetName string `json:"targetName" gorm:"size:60"`

	// Thesis 核心驱动假设；Invalidation 反面证伪条件（什么情况算错）。
	Thesis       string `json:"thesis" gorm:"type:text"`
	Invalidation string `json:"invalidation" gorm:"type:text"`

	// PropositionKind 固定题面枚举（程序可结算），Proposition 是人读题面原文。
	// Threshold 是题面的阈值参数（涨跌幅为百分数，价格为元，家数为整数）。
	PropositionKind string  `json:"propositionKind" gorm:"size:40"`
	Proposition     string  `json:"proposition" gorm:"type:text"`
	Threshold       float64 `json:"threshold"`

	// P 独立主观概率，0.00–1.00。
	P float64 `json:"p"`

	// AsOf 生成时点（C01 合法形态）；SettleDate 到期交易日（生成时按交易日历求下一交易日）。
	AsOf       string `json:"asOf" gorm:"size:19"`
	SettleDate string `json:"settleDate" gorm:"size:10;index"`

	// EvidenceRefs 输入证据引用（JSON 字符串数组：archive_id 或组件快照摘要）。
	EvidenceRefs string `json:"evidenceRefs" gorm:"type:text"`

	// Status candidate | frozen | discarded。
	Status string `json:"status" gorm:"size:20;index;default:candidate"`
	// FrozenRecordID 冻结后指向 JudgmentRecord.RecordID。
	FrozenRecordID string `json:"frozenRecordId" gorm:"size:40;index"`
}

// JudgmentRecord 冻结判断账本。只追加，不更新：修正看法时以 SupersedesID 追加新版本，
// 原记录字节与 ContentSHA256 保持不变。
type JudgmentRecord struct {
	ID        uint      `json:"id" gorm:"primarykey"`
	CreatedAt time.Time `json:"createdAt"`

	RecordID string `json:"recordId" gorm:"size:40;uniqueIndex"`
	// SupersedesID 被本条更正的记录 id；首版为空。Version 沿更正链递增（首版 1）。
	SupersedesID string `json:"supersedesId" gorm:"size:40;index"`
	Version      int    `json:"version"`

	CandidateID string `json:"candidateId" gorm:"size:40;index"`
	SessionID   string `json:"sessionId" gorm:"size:64;index"`
	RequestID   string `json:"requestId" gorm:"size:64"`

	Target     string `json:"target" gorm:"size:40"`
	TargetName string `json:"targetName" gorm:"size:60"`

	Thesis       string `json:"thesis" gorm:"type:text"`
	Invalidation string `json:"invalidation" gorm:"type:text"`

	PropositionKind string  `json:"propositionKind" gorm:"size:40"`
	Proposition     string  `json:"proposition" gorm:"type:text"`
	Threshold       float64 `json:"threshold"`

	P float64 `json:"p"`

	AsOf       string `json:"asOf" gorm:"size:19"`
	SettleDate string `json:"settleDate" gorm:"size:10;index"`

	EvidenceRefs string `json:"evidenceRefs" gorm:"type:text"`

	// ContentSHA256 冻结字段（不含本行 id 与时间戳）的 sha256：更正前后原记录字节不变的证据。
	ContentSHA256 string `json:"contentSha256" gorm:"size:64"`
}

// JudgmentSettlement 一张冻结判断在到期交易日的程序结算结果。
// 只用于 JudgmentRecord；结算重算覆盖本表，不改冻结记录。
type JudgmentSettlement struct {
	ID        uint      `json:"id" gorm:"primarykey"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`

	RecordID   string `json:"recordId" gorm:"size:40;uniqueIndex"`
	SettleDate string `json:"settleDate" gorm:"size:10;index"`

	// Outcome hit | miss | pending | unresolvable。pending 表示未到结算日或行情未就绪；
	// unresolvable 表示到期仍拿不到可判定数据（停牌、缺数据）。
	Outcome string `json:"outcome" gorm:"size:20;index"`
	// Observed 程序观测值（JSON：题面 kind、阈值、实际值、数据源与时点）。
	Observed string `json:"observed" gorm:"type:text"`
	Reason   string `json:"reason" gorm:"size:500"`

	// Brier (p - y)^2，仅 hit/miss 有值；pending/unresolvable 为 null。
	Brier *float64 `json:"brier"`

	// DataAsOf 评分所用数据的时点（结算日收盘）；DataProvider 数据来源。
	DataAsOf     string     `json:"dataAsOf" gorm:"size:19"`
	DataProvider string     `json:"dataProvider" gorm:"size:60"`
	EvaluatedAt  *time.Time `json:"evaluatedAt"`
}

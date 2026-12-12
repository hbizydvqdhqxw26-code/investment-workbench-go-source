package models

import "time"

// WbFetchArchive 一次侧栏取数的本地归档（R-WB-157 / WB-AI-FETCH-STORE-GO）。
//
// 每条对应 wbFinish 收口发出的一份正文。payload 是逐字节原样保存的那份正文，
// sha256 对它算；状态原样保存（ok/empty/unavailable/error 不互换）。
// 同工具 + 同参数 + 同一时点桶的再次调用先查这张表，命中就不再打外部接口。
type WbFetchArchive struct {
	ID uint `gorm:"primaryKey" json:"id"`
	// Tool / ArgsKey / Bucket 是复用的查询键：同工具、同参数（规范化后取 sha256）、同一时点桶。
	Tool    string `gorm:"index:idx_wb_fetch_lookup,priority:1;size:64" json:"tool"`
	ArgsKey string `gorm:"index:idx_wb_fetch_lookup,priority:2;size:64" json:"args_key"`
	Bucket  string `gorm:"index:idx_wb_fetch_lookup,priority:3;size:64" json:"bucket"`
	// Args 是规范化后的参数 JSON（键排序、去空白），供人看与排重。
	Args string `gorm:"type:text" json:"args"`
	// SessionID 归档所属的侧栏会话（WB-CTX-WINDOW-PAGINATION-GO-20261111-01）：
	// 续读与按 id 读回只允许本会话自己的归档，跨会话不串读。
	SessionID  string `gorm:"index;size:128" json:"session_id"`
	AsOf       string `gorm:"index;size:32" json:"as_of"`
	Source     string `gorm:"size:128" json:"source"`
	Projection string `gorm:"size:64" json:"projection"`
	Status     string `gorm:"index;size:16" json:"status"`
	Error      string `gorm:"size:512" json:"error"`
	FetchedAt  string `gorm:"size:32" json:"fetched_at"`
	Bytes      int    `json:"bytes"`
	SHA256     string `gorm:"size:64" json:"sha256"`
	// Payload 发给模型的那份正文全文（超长不裁；读回时按同一份分页实现切页）。
	Payload   string    `gorm:"type:text" json:"payload"`
	CreatedAt time.Time `json:"created_at"`
}

func (WbFetchArchive) TableName() string { return "wb_fetch_archive" }

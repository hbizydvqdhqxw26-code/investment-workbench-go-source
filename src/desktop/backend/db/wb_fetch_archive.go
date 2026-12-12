package db

// wb_fetch_archive.go — 侧栏取数归档的读写与保留策略（R-WB-157 / WB-AI-FETCH-STORE-GO）。
//
// 归档是旁路：任何一次读写失败都只返回错误给调用方去记 warning，不能影响取数本身。

import (
	"time"
)

// 保留策略（自定）：行数、字节、天数三个上限，任一超过就删最旧的，从不删最新的。
const (
	WbFetchArchiveMaxRows  = 2000
	WbFetchArchiveMaxBytes = 32 << 20 // 32 MiB
	WbFetchArchiveMaxAge   = 30 * 24 * time.Hour
)

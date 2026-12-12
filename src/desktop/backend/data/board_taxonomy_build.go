package data

// 行业板块目录的**构建**入口（联网、opt-in）。运行时不走这里：运行时读 `board_taxonomy.json`。
//
// 构建规则（R-WB-128 / WB-BOARD-TAXONOMY-GO）：
//  1. 东财 clist `fs=m:90+t:2` 分页枚举全部行业板块（实测 total=496），不用 GetAllBKCodes（只回 128 条）。
//  2. 每个板块取 1 只成分股，同时拿到该板块的成分股家数（total）。
//  3. 对样本股查 F10 `RPT_F10_CORETHEME_BOARDTYPE`（**不带 IS_PRECISE 过滤**），
//     取 BOARD_RANK ∈ {1,2,3} 的行——同一只股票的三行就是它在行业树里的那条链：
//     rank1 无父，rank2 的父 = rank1，rank3 的父 = rank2。
//  4. 拿不到样本/链条的板块记进 unknown 并写明原因，不猜。

import (
	"context"
	"sync/atomic"
	"time"
)

// BoardTaxonomyBuildOptions 构建参数（零值走默认）。
type BoardTaxonomyBuildOptions struct {
	Concurrency     int           // 并发板块数，默认 3
	PerRequestDelay time.Duration // 每次请求后的节流，默认 60ms
	Timeout         time.Duration // 单请求超时，默认 20s
	Logf            func(format string, args ...any)
}

// BoardTaxonomyBuildSummary 构建过程的统计（回执要用）。
type BoardTaxonomyBuildSummary struct {
	Boards     int                    `json:"boards"`
	Requests   int64                  `json:"requests"`
	Duration   time.Duration          `json:"duration"`
	Unknown    []BoardTaxonomyUnknown `json:"unknown"`
	RankCounts map[int]int            `json:"rank_counts"`
}

type boardBrief struct {
	Code string
	Name string
}

// boardTaxonomyFetcher 把 HTTP 取数抽出来，方便测试替换（真实构建才用默认实现）。
type boardTaxonomyFetcher interface {
	ListIndustryBoards(ctx context.Context) ([]boardBrief, error)
	BoardSample(ctx context.Context, bkCode string) (sample string, stockCount int, err error)
	F10Chain(ctx context.Context, secucode string) ([]taxonomyChainRow, error)
}

type taxonomyChainRow struct {
	Code string
	Name string
	Rank int
}

// ---------------------------------------------------------------- 真实取数实现

var boardTaxonomyRequests int64

func requestCount() int64 { return atomic.LoadInt64(&boardTaxonomyRequests) }

type liveBoardTaxonomyFetcher struct {
	timeout time.Duration
	delay   time.Duration
}

type clistIndustryResp struct {
	Data struct {
		Total int `json:"total"`
		Diff  []struct {
			F12 string `json:"f12"`
			F14 string `json:"f14"`
		} `json:"diff"`
	} `json:"data"`
}

type f10BoardTypeResp struct {
	Result *struct {
		Data []struct {
			NewBoardCode string `json:"NEW_BOARD_CODE"`
			BoardName    string `json:"BOARD_NAME"`
			BoardRank    int    `json:"BOARD_RANK"`
		} `json:"data"`
	} `json:"result"`
	Success bool   `json:"success"`
	Message string `json:"message"`
}

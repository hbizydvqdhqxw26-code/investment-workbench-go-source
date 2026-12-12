package data

// 池子快照：东财 push2ex 四池（涨停/炸板/跌停/昨涨停）+ 同花顺涨停原因。
// 供「短线情绪」「涨停池」「连板天梯」共用同一份取数与口径，组件不各拉一套。
//
// 取数已迁到统一解析器（backend/datasets/pools + backend/resolve）：来源顺序、定稿、缓存、
// 补数、五态都在那里；这里只保留对外签名。口径与来源限制见 datasets/pools/providers.go。

import (
	"context"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/pools"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
)

type (
	PoolStock    = market.PoolStock
	PoolCounts   = market.PoolCounts
	PoolSnapshot = market.PoolSnapshot
	LadderStep   = market.LadderStep
	LadderDay    = market.LadderDay
	PromotionRow = market.PromotionRow
)

const (
	poolProviderEastmoney = market.ProviderEastmoney
	poolProviderBoth      = market.ProviderBoth
)

// GetPoolSnapshot 池子快照入口。date 为空取最近交易日，指定日期（YYYYMMDD / YYYY-MM-DD）只取该日。
func GetPoolSnapshot(date string) PoolSnapshot {
	return pools.Snapshot(context.Background(), date)
}

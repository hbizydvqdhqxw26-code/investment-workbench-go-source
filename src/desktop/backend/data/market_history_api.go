package data

import (
	"context"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/breadth"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
)

type BreadthHistoryDay = market.BreadthHistoryDay
type BreadthHistory = market.BreadthHistory

// GetBreadthHistory 获取最近的定稿日，默认 10 天、最多 30 天。
func GetBreadthHistory(days int) BreadthHistory {
	if days <= 0 {
		days = 10
	}
	return breadth.History(context.Background(), "", min(days, 30))
}

package data

import (
	"context"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/minute"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
)

const MinuteSparkLimit = market.MinuteSparkLimit

type MinuteSparks = market.MinuteSparks

// GetMinuteSparks 自选小分时：读「当日分时」数据集（datasets/minute），与大盘温度同一份来源顺序。
func GetMinuteSparks(codes []string) MinuteSparks {
	return minute.Sparks(context.Background(), codes)
}

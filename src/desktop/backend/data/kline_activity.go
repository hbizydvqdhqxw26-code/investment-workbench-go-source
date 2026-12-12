package data

import (
	"math"
	"strconv"
	"strings"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
)

func kLineNonnegative(raw string) (float64, bool) {
	value, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	return value, err == nil && !math.IsNaN(value) && !math.IsInf(value, 0) && value >= 0
}

// K 线的活动字段允许真零，缺值不能变成零。
func kLineActivityField(raw string) string {
	if _, ok := kLineNonnegative(raw); !ok {
		return ""
	}
	return strings.TrimSpace(raw)
}

func tdxStockKLineAdjustment(flag string) string {
	switch strings.ToLower(strings.TrimSpace(flag)) {
	case "none", "0":
		return "none"
	case "hfq":
		return "hfq"
	default:
		return "qfq"
	}
}

func stockDayVolumeUnit(source, code string) string {
	switch source {
	case "tdx", "tdx-mac", tdxDailyCacheSource, tdxOnlineStockDaySource, "sina":
		return "shares"
	case "eastmoney":
		return "hands"
	case "tencent":
		if strings.HasPrefix(code, "sh688") || strings.HasPrefix(code, "sh689") {
			return "shares"
		}
		return "hands"
	}
	return ""
}

const (
	tdxDailyCacheSource     = "tdx-cache"
	tdxOnlineStockDaySource = "tdx-online"
)

// 单根原始 K 线有同源精确股数和成交额时才计算均价。
// 报价精度为分，容许 OHLC 自身四舍五入产生的一个价格刻度。
func stockDayAvgPrice(row KLineData) string {
	shares, gotShares := kLineNonnegative(row.Volume)
	amount, gotAmount := kLineNonnegative(row.Amount)
	low, gotLow := kLineNonnegative(row.Low)
	high, gotHigh := kLineNonnegative(row.High)
	if row.VolumeUnit != "shares" || !gotShares || !gotAmount || !gotLow || !gotHigh ||
		shares <= 0 || amount <= 0 || low <= 0 || high < low {
		return ""
	}
	avg := amount / shares
	if math.IsInf(avg, 0) || avg < low-0.01 || avg > high+0.01 {
		return ""
	}
	return strconv.FormatFloat(avg, 'f', -1, 64)
}

// 只整理已经选出的日线，不改变价格优先级，不把另一来源的活动数据并进来。
func prepareStockDayActivity(result *KLineSourceResult, code, klt, requestedAdjust string) {
	if result == nil || result.Data == nil || klt != "101" {
		return
	}
	stock, stockOKKind, stockOK := contract.ClassifyCode(code)
	stockOK = stockOK && stockOKKind == contract.KindStock
	if !stockOK {
		return
	}
	if result.Adjustment == "" {
		switch result.Source {
		case "tdx-mac", "tdx":
			result.Adjustment = tdxStockKLineAdjustment(requestedAdjust)
		case "eastmoney":
			switch eastMoneyAdjustFromFlag(requestedAdjust) {
			case "0":
				result.Adjustment = "none"
			case "1":
				result.Adjustment = "qfq"
			case "2":
				result.Adjustment = "hfq"
			}
		case "sina":
			result.Adjustment = "none"
		}
	}
	for i := range *result.Data {
		row := &(*result.Data)[i]
		row.VolumeUnit = stockDayVolumeUnit(result.Source, stock)
		row.Volume = kLineActivityField(row.Volume)
		row.Amount = kLineActivityField(row.Amount)
		row.TurnoverRate = kLineActivityField(row.TurnoverRate)
		if volume, gotVolume := kLineNonnegative(row.Volume); gotVolume && volume > 0 {
			if amount, gotAmount := kLineNonnegative(row.Amount); gotAmount && amount == 0 {
				row.Amount = ""
			}
		}
		if result.Source == "tdx" {
			// 普通通达信用当前公司信息中的流通盘补算整段，不能当作历史逐日换手率。
			row.TurnoverRate = ""
		}
		if result.Source == "tencent" {
			// 腾讯日线尾随字段没有通用成交额语义。
			row.Amount = ""
		}
		if result.Adjustment != "none" {
			continue
		}
		row.RawOpen, row.RawHigh, row.RawLow, row.RawClose = row.Open, row.High, row.Low, row.Close
		if result.Source == "tdx" || result.Source == "tdx-mac" {
			row.AvgPrice = stockDayAvgPrice(*row)
		}
	}
}

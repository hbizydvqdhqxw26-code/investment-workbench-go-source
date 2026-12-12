package exrights

import (
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	kline "github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/kline/raw"
)

const BackwardBasis = "后复权（等比）：不复权日线按截至当根的全部除权因子倒数累乘，上市首根乘数为 1；成交量、成交额不复权，缺因子保留实际成交价"

// Backward takes ascending raw bars from the start of trading. A price after
// an unpriced event is blank while its unadjusted OHLC remains available.
func Backward(bars []kline.Bar, events []Event) ([]kline.Bar, []contract.Issue) {
	if len(bars) == 0 {
		return nil, nil
	}
	factors, gaps, issues := adjustmentFactors(bars, events)
	if factors == nil {
		return nil, issues
	}
	cut := len(bars)
	for _, gap := range gaps {
		cut = min(cut, gap.at)
		issues = append(issues, gap.issue(bars[gap.at].Day, "起", "后复权"))
	}
	out := make([]kline.Bar, len(bars))
	mult := 1.0
	for i, bar := range bars {
		if i >= cut {
			out[i] = blankAdjustedPrice(bar)
			continue
		}
		mult /= factors[i]
		out[i] = scaleBar(bar, mult)
	}
	return out, shareReformIssue(bars[0].Day, bars[len(bars)-1].Day, issues)
}

func blankAdjustedPrice(bar kline.Bar) kline.Bar {
	bar = scaleBar(bar, 1)
	bar.Open, bar.High, bar.Low, bar.Close = "", "", "", ""
	return bar
}

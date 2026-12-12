package market

import (
	"fmt"
	"math"
	"testing"
)

// 分位的分母是「实际可用样本数」（metric_position.go PercentileOf：/ len(hist)），不是常量 PositionWindow。
// 历史只有 235 天时按 235 算；超过 250 天时只取最近 250 天。
func TestPositionDenominatorIsActualSampleCount(t *testing.T) {
	hist := func(n int) []DatedValue {
		out := make([]DatedValue, n)
		for i := range out {
			// 日期从近到远递减，值 0..n-1
			out[i] = DatedValue{Date: fmt.Sprintf("2025-%02d-%02d", 1+i/28, 1+i%28), Value: float64(i)}
		}
		return out
	}
	v := 100.5 // 比 0..100 共 101 个值大
	pos := PositionOf(&v, "", hist(235), "2099-01-01", "", "close")
	want := 101.0 / 235 * 100
	if pos.Samples != 235 || pos.Pct == nil || math.Abs(*pos.Pct-want) > 1e-9 {
		t.Fatalf("235 samples: samples=%d pct=%v want %.4f", pos.Samples, pos.Pct, want)
	}
	pos = PositionOf(&v, "", hist(300), "2099-01-01", "", "close")
	if pos.Samples != PositionWindow {
		t.Fatalf("window must cap at %d, got %d", PositionWindow, pos.Samples)
	}
}

package market

import "testing"

func TestMSBreadthBinIndex(t *testing.T) {
	cases := []struct {
		pct      float64
		up, down bool
		want     int
	}{
		{10, true, false, 0},   // 涨停优先于涨幅
		{-10, false, true, 10}, // 跌停优先于跌幅
		{10, false, false, 1},
		{7.01, false, false, 1},
		{7, false, false, 2},
		{5.01, false, false, 2},
		{5, false, false, 3},
		{2.01, false, false, 3},
		{2, false, false, 4},
		{0.01, false, false, 4},
		{0, false, false, 5},
		{-0.01, false, false, 6},
		{-2, false, false, 6},
		{-2.01, false, false, 7},
		{-5, false, false, 7},
		{-5.01, false, false, 8},
		{-7, false, false, 8},
		{-7.01, false, false, 9},
	}
	for _, c := range cases {
		if got := msBreadthBinIndex(c.pct, c.up, c.down); got != c.want {
			t.Errorf("msBreadthBinIndex(%v, up=%v, down=%v) = %d, want %d", c.pct, c.up, c.down, got, c.want)
		}
	}
}

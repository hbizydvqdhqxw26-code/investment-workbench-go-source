package market

import (
	"testing"

	"github.com/tidwall/gjson"
)

func tpf(v float64) *float64 { return &v }
func tpi(v int) *int         { return &v }

func TestPoolLadder(t *testing.T) {
	zt := []PoolStock{
		{Name: "甲", BoardCount: tpi(1)},
		{Name: "乙", BoardCount: tpi(1)},
		{Name: "丙", BoardCount: tpi(2)},
		{Name: "丁", BoardCount: tpi(4)},
		{Name: "戊", BoardCount: nil}, // 没有连板数的不进天梯
	}
	steps := PoolLadder(zt)
	if len(steps) != 3 {
		t.Fatalf("steps = %d, want 3 (缺 3 板就不补)", len(steps))
	}
	want := []struct {
		boards, count int
	}{{1, 2}, {2, 1}, {4, 1}}
	for i, w := range want {
		if steps[i].Boards != w.boards || steps[i].Count != w.count {
			t.Errorf("step %d = %+v, want boards=%d count=%d", i, steps[i], w.boards, w.count)
		}
	}
	if steps[0].Names[0] != "甲" || steps[0].Names[1] != "乙" {
		t.Errorf("step0 names = %v", steps[0].Names)
	}
}

func TestPoolPromotion(t *testing.T) {
	yzt := []PoolStock{
		{Name: "a", PrevBoard: tpi(1), ChangePct: tpf(10), Price: tpf(11), LimitPrice: tpf(11)},
		{Name: "b", PrevBoard: tpi(1), ChangePct: tpf(-2), Price: tpf(9.8), LimitPrice: tpf(11)},
		{Name: "c", PrevBoard: tpi(1), ChangePct: tpf(3), Price: tpf(10.3), LimitPrice: tpf(11)},
		{Name: "d", PrevBoard: tpi(1), ChangePct: tpf(0), Price: tpf(10), LimitPrice: tpf(11)},
		{Name: "e", PrevBoard: tpi(2), ChangePct: tpf(9.99), Price: tpf(20), LimitPrice: tpf(20)},
		{Name: "f", PrevBoard: nil, ChangePct: tpf(5), Price: tpf(6), LimitPrice: tpf(7)},
	}
	rows := poolPromotion(yzt)
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(rows))
	}
	r1 := rows[0]
	if r1.PrevBoard != 1 || r1.Total != 4 || r1.Promoted != 1 {
		t.Errorf("row1 = %+v", r1)
	}
	if r1.Rate != 25 {
		t.Errorf("rate = %v, want 25", r1.Rate)
	}
	if r1.AvgChange != 2.75 { // (10-2+3+0)/4
		t.Errorf("avg = %v, want 2.75", r1.AvgChange)
	}
	if r1.RedRate != 50 { // 10 和 3 两只红盘
		t.Errorf("red = %v, want 50", r1.RedRate)
	}
	if rows[1].PrevBoard != 2 || rows[1].Rate != 100 {
		t.Errorf("row2 = %+v", rows[1])
	}
}

func TestPoolCounts(t *testing.T) {
	zt := []PoolStock{
		{Name: "甲", BoardCount: tpi(1), Price: tpf(10), LimitPrice: tpf(10), ChangePct: tpf(10)},
		{Name: "乙", BoardCount: tpi(1)},
		{Name: "丙", BoardCount: tpi(2)},
		{Name: "丁", BoardCount: tpi(3)},
	}
	zb := []PoolStock{{Name: "x"}, {Name: "y"}}
	yzt := []PoolStock{
		{PrevBoard: tpi(1), ChangePct: tpf(10), Price: tpf(11), LimitPrice: tpf(11)},
		{PrevBoard: tpi(1), ChangePct: tpf(-1), Price: tpf(9.9), LimitPrice: tpf(11)},
	}
	c := poolCounts(zt, zb, nil, yzt)
	if c.ZT != 4 || c.ZB != 2 || c.DT != 0 || c.YZT != 2 {
		t.Errorf("counts = %+v", c)
	}
	if c.LianBan != 2 || c.MaxBoard != 3 || len(c.MaxNames) != 1 || c.MaxNames[0] != "丁" {
		t.Errorf("ladder counts = %+v", c)
	}
	if c.SealRate < 66.66 || c.SealRate > 66.67 || c.BreakRate < 33.33 || c.BreakRate > 33.34 {
		t.Errorf("seal/break = %v/%v", c.SealRate, c.BreakRate)
	}
	if c.YRate != 50 || c.YAvgChange != 4.5 || c.YRedRate != 50 {
		t.Errorf("yesterday = %+v", c)
	}
}

func TestPoolSealTime(t *testing.T) {
	if got := poolSealTime(gjson.Parse(`92500`)); got != "09:25:00" {
		t.Errorf("seal time = %q", got)
	}
	if got := poolSealTime(gjson.Parse(`0`)); got != "" {
		t.Errorf("zero = %q", got)
	}
}

func TestParsePoolW2DownFields(t *testing.T) {
	for _, raw := range []string{`{"c":"600001","oc":3,"days":2}`, `{"c":"600001","zbc":3,"oc":9,"days":2}`} {
		got := parsePool("DT", gjson.Parse("["+raw+"]").Array())[0]
		if got.SealBreaks == nil || *got.SealBreaks != 3 || got.BoardCount == nil || *got.BoardCount != 2 {
			t.Fatalf("%+v", got)
		}
	}
}

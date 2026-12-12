package capability

import "testing"

func TestFlowBucketOf(t *testing.T) {
	index := map[string]int{}
	for i, clock := range flowLineClocks() {
		index[clock] = i
	}
	cases := []struct {
		snap string
		want string
		ok   bool
	}{
		{"2026-11-17 09:30:20", "09:35", true}, // 开盘第一下的值归第一格
		{"2026-11-17 09:35:00", "09:35", true},
		{"2026-11-17 09:35:20", "09:40", true},
		{"2026-11-17 10:02:00", "10:05", true},
		{"2026-11-17 11:30:00", "11:30", true},
		{"2026-11-17 11:45:00", "", false}, // 午休：上午收盘值，不另画一格
		{"2026-11-17 12:59:00", "", false},
		{"2026-11-17 13:00:10", "13:05", true},
		{"2026-11-17 15:00:00", "15:00", true},
		{"2026-11-17 15:00:30", "15:00", true}, // 收盘后的终值归 15:00
		{"2026-11-17 18:37:20", "15:00", true},
		{"2026-11-17 08:50:00", "", false}, // 开盘前是上一交易日的累计值
	}
	for _, c := range cases {
		i, ok := FlowBucketOf(c.snap, index)
		if ok != c.ok {
			t.Fatalf("%s 是否落在竞价窗内：want %v got %v", c.snap, c.ok, ok)
		}
		if ok && flowLineClocks()[i] != c.want {
			t.Fatalf("%s 归格：want %s got %s", c.snap, c.want, flowLineClocks()[i])
		}
	}
}

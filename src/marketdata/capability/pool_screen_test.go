package capability

// 池子命名筛选的自测（WB-STAGE2-POOL-SCREEN-20261111-01）：
//   - contracts/pool_presets.json 与 Go 注册表逐项一致（改口径先改契约，再同步两端）；
//   - contracts/pool_screen_vectors.json 的人机共用样例逐条跑通（SC-04/SC-05）；
//   - 缺数走 unavailable、命中 0 家走 empty；过滤条件先校验后取数；
//   - 烂板持续时长跨午休不计；历史池子按交易日落盘、保留 30 份、先读盘再联网。

import (
	"encoding/json"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

const poolContractsDir = "../contracts"

func readPoolContract(t *testing.T, name string, v any) {
	t.Helper()
	path := filepath.Join(poolContractsDir, name)
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读契约 %s：%v", path, err)
	}
	if err := json.Unmarshal(b, v); err != nil {
		t.Fatalf("解析契约 %s：%v", path, err)
	}
}

func tpi(v int) *int { return &v }

func screenCodes(rows []ScreenRow) []string {
	codes := make([]string, 0, len(rows))
	for _, row := range rows {
		codes = append(codes, row.Code)
	}
	return codes
}

// TestPoolPresetContractMatchesGo 契约是唯一清单：名字、批次、口径、依赖、可过滤字段与运算符都逐项比对。
func TestPoolPresetContractMatchesGo(t *testing.T) {
	var c struct {
		Presets       []ScreenPreset `json:"presets"`
		FilterFields  []ScreenField  `json:"filter_fields"`
		Ops           []string       `json:"ops"`
		ThemeGrouping struct {
			Split    []string `json:"split"`
			Fallback string   `json:"fallback"`
		} `json:"theme_grouping"`
	}
	readPoolContract(t, "pool_presets.json", &c)
	if len(c.Presets) != 9 {
		t.Fatalf("契约里有 %d 个预设，首批 6 + 第二批 3 应为 9", len(c.Presets))
	}
	batch1, batch2 := 0, 0
	for _, p := range c.Presets {
		switch p.Batch {
		case 1:
			batch1++
		case 2:
			batch2++
		}
	}
	if batch1 != 6 || batch2 != 3 {
		t.Errorf("批次分布 = %d/%d，应为首批 6、第二批 3", batch1, batch2)
	}
	got := PoolScreenPresetList()
	if !reflect.DeepEqual(got.Presets, c.Presets) {
		t.Errorf("presets 与契约不一致\n契约：%+v\n实现：%+v", c.Presets, got.Presets)
	}
	if !reflect.DeepEqual(got.Fields, c.FilterFields) {
		t.Errorf("filter_fields 与契约不一致\n契约：%+v\n实现：%+v", c.FilterFields, got.Fields)
	}
	if !reflect.DeepEqual(got.Ops, c.Ops) {
		t.Errorf("ops 与契约不一致\n契约：%v\n实现：%v", c.Ops, got.Ops)
	}
	if !reflect.DeepEqual(got.ThemeSplit, c.ThemeGrouping.Split) || got.ThemeFallback != c.ThemeGrouping.Fallback {
		t.Errorf("题材分组与契约不一致：split=%v fallback=%q", got.ThemeSplit, got.ThemeFallback)
	}

	// 过滤字段的单位必须取自 C04 的 units.json 词表（空串表示时刻/文本，不带单位）。
	var units struct {
		Vocabulary []string `json:"vocabulary"`
	}
	readPoolContract(t, filepath.Join("vectors", "units.json"), &units)
	known := map[string]bool{"": true}
	for _, u := range units.Vocabulary {
		known[u] = true
	}
	for _, f := range got.Fields {
		if !known[f.Unit] {
			t.Errorf("字段 %s 的单位 %q 不在 units.json 词表里", f.Name, f.Unit)
		}
	}
	t.Logf("契约：%d 个预设（首批 %d、第二批 %d）、%d 个过滤字段", len(c.Presets), batch1, batch2, len(c.FilterFields))
}

type screenVectorCase struct {
	Preset string      `json:"preset"`
	Note   string      `json:"note"`
	Query  ScreenQuery `json:"query"`
	Status string      `json:"status"`
	Total  int         `json:"total"`
	Codes  []string    `json:"codes"`
}

type screenVectorFile struct {
	BaseDate  string                         `json:"base_date"`
	Snapshots map[string]market.PoolSnapshot `json:"snapshots"`
	Ladder    LadderHistory                  `json:"ladder"`
	Cases     []screenVectorCase             `json:"cases"`
}

func loadScreenVectors(t *testing.T) screenVectorFile {
	t.Helper()
	var f screenVectorFile
	readPoolContract(t, "pool_screen_vectors.json", &f)
	if len(f.Cases) < 15 {
		t.Fatalf("样例只有 %d 条，至少 15 条", len(f.Cases))
	}
	return f
}

// installScreenStub 把取数深口换成样例快照；历史目录指向临时目录，跑完恢复原函数。
func installScreenStub(t *testing.T, f screenVectorFile) {
	t.Helper()
	usePrevMetricCalendar(t)
	prevSnap := poolScreenSnapshot
	prevLadder := poolScreenLadder
	poolScreenSnapshot = func(date string) market.PoolSnapshot {
		key := date
		if key == "" {
			key = f.BaseDate
		}
		if snap, ok := f.Snapshots[key]; ok {
			return snap
		}
		return market.PoolSnapshot{Date: key, Errors: map[string]string{"ZT": "样例没有准备 " + key + " 的快照"}}
	}
	poolScreenLadder = func(time.Time, []string) LadderHistory { return f.Ladder }
	t.Cleanup(func() {
		poolScreenSnapshot = prevSnap
		poolScreenLadder = prevLadder
	})
}

// TestScreenPoolVectors 人机共用样例：Go 这一端逐条跑，前端 mock 用同一个文件。
func TestScreenPoolVectors(t *testing.T) {
	f := loadScreenVectors(t)
	installScreenStub(t, f)
	for i, c := range f.Cases {
		got := ScreenPool(c.Query)
		label := c.Preset
		if label == "" {
			label = "自定义：" + c.Query.Pool
		}
		if got.Status != c.Status {
			t.Errorf("第 %d 条 %s（%s）状态 = %s，应 %s；原因：%s", i+1, label, c.Note, got.Status, c.Status, got.Reason)
			continue
		}
		if got.Total != c.Total {
			t.Errorf("第 %d 条 %s 基数 = %d，应 %d", i+1, label, got.Total, c.Total)
		}
		if codes := screenCodes(got.Rows); !reflect.DeepEqual(codes, c.Codes) {
			t.Errorf("第 %d 条 %s 命中 = %v，应 %v", i+1, label, codes, c.Codes)
		}
	}
	t.Logf("共用样例：%d 条全部跑通", len(f.Cases))
}

// TestScreenPoolWhy 命中依据要能解释「为什么是它」：天梯写最高板与出现日，烂板写持续秒数。
func TestScreenPoolWhy(t *testing.T) {
	f := loadScreenVectors(t)
	installScreenStub(t, f)

	ladder := ScreenPool(ScreenQuery{Preset: "最近多板", Date: "2026-11-11"})
	if ladder.Status != statusOKName || len(ladder.Rows) == 0 {
		t.Fatalf("最近多板 = %s / %d 行：%s", ladder.Status, len(ladder.Rows), ladder.Reason)
	}
	top := ladder.Rows[0]
	if top.Code != "000003" {
		t.Fatalf("最高板应是 000003，得到 %s", top.Code)
	}
	if v, _ := top.Why["max_boards"].(int); v != 3 {
		t.Errorf("000003 的 max_boards = %#v，应 3", top.Why["max_boards"])
	}
	if dates, _ := top.Why["hit_dates"].([]string); !reflect.DeepEqual(dates, []string{"20261110", "20261111"}) {
		t.Errorf("000003 的 hit_dates = %#v，应 [20261110 20261111]", top.Why["hit_dates"])
	}

	rotten := ScreenPool(ScreenQuery{Preset: "昨日烂板", Date: "2026-11-11"})
	if rotten.Status != statusOKName || len(rotten.Rows) != 1 {
		t.Fatalf("昨日烂板 = %s / %d 行：%s", rotten.Status, len(rotten.Rows), rotten.Reason)
	}
	if v, _ := rotten.Rows[0].Why["seal_seconds"].(int); v != 7200 {
		t.Errorf("烂板持续秒数 = %#v，应 7200（10:00→13:30 扣午休 90 分钟）", rotten.Rows[0].Why["seal_seconds"])
	}
}

// TestScreenPoolUnavailable 缺数据不装成「没有」：每种缺法都要有具体原因。
func TestScreenPoolUnavailable(t *testing.T) {
	usePrevMetricCalendar(t)
	prevSnap := poolScreenSnapshot
	prevLadder := poolScreenLadder
	poolScreenSnapshot = func(date string) market.PoolSnapshot {
		if date == "" {
			return market.PoolSnapshot{Date: "20261111", ZT: []market.PoolStock{{Code: "000001"}},
				YZT:    []market.PoolStock{{Code: "000002", PrevBoard: tpi(1)}},
				Errors: map[string]string{"YZT": "源超时"}}
		}
		return market.PoolSnapshot{Date: date, Errors: map[string]string{"ZT": "源超时", "ZB": "源超时", "YZT": "源超时"}}
	}
	poolScreenLadder = func(time.Time, []string) LadderHistory {
		return LadderHistory{Errors: map[string]string{"trade_dates": "没有可用日历"}}
	}
	t.Cleanup(func() {
		poolScreenSnapshot = prevSnap
		poolScreenLadder = prevLadder
	})

	cases := []struct {
		name  string
		query ScreenQuery
		want  string
	}{
		{"未知预设", ScreenQuery{Preset: "不存在的预设", Date: "2026-11-11"}, "清单里没有这个预设"},
		{"没有任何条件", ScreenQuery{Date: "2026-11-11"}, "要至少给出 preset 或 filters"},
		{"昨涨停池缺数", ScreenQuery{Preset: "昨日涨停", Date: "2026-11-11"}, "昨涨停池未取到"},
		{"坏日期", ScreenQuery{Preset: "昨日涨停", Date: "2026-13-40"}, "日期解析失败"},
		{"历史日缺数", ScreenQuery{Preset: "昨日炸板", Date: "2026-11-11"}, "池子历史"},
		{"天梯缺日历", ScreenQuery{Preset: "最近多板", Date: "2026-11-11"}, "连板天梯"},
		{"未知过滤字段", ScreenQuery{Pool: "zt", Date: "2026-11-11", Filters: []ScreenFilter{{Field: "市值", Op: ">=", Value: 1}}}, "不能按这个字段过滤"},
		{"未知运算符", ScreenQuery{Pool: "zt", Date: "2026-11-11", Filters: []ScreenFilter{{Field: "price", Op: "~", Value: 1}}}, "不支持的运算符"},
		{"数字取到文本", ScreenQuery{Pool: "zt", Date: "2026-11-11", Filters: []ScreenFilter{{Field: "price", Op: ">=", Value: "abc"}}}, "取值要是数字"},
		{"文本用大小比较", ScreenQuery{Pool: "zt", Date: "2026-11-11", Filters: []ScreenFilter{{Field: "reason", Op: ">", Value: "机器人"}}}, "文本字段只支持"},
		{"时刻取到数字", ScreenQuery{Pool: "zt", Date: "2026-11-11", Filters: []ScreenFilter{{Field: "first_seal", Op: ">=", Value: 93000}}}, "HH:MM:SS"},
		{"不支持的池", ScreenQuery{Pool: "xx", Date: "2026-11-11", Filters: []ScreenFilter{{Field: "price", Op: ">=", Value: 1}}}, "不支持的池"},
	}
	for _, c := range cases {
		got := ScreenPool(c.query)
		if got.Status != statusUnavailableName {
			t.Errorf("%s：状态 = %s，应 unavailable", c.name, got.Status)
			continue
		}
		if !strings.Contains(got.Reason, c.want) {
			t.Errorf("%s：原因 = %q，应包含 %q", c.name, got.Reason, c.want)
		}
		if len(got.Rows) != 0 {
			t.Errorf("%s：unavailable 不该带 %d 行", c.name, len(got.Rows))
		}
	}
}

// TestSealHoldSeconds 首封到末封的持续交易时长：跨午休（11:30–13:00）不计。
func TestSealHoldSeconds(t *testing.T) {
	cases := []struct {
		first, last string
		want        int
		ok          bool
	}{
		{"09:30:00", "10:40:00", 4200, true},
		{"10:00:00", "13:30:00", 7200, true}, // 3.5 小时扣午休 90 分钟
		{"11:20:00", "11:40:00", 600, true},  // 其中 10 分钟落在午休
		{"11:20:00", "13:10:00", 1200, true}, // 上午 10 分钟 + 下午 10 分钟
		{"13:00:00", "13:10:00", 600, true},  // 午休边界之后
		{"09:30", "10:00", 1800, true},       // 缺秒也认
		{"", "10:00:00", 0, false},
		{"10:00:00", "09:00:00", 0, false}, // 末封早于首封
		{"25:00:00", "26:00:00", 0, false},
	}
	for _, c := range cases {
		got, ok := sealHoldSeconds(c.first, c.last)
		if ok != c.ok || (ok && got != c.want) {
			t.Errorf("sealHoldSeconds(%q, %q) = %d, %v；应 %d, %v", c.first, c.last, got, ok, c.want, c.ok)
		}
	}
}

func TestScreenPoolPartialLadderUsesOnlyRequestedWindow(t *testing.T) {
	usePrevMetricCalendar(t)
	prev := poolScreenLadder
	t.Cleanup(func() { poolScreenLadder = prev })
	poolScreenLadder = func(session time.Time, dates []string) LadderHistory {
		if session.Format("20060102") != "20261110" || !reflect.DeepEqual(dates, []string{"20261104", "20261105", "20261106", "20261109", "20261110"}) {
			t.Fatalf("historical window = %s / %v", session, dates)
		}
		return LadderHistory{
			FetchedAt: "16:02:00",
			Days: []market.LadderDay{
				{Date: "20261111", Steps: []market.LadderStep{{Boards: 9, Codes: []string{"000007"}}}},
				{Date: "20261109", Layer: "frozen", Provider: "eastmoney-push2ex", FetchedAt: "2026-11-09 15:30:02",
					Steps: []market.LadderStep{{Boards: 3, Codes: []string{"000003"}, Names: []string{"甲"}}}},
				{Date: "20261106", Layer: "live", Provider: "eastmoney-push2ex", FetchedAt: "2026-11-10 16:00:00"},
			},
			Errors: map[string]string{"20261110": "档案损坏", "20261111": "窗口外忽略"},
		}
	}
	got := ScreenPool(ScreenQuery{Preset: "最近多板", Date: "20261110"})
	if got.Status != statusPartialName || got.Date != "20261109" || got.AsOf != "2026-11-09" ||
		len(got.Errors) != 3 || got.Errors["20261110"] != "档案损坏" ||
		len(got.Inputs) != 2 || got.Inputs[0].Date != "20261106" || got.Inputs[1].FetchedAt != "2026-11-09 15:30:02" ||
		got.Layer != "" || got.FetchedAt != "" || got.Provider != "eastmoney-push2ex" ||
		!reflect.DeepEqual(screenCodes(got.Rows), []string{"000003"}) {
		t.Fatalf("partial screen: %+v", got)
	}
	got = ScreenPool(ScreenQuery{Preset: "最近多板", Date: "20261110", Filters: []ScreenFilter{{Field: "price", Op: ">", Value: 0}}})
	if got.Status != statusPartialName || len(got.Rows) != 0 || len(got.Errors) != 3 {
		t.Fatalf("zero known hits are still partial: %+v", got)
	}
}

func TestScreenPoolHistoricalLadderUsesActualSnapshots(t *testing.T) {
	f := screenVectorFile{Snapshots: map[string]market.PoolSnapshot{
		"20261105": {Date: "20261105", ZT: []market.PoolStock{}},
		"20261106": {Date: "20261106", ZT: []market.PoolStock{}},
		"20261109": {Date: "20261109", ZT: []market.PoolStock{}},
		"20261110": {Date: "20261110", ZT: []market.PoolStock{}},
		"20261111": {Date: "20261111", Layer: "frozen", Provider: "eastmoney-push2ex",
			FetchedAt: "2026-11-11 15:30:01", ZT: []market.PoolStock{{Code: "000001", BoardCount: tpi(2)}}},
	}}
	installScreenStub(t, f)
	poolScreenLadder = screenLadderForSessions
	got := ScreenPool(ScreenQuery{Preset: "最近多板", Date: "20261111"})
	if got.Status != statusOKName || got.Date != "20261111" || len(got.Inputs) != 5 ||
		got.Inputs[4].Provider != "eastmoney-push2ex" || got.Inputs[4].FetchedAt != "2026-11-11 15:30:01" ||
		!reflect.DeepEqual(screenCodes(got.Rows), []string{"000001"}) {
		t.Fatalf("historical snapshots: %+v", got)
	}
}

func TestPoolScreenRejectsPriorDayForToday(t *testing.T) {
	usePrevMetricCalendar(t)
	old := poolScreenSnapshot
	poolScreenSnapshot = func(string) market.PoolSnapshot {
		return market.PoolSnapshot{Date: "20261110", ZT: []market.PoolStock{{Code: "600001"}}}
	}
	t.Cleanup(func() { poolScreenSnapshot = old })
	got := ScreenPool(ScreenQuery{Pool: "zt", Date: "2026-11-11", Filters: []ScreenFilter{{Field: "board_count", Op: ">=", Value: 1}}})
	if got.Status != statusUnavailableName || !strings.Contains(got.Reason, "不一致") || len(got.Rows) > 0 {
		t.Fatalf("筛选接受了前日快照：%+v", got)
	}
}

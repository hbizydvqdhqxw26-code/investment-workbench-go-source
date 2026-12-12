//go:build live

package market

import (
	"testing"
)

// TestBKConstituentsLiveMetrics 真实抓一次板块成分：同一次回包里对照源字段（f9/f23）
// 与出口（pe/pb），选 PE 与 PB 明显不同的股票打印，证明 pe 取的是 f9、pb 取的是 f23。
func TestBKConstituentsLiveMetrics(t *testing.T) {
	const code = "BK0475" // 银行（行业板块）
	raw, err := fetchBKConstituentsPageCtx(t.Context(), code, 1, 100)
	if err != nil {
		t.Fatalf("%s 第 1 页真实抓取失败：%v", code, err)
	}
	if len(raw.Data.Diff) == 0 {
		t.Fatalf("%s 首页没有行", code)
	}
	got := NewBKConstituentsApi().FetchBKConstituents(code)
	t.Logf("%s：state=%s 源报 total=%d 已取 %d 行 失败页=%v", code, got.State, got.Total, len(got.Rows), got.FailedPages)
	if got.State != BKConstituentsOK && got.State != BKConstituentsPartial {
		t.Fatalf("真实抓取状态 %s（errors=%v）", got.State, got.Errors)
	}

	byCode := make(map[string]int, len(got.Rows))
	for i, r := range got.Rows {
		byCode[r.Code] = i
	}
	shown := 0
	for _, item := range raw.Data.Diff {
		idx, ok := byCode[item.F12]
		if !ok {
			continue
		}
		row := got.Rows[idx]
		f9, f23 := toFloatOrZero(item.F9), toFloatOrZero(item.F23)
		if f9 == 0 || f23 == 0 || f9 == f23 {
			continue
		}
		if row.PERatio != f9 || row.PBRatio != f23 {
			t.Errorf("%s %s：源 f9=%v f23=%v，出口 pe=%v pb=%v", item.F12, item.F14, f9, f23, row.PERatio, row.PBRatio)
		}
		t.Logf("%s %s：源 f9=%v f23=%v → 出口 pe=%v pb=%v", item.F12, item.F14, f9, f23, row.PERatio, row.PBRatio)
		shown++
		if shown >= 5 {
			break
		}
	}
	if shown == 0 {
		t.Fatalf("回包里找不到 PE 与 PB 都非零且不相等的行，无法对照")
	}
	// 请求字段里带 f9 的直接证据：源回包解析出的 F9 非零（改动前只请求 f23，F9 恒为 nil）。
	nine := 0
	for _, item := range raw.Data.Diff {
		if toFloatOrZero(item.F9) != 0 {
			nine++
		}
	}
	t.Logf("首页 %d 行中 f9 非零 %d 行", len(raw.Data.Diff), nine)
	if nine == 0 {
		t.Fatalf("回包里 f9 全为零：请求字段没带 f9")
	}
}

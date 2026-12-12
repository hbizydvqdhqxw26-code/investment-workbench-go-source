package main

import "testing"

// 真机板块榜靠这条 Wails 绑定取目录：App 上没有转发方法时，前端走守卫分支，
// 榜单 29 行全「未分类」、家数「—」。这里端到端过一遍 App 方法（目录来自 embed，不联网）。
func TestAppGetBoardTaxonomyBinding(t *testing.T) {
	a := &App{}

	roots := a.GetBoardTaxonomy("")
	if !roots.Known || roots.Error != "" {
		t.Fatalf("空 code 应回一级列表：known=%v error=%q", roots.Known, roots.Error)
	}
	if len(roots.Children) == 0 {
		t.Fatal("一级列表为空：embed 的 board_taxonomy.json 没进来")
	}
	for _, n := range roots.Children {
		if n.Rank != 1 {
			t.Fatalf("空 code 只回一级板块：%+v", n)
		}
	}
	if roots.BuiltAt == "" {
		t.Fatal("要带 built_at（前端据此显示目录时点，与行情 as_of 分开）")
	}

	media := a.GetBoardTaxonomy("BK0486") // 传媒
	if !media.Known || media.Node == nil {
		t.Fatalf("BK0486 应在目录里：%+v", media)
	}
	if media.Node.Name != "传媒" || media.Node.Rank != 1 {
		t.Fatalf("BK0486 应是一级「传媒」：%+v", *media.Node)
	}
	found := false
	for _, c := range media.Children {
		if c.Code == "BK1221" && c.Rank == 2 {
			found = true
		}
	}
	if !found {
		t.Fatalf("传媒的直接子级应含二级 BK1221：%+v", media.Children)
	}

	// 未知 code：known=false + not_found，不能拿空数组冒充「这个板块没有子级」。
	miss := a.GetBoardTaxonomy("BK9999")
	if miss.Known || miss.Error != "not_found" {
		t.Fatalf("未知板块应 known=false/error=not_found：%+v", miss)
	}
}

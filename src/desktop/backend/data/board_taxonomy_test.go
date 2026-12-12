package data

import (
	"errors"
	"net/http"
	"sync/atomic"
	"testing"
)

func mustCatalog(t *testing.T, raw string) *BoardTaxonomyCatalog {
	t.Helper()
	cat, err := parseBoardTaxonomy([]byte(raw))
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	return cat
}

const sampleCatalog = `{
  "built_at": "2026-11-09 05:00:00",
  "source": "test",
  "nodes": {
    "BK0486": {"code":"BK0486","name":"传媒","rank":1,"parent":null,"stock_count":86},
    "BK1221": {"code":"BK1221","name":"数字媒体","rank":2,"parent":"BK0486","stock_count":20},
    "BK1296": {"code":"BK1296","name":"视频媒体","rank":3,"parent":"BK1221","stock_count":1},
    "BK0438": {"code":"BK0438","name":"食品饮料","rank":1,"parent":null,"stock_count":120}
  },
  "unknown": [{"code":"BK9999","name":"拿不到样本的板块","reason":"板块成分为空"}]
}`

// 解析：空字节/坏 JSON 必须报错，不能吞成空目录。
func TestParseBoardTaxonomy(t *testing.T) {
	if _, err := parseBoardTaxonomy(nil); err == nil {
		t.Fatal("空文件应当报错")
	}
	if _, err := parseBoardTaxonomy([]byte("   ")); err == nil {
		t.Fatal("空白文件应当报错")
	}
	if _, err := parseBoardTaxonomy([]byte("{not json")); err == nil {
		t.Fatal("坏 JSON 应当报错")
	}
	cat := mustCatalog(t, sampleCatalog)
	if len(cat.Nodes) != 4 {
		t.Fatalf("节点数应为 4，得到 %d", len(cat.Nodes))
	}
}

// 未知（不在目录里）与真实为空（目录没构建）必须分开。
func TestBoardTaxonomyLookupUnknownVsUnavailable(t *testing.T) {
	empty := &BoardTaxonomyCatalog{Nodes: map[string]BoardTaxonomyNode{}}
	if got := boardTaxonomyLookup(empty, "BK0486"); got.Error != "catalog_unavailable" || got.Known {
		t.Fatalf("空目录应返回 catalog_unavailable，得到 %+v", got)
	}
	if got := boardTaxonomyLookup(nil, ""); got.Error != "catalog_unavailable" || got.Known {
		t.Fatalf("nil 目录应返回 catalog_unavailable，得到 %+v", got)
	}
	cat := mustCatalog(t, sampleCatalog)
	got := boardTaxonomyLookup(cat, "BK0000")
	if got.Known || got.Error != "not_found" {
		t.Fatalf("未知 code 应 not_found 且 known=false，得到 %+v", got)
	}
	if got.Node != nil || len(got.Children) != 0 {
		t.Fatalf("未知 code 不该带回节点/子级: %+v", got)
	}
}

// 空 code → 全部一级；有 code → 该节点 + 直接子级。
func TestBoardTaxonomyLookupTree(t *testing.T) {
	cat := mustCatalog(t, sampleCatalog)

	roots := boardTaxonomyLookup(cat, "")
	if !roots.Known || roots.Error != "" {
		t.Fatalf("空 code 应成功，得到 %+v", roots)
	}
	if len(roots.Children) != 2 {
		t.Fatalf("一级应有 2 个（BK0438、BK0486），得到 %d: %+v", len(roots.Children), roots.Children)
	}
	for _, n := range roots.Children {
		if n.Rank != 1 {
			t.Fatalf("空 code 只该回 rank=1，出现 %+v", n)
		}
	}
	if roots.Children[0].Code != "BK0438" || roots.Children[1].Code != "BK0486" {
		t.Fatalf("一级列表应按 code 升序，得到 %s,%s", roots.Children[0].Code, roots.Children[1].Code)
	}

	parent := boardTaxonomyLookup(cat, "bk0486") // 大小写不敏感
	if !parent.Known || parent.Node == nil || parent.Node.Rank != 1 {
		t.Fatalf("BK0486 应命中 rank=1: %+v", parent)
	}
	if len(parent.Children) != 1 || parent.Children[0].Code != "BK1221" {
		t.Fatalf("BK0486 的直接子级应只有 BK1221: %+v", parent.Children)
	}

	mid := boardTaxonomyLookup(cat, "BK1221")
	if len(mid.Children) != 1 || mid.Children[0].Code != "BK1296" {
		t.Fatalf("BK1221 的直接子级应只有 BK1296: %+v", mid.Children)
	}

	leaf := boardTaxonomyLookup(cat, "BK1296")
	if !leaf.Known || len(leaf.Children) != 0 {
		t.Fatalf("BK1296 是叶子: %+v", leaf)
	}
}

// 目录是 embed 进来的：不联网、不 panic。构建过就按产物断言（卡面验收 b/c/d），
// 没构建（占位文件）就是 catalog_unavailable。
func TestBoardTaxonomyEmbed(t *testing.T) {
	got := GetBoardTaxonomy("")
	if got.Error != "" && got.Error != "catalog_unavailable" {
		t.Fatalf("embed 目录返回了异常错误: %+v", got)
	}
	if got.Error == "catalog_unavailable" {
		t.Skip("board_taxonomy.json 还没构建（占位文件），跳过真实目录断言")
	}
	roots := got.Children
	if len(roots) == 0 {
		t.Fatal("目录已构建却没有一级板块")
	}
	for _, n := range roots {
		if n.Rank != 1 {
			t.Fatalf("一级列表混进了 rank=%d 的 %s", n.Rank, n.Code)
		}
	}

	// 三条已知链：父 code 与 rank 都要对（盘面事实，上游改了就该红）。
	chains := [][3]string{
		{"BK0486", "BK1221", "BK1296"}, // 传媒 → 数字媒体 → 视频媒体
		{"BK0438", "BK1277", "BK1575"}, // 食品饮料 → 白酒Ⅱ → 白酒Ⅲ
		{"BK1283", "BK0475", "BK1611"}, // 银行 → 银行Ⅱ → 国有大型银行Ⅲ
	}
	for _, c := range chains {
		parent := ""
		for _, code := range c {
			res := GetBoardTaxonomy(code)
			if !res.Known || res.Node == nil {
				t.Fatalf("%s 不在目录里: %+v", code, res)
			}
			wantParent := parent
			if wantParent == "" {
				if res.Node.Parent != nil {
					t.Fatalf("%s 应是一级（无父），实际父=%s", code, *res.Node.Parent)
				}
			} else if res.Node.Parent == nil || *res.Node.Parent != wantParent {
				t.Fatalf("%s 的父应为 %s，实际 %v", code, wantParent, res.Node.Parent)
			}
			parent = code
		}
	}

	// 直接子级：BK0486 的子级里要有 BK1221（卡面验收 d；BK0486 下还有游戏Ⅱ/出版等二级板块）。
	parent := GetBoardTaxonomy("BK0486")
	found := false
	for _, c := range parent.Children {
		if c.Code == "BK1221" {
			found = true
			if c.Rank != 2 || c.Parent == nil || *c.Parent != "BK0486" {
				t.Fatalf("BK1221 挂在 BK0486 下但 rank/parent 不对: %+v", c)
			}
		}
	}
	if !found {
		t.Fatalf("BK0486 的直接子级里没有 BK1221，实际 %+v", parent.Children)
	}

	// 家数抽样（构建时实测，卡面验收 c）。
	for code, want := range map[string]int{"BK1296": 1, "BK0475": 42, "BK0428": 112} {
		n := GetBoardTaxonomy(code).Node
		if n == nil || n.StockCount == nil || *n.StockCount != want {
			t.Fatalf("%s 家数应为 %d，实际 %+v", code, want, n)
		}
	}

	// 未知 code 明确 not_found，不拿空当成功（卡面验收 d）。
	if res := GetBoardTaxonomy("BK0000"); res.Known || res.Error != "not_found" {
		t.Fatalf("未知 code 应 not_found，实际 %+v", res)
	}
}

// 名称解析（侧栏 wb_board_detail 用）：先精确、再唯一包含；多命中报 ambiguous 不瞎猜。
func TestResolveBoardTaxonomyName(t *testing.T) {
	if GetBoardTaxonomy("").Error == "catalog_unavailable" {
		t.Skip("board_taxonomy.json 还没构建（占位文件），跳过名称解析断言")
	}
	if n, why := ResolveBoardTaxonomyName(" 银行 "); why != "" || n.Code != "BK1283" {
		t.Fatalf("「银行」应精确命中 BK1283，得到 %+v / %q", n, why)
	}
	if _, why := ResolveBoardTaxonomyName("设备"); why != "ambiguous" {
		t.Fatalf("「设备」命中多个板块，应报 ambiguous，得到 %q", why)
	}
	if _, why := ResolveBoardTaxonomyName("没有这个板块"); why != "not_found" {
		t.Fatalf("不存在的名称应 not_found，得到 %q", why)
	}
	if _, why := ResolveBoardTaxonomyName("  "); why != "not_found" {
		t.Fatalf("空名称应 not_found，得到 %q", why)
	}
}

// countingTransport 记账并拒绝一切请求：谁出了网就会在 calls 上留下痕迹。
type countingTransport struct {
	calls atomic.Int64
}

func (c *countingTransport) RoundTrip(*http.Request) (*http.Response, error) {
	c.calls.Add(1)
	return nil, errors.New("测试环境禁止联网")
}

// 运行时查询只读 embed 的 board_taxonomy.json，一次 HTTP 都不该发。
func TestGetBoardTaxonomyDoesNotTouchNetwork(t *testing.T) {
	orig := SharedHTTPClient.GetClient().Transport
	ct := &countingTransport{}
	SharedHTTPClient.GetClient().Transport = ct
	defer func() { SharedHTTPClient.GetClient().Transport = orig }()

	before := requestCount()
	for _, code := range []string{"", "BK0486", "BK0000"} {
		_ = GetBoardTaxonomy(code)
	}
	for _, name := range []string{"银行", "设备", "没有这个板块"} {
		_, _ = ResolveBoardTaxonomyName(name)
	}
	if n := ct.calls.Load(); n != 0 {
		t.Fatalf("GetBoardTaxonomy 发起了 %d 次 HTTP 请求", n)
	}
	if after := requestCount(); after != before {
		t.Fatalf("构网的请求计数器被改动：%d → %d", before, after)
	}
}

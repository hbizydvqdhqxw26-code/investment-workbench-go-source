package data

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/logger"
)

// 行业板块目录（一级/二级/三级 + 父板块 + 成分股家数）。
//
// 目录只有这一份：构建在 `board_taxonomy_build.go`（联网、opt-in），运行时读 embed 的
// `board_taxonomy.json`——应用启动、打开面板都不联网。
// 未知（不在目录里）与「真实为空」（目录为空/未构建）必须分开：前者 known=false，
// 后者 error=catalog_unavailable。

//go:embed board_taxonomy.json
var boardTaxonomyJSON []byte

// BoardTaxonomyNode 目录里的一个板块节点。Parent / StockCount 用指针，null 表示「不知道」。
type BoardTaxonomyNode struct {
	Code       string  `json:"code"`
	Name       string  `json:"name"`
	Rank       int     `json:"rank"`
	Parent     *string `json:"parent"`
	StockCount *int    `json:"stock_count"`
}

// BoardTaxonomyUnknown 构建时没能定级/定父的板块，连同原因一起记下来，不猜。
type BoardTaxonomyUnknown struct {
	Code   string `json:"code"`
	Name   string `json:"name,omitempty"`
	Reason string `json:"reason"`
}

// BoardTaxonomyCatalog 是目录产物本身。
type BoardTaxonomyCatalog struct {
	BuiltAt string                       `json:"built_at"`
	Source  string                       `json:"source"`
	Nodes   map[string]BoardTaxonomyNode `json:"nodes"`
	Unknown []BoardTaxonomyUnknown       `json:"unknown"`
}

// BoardTaxonomyResult 是 GetBoardTaxonomy 的返回。
type BoardTaxonomyResult struct {
	Known    bool                `json:"known"`
	Code     string              `json:"code"`
	Node     *BoardTaxonomyNode  `json:"node"`
	Children []BoardTaxonomyNode `json:"children"`
	// Error：not_found（code 不在目录里，调用方该提示刷新目录）/
	// catalog_unavailable（目录没构建好，是另一回事，不能当「没有这个板块」）。
	Error string `json:"error,omitempty"`
	// BuiltAt 让调用方知道这份目录有多旧。
	BuiltAt string `json:"built_at,omitempty"`
}

var (
	boardTaxonomyOnce   sync.Once
	boardTaxonomyLoaded *BoardTaxonomyCatalog
	boardTaxonomyErr    error

	boardTaxonomyWarnOnce sync.Once
)

// parseBoardTaxonomy 解析目录 JSON。空字节/非法 JSON 都返回错误（不吞成空目录）。
func parseBoardTaxonomy(raw []byte) (*BoardTaxonomyCatalog, error) {
	if len(strings.TrimSpace(string(raw))) == 0 {
		return nil, fmt.Errorf("目录文件为空")
	}
	var cat BoardTaxonomyCatalog
	if err := json.Unmarshal(raw, &cat); err != nil {
		return nil, fmt.Errorf("目录 JSON 解析失败: %w", err)
	}
	if cat.Nodes == nil {
		cat.Nodes = map[string]BoardTaxonomyNode{}
	}
	return &cat, nil
}

func loadBoardTaxonomy() (*BoardTaxonomyCatalog, error) {
	boardTaxonomyOnce.Do(func() {
		boardTaxonomyLoaded, boardTaxonomyErr = parseBoardTaxonomy(boardTaxonomyJSON)
	})
	return boardTaxonomyLoaded, boardTaxonomyErr
}

// boardTaxonomyLookup 在给定目录上做查询（纯函数，方便单测）。
func boardTaxonomyLookup(cat *BoardTaxonomyCatalog, code string) BoardTaxonomyResult {
	code = strings.ToUpper(strings.TrimSpace(code))
	if cat == nil || len(cat.Nodes) == 0 {
		return BoardTaxonomyResult{Code: code, Error: "catalog_unavailable"}
	}
	res := BoardTaxonomyResult{Code: code, BuiltAt: cat.BuiltAt, Children: []BoardTaxonomyNode{}}

	if code == "" {
		// 空 code = 一级列表
		for _, n := range cat.Nodes {
			if n.Rank == 1 {
				res.Children = append(res.Children, n)
			}
		}
		sortNodes(res.Children)
		res.Known = true
		return res
	}

	node, ok := cat.Nodes[code]
	if !ok {
		res.Error = "not_found"
		return res
	}
	n := node
	res.Known = true
	res.Node = &n
	for _, child := range cat.Nodes {
		if child.Parent != nil && strings.EqualFold(*child.Parent, code) {
			res.Children = append(res.Children, child)
		}
	}
	sortNodes(res.Children)
	return res
}

func sortNodes(nodes []BoardTaxonomyNode) {
	sort.Slice(nodes, func(i, j int) bool { return nodes[i].Code < nodes[j].Code })
}

// ResolveBoardTaxonomyName 按名称在目录里找板块（纯内存，不发起 HTTP）。
// 先精确匹配；没有精确命中时退「目录名包含输入」，且只认唯一命中。
// 返回 error：""（命中）/ not_found / ambiguous（包含匹配命中多个）/ catalog_unavailable。
// 目录只有行业板块；概念名称不在目录里，由 ResolveBoardCode 从资金流板块清单解析。
func ResolveBoardTaxonomyName(name string) (BoardTaxonomyNode, string) {
	name = strings.TrimSpace(name)
	cat, err := loadBoardTaxonomy()
	if err != nil {
		return BoardTaxonomyNode{}, "catalog_unavailable"
	}
	if cat == nil || len(cat.Nodes) == 0 {
		return BoardTaxonomyNode{}, "catalog_unavailable"
	}
	if name == "" {
		return BoardTaxonomyNode{}, "not_found"
	}
	var exact, loose []BoardTaxonomyNode
	for _, n := range cat.Nodes {
		if n.Name == name {
			exact = append(exact, n)
		} else if strings.Contains(n.Name, name) {
			loose = append(loose, n)
		}
	}
	pick := func(list []BoardTaxonomyNode) BoardTaxonomyNode {
		// 同名/多命中时取层级最高（rank 小）的那个，同级按代码稳定排序。
		sort.Slice(list, func(i, j int) bool {
			if list[i].Rank != list[j].Rank {
				return list[i].Rank < list[j].Rank
			}
			return list[i].Code < list[j].Code
		})
		return list[0]
	}
	if len(exact) > 0 {
		return pick(exact), ""
	}
	if len(loose) == 1 {
		return loose[0], ""
	}
	if len(loose) > 1 {
		return BoardTaxonomyNode{}, "ambiguous"
	}
	return BoardTaxonomyNode{}, "not_found"
}

// GetBoardTaxonomy 查板块目录。
//   - code 为空 → 全部一级板块；
//   - code 命中 → 该节点 + 直接子级；
//   - code 未命中 → known=false、error=not_found（并留一条日志提示目录需刷新）；
//   - 目录未构建/读不出 → error=catalog_unavailable（与「没有这个板块」区分开）。
//
// 只读 embed 内容，不发起任何 HTTP 请求。
func GetBoardTaxonomy(code string) BoardTaxonomyResult {
	cat, err := loadBoardTaxonomy()
	if err != nil {
		logger.SugaredLogger.Errorf("板块目录不可用：%v（需重新构建 board_taxonomy.json）", err)
		return BoardTaxonomyResult{Code: strings.ToUpper(strings.TrimSpace(code)), Error: "catalog_unavailable"}
	}
	res := boardTaxonomyLookup(cat, code)
	if res.Error == "not_found" {
		boardTaxonomyWarnOnce.Do(func() {
			logger.SugaredLogger.Warnf("板块 %s 不在目录里（目录需刷新，built_at=%s）", res.Code, cat.BuiltAt)
		})
	}
	return res
}

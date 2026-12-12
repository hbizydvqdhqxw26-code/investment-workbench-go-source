package main

// C02 静态守卫（R-WB-204「每条规则对应唯一实现与自动检查」，K3 之后补上）。
//
// 根包的证券代码归一只有 contract.NormalizeCode 一处。
//
//  1. 生产文件里不许有名字同时含 normaliz 与 code 的函数/方法（本地归一器复活）；
//  2. 不许新起一张本地号段/前缀表（具名切片/数组/map 字面量里 ≥3 个号段或交易所前缀）。
//
// 被扫集合：根目录 *.go 里 package main 的生产文件，*_test.go 不扫（测试里可以有期望值）。
// 另加一份交易账文件 backend/data/stock_data_api.go（C11 之后纳入）：交易账的身份、取价与 FIFO
// 必须走 contract.NormalizeCode。backend/data 里其它数据源适配层的历史归一函数
// （normalizeF10Code、normalizeStockCode 等）维持豁免——除交易账外不在本守卫扫描范围。
//
// 上限：静态扫描拦不住「换一个完全不相关的名字重写一份归一」——那种改动只能靠人看 diff。

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// c02FundSegments 是六位代码的两位号段：基金/债券等场内品种。
var c02FundSegments = map[string]bool{
	"15": true, "16": true, "50": true, "51": true, "52": true, "53": true, "56": true, "58": true,
}

// c02ExchangePrefixes 是交易所/板块前缀（小写比较）。
var c02ExchangePrefixes = map[string]bool{"sh": true, "sz": true, "bj": true, "bk": true}

type c02GuardFile struct {
	name string
	file *ast.File
}

var c02GuardFset = token.NewFileSet()

// c02Pos 给违规点一个 file:line 便于人去改。
func c02Pos(pos token.Pos) string {
	if !pos.IsValid() {
		return "?"
	}
	return strconv.Itoa(c02GuardFset.Position(pos).Line)
}

func c02GuardFiles(t *testing.T) []c02GuardFile {
	t.Helper()
	paths, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatalf("列举根目录 *.go：%v", err)
	}
	var out []c02GuardFile
	var hasMainEntry bool
	for _, p := range paths {
		if strings.HasSuffix(p, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(c02GuardFset, p, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("解析 %s：%v", p, err)
		}
		if f.Name == nil || f.Name.Name != "main" {
			continue
		}
		out = append(out, c02GuardFile{name: p, file: f})
		if p == "main.go" {
			for _, decl := range f.Decls {
				if fn, ok := decl.(*ast.FuncDecl); ok && fn.Recv == nil && fn.Name.Name == "main" {
					hasMainEntry = true
					break
				}
			}
		}
	}
	if !hasMainEntry {
		t.Fatal("扫描集合缺少 main.go 中的 package main 入口函数 main")
	}
	return out
}

// c02LocalNormalizers 找出名字同时含 normaliz 与 code 的函数/方法。
func c02LocalNormalizers(files []c02GuardFile) []string {
	var out []string
	for _, f := range files {
		for _, d := range f.file.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Name == nil {
				continue
			}
			low := strings.ToLower(fn.Name.Name)
			if strings.Contains(low, "normaliz") && strings.Contains(low, "code") {
				out = append(out, f.name+":"+c02Pos(fn.Pos())+" func "+fn.Name.Name)
			}
		}
	}
	return out
}

func c02TableStrings(lit *ast.CompositeLit) []string {
	var out []string
	ast.Inspect(lit, func(node ast.Node) bool {
		bl, ok := node.(*ast.BasicLit)
		if !ok || bl.Kind != token.STRING {
			return true
		}
		if s, err := strconv.Unquote(bl.Value); err == nil {
			out = append(out, s)
		}
		return true
	})
	return out
}

// c02SegmentHits 数一张表里命中的号段/前缀个数（去重）。
func c02SegmentHits(vals []string) []string {
	seen := map[string]bool{}
	var hits []string
	for _, v := range vals {
		low := strings.ToLower(strings.TrimSpace(v))
		if seen[low] {
			continue
		}
		if c02FundSegments[low] || c02ExchangePrefixes[low] {
			seen[low] = true
			hits = append(hits, low)
		}
	}
	return hits
}

// c02LocalTables 找出具名的号段/前缀表：var/const 声明与 := 赋值挂在名字上的复合字面量。
// 直接写在调用参数里（HasPrefixAny([]string{…})）或在 range 里就地写的清单不是「表」，不判。
func c02LocalTables(files []c02GuardFile) []string {
	var out []string
	check := func(fileName string, pos token.Pos, lit ast.Expr) {
		cl, ok := lit.(*ast.CompositeLit)
		if !ok {
			return
		}
		hits := c02SegmentHits(c02TableStrings(cl))
		if len(hits) >= 3 {
			out = append(out, fileName+":"+c02Pos(pos)+" 的具名号段/前缀表命中："+strings.Join(hits, " "))
		}
	}
	for _, f := range files {
		for _, d := range f.file.Decls {
			switch decl := d.(type) {
			case *ast.GenDecl:
				if decl.Tok != token.VAR && decl.Tok != token.CONST {
					continue
				}
				for _, spec := range decl.Specs {
					vs, ok := spec.(*ast.ValueSpec)
					if !ok {
						continue
					}
					for _, v := range vs.Values {
						check(f.name, vs.Pos(), v)
					}
				}
			case *ast.FuncDecl:
				if decl.Body == nil {
					continue
				}
				ast.Inspect(decl.Body, func(node ast.Node) bool {
					as, ok := node.(*ast.AssignStmt)
					if !ok || as.Tok != token.DEFINE {
						return true
					}
					for _, r := range as.Rhs {
						check(f.name, as.Pos(), r)
					}
					return true
				})
			}
		}
	}
	return out
}

// c02LedgerPath 是交易账文件：C11 要求它的证券身份只有 contract.NormalizeCode 一份实现。
const c02LedgerPath = "backend/data/stock_data_api.go"

// c02LedgerEntries 是交易账的四个入口，值与它必须经过的共享函数对应（新增快照、导入身份、
// 明细取价、总账核算），保证入口上没有第二条算价格的路径。
var c02LedgerEntries = map[string]string{
	// AddTradingRecord / ImportTradingRecords 无前端调用，已随清理删除（2026-11-13）。
	"GetTradingRecordList":       "tradingRecordRowPrice",
	"GetTradingRecordStatistics": "runTradingLedger",
}

// c02LedgerSeams 是入口到 identity 之间的共享函数，每一个都必须调 tradingLedgerCode。
var c02LedgerSeams = []string{"tradingRecordRowPrice", "runTradingLedger"}

// c02FuncCalls 判断 fnName 的函数体里是否调用了 callee（pkg 为空表示本包标识符，否则是 pkg.callee）。
func c02FuncCalls(file *ast.File, fnName, pkg, callee string) bool {
	for _, d := range file.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Name == nil || fn.Name.Name != fnName || fn.Body == nil {
			continue
		}
		found := false
		ast.Inspect(fn.Body, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			switch fun := call.Fun.(type) {
			case *ast.Ident:
				if pkg == "" && fun.Name == callee {
					found = true
				}
			case *ast.SelectorExpr:
				if fun.Sel == nil {
					break
				}
				if pkg == "" && fun.Sel.Name == callee {
					// 方法调用（receiver.tradingRecordSnapshot），本包函数
					found = true
				}
				if id, ok := fun.X.(*ast.Ident); ok && pkg != "" && id.Name == pkg && fun.Sel.Name == callee {
					found = true
				}
			}
			return true
		})
		return found
	}
	return false
}

// c02LedgerViolations 对交易账文件跑 C02 的三条静态检查，并核对入口与共享身份函数之间的调用链。
func c02LedgerViolations(files []c02GuardFile) []string {
	var out []string
	if found := c02LocalNormalizers(files); len(found) > 0 {
		out = append(out, "交易账出现本地归一函数（C11：身份只许 contract.NormalizeCode）："+strings.Join(found, "；"))
	}
	if tables := c02LocalTables(files); len(tables) > 0 {
		out = append(out, "交易账出现本地号段/前缀表（号段只许在 backend/contract）："+strings.Join(tables, "；"))
	}
	file := files[0].file
	if !c02FuncCalls(file, "tradingLedgerCode", "contract", "NormalizeCode") {
		out = append(out, "交易账身份入口 tradingLedgerCode 没有调用 contract.NormalizeCode")
	}
	for _, seam := range c02LedgerSeams {
		if !c02FuncCalls(file, seam, "", "tradingLedgerCode") {
			out = append(out, "交易账共享函数 "+seam+" 绕过了 tradingLedgerCode（身份会出现第二份实现）")
		}
	}
	for entry, seam := range c02LedgerEntries {
		if !c02FuncCalls(file, entry, "", seam) {
			out = append(out, "交易账入口 "+entry+" 没有经过 "+seam)
		}
	}
	return out
}

// TestWBGoBoundaryCodeGuard 根包的 C02 唯一实现守卫：本地归一器、本地号段表和交易账身份调用链。
func TestWBGoBoundaryCodeGuard(t *testing.T) {
	files := c02GuardFiles(t)

	var violations []string
	if found := c02LocalNormalizers(files); len(found) > 0 {
		violations = append(violations, "根包出现本地归一函数（C02 只许 contract.NormalizeCode）："+strings.Join(found, "；"))
	}
	if tables := c02LocalTables(files); len(tables) > 0 {
		violations = append(violations, "根包出现本地号段/前缀表（C02 的号段只许在 backend/contract）："+strings.Join(tables, "；"))
	}
	// 交易账（C11）：除交易账外的数据源适配层维持豁免，见文件头说明。
	ledgerFile, err := parser.ParseFile(c02GuardFset, c02LedgerPath, nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatalf("解析交易账文件 %s：%v", c02LedgerPath, err)
	}
	ledger := []c02GuardFile{{name: c02LedgerPath, file: ledgerFile}}
	violations = append(violations, c02LedgerViolations(ledger)...)

	sort.Strings(violations)
	for _, v := range violations {
		t.Error(v)
	}
	t.Logf("扫 %d 个生产文件；本地归一函数 %d 个；本地号段表 %d 张",
		len(files), len(c02LocalNormalizers(files)), len(c02LocalTables(files)))
	t.Logf("交易账 %s：本地归一函数 %d 个；本地号段表 %d 张；入口/共享函数调用链 %d 条",
		c02LedgerPath, len(c02LocalNormalizers(ledger)), len(c02LocalTables(ledger)), len(c02LedgerEntries)+len(c02LedgerSeams)+1)
}

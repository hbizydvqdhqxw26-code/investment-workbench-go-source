package main

// 测试卫生守卫（R-WB-226；盘点见 investment/设计/口径盘点_2026-11-10.md 第三节）。
//
// 默认套件（不带 -tags live）不许碰真实网络、真实库和机器绝对路径，否则红绿取决于
// 当天网络通不通、这台机器上有没有那个库，等于没有判定力。四条静态规则，扫全仓 *_test.go：
//
//  1. 文件名带 live 的测试文件必须带 //go:build live——默认套件连编译都不该碰到实盘/联网探针；
//  2. 字符串字面量不许出现机器绝对路径（D:/go-stock、C:/Users、C:/Program Files、/home/）——
//     这类路径换台机器就不存在；
//  3. 非 live 测试文件里 db.Init 指向 <…>data/stock.db 的用例只减不增，基线是
//     contracts/baseline/go.json 里的 real_db_init 条目；把用例改成临时库后删掉对应基线行；
//  4. 测试文件的包级 init() 里不许 db.Init——它会替整个包抢先打开真实库，
//     让包里每个用例都暗中依赖同一份存量数据。
//
// 上限：静态扫描管不到「拐个弯打开真实库」（自己拼 DSN、环境变量缺省兜底到真实路径），
// 那类只能靠人看 diff。

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// testHygieneSkipDirs 不包含 Go 测试的大目录，walk 时整棵跳过。
var testHygieneSkipDirs = map[string]bool{
	"node_modules": true,
	".git":         true,
	"build":        true,
	"dist":         true,
	"frontend":     true,
}

// testHygieneMachinePaths 是测试字面量里不许出现的机器绝对路径片段。
// 只列「指向本机某个真实位置」的前缀；`C:/Windows/win.ini` 这类纯拒绝样例不在此列。
var testHygieneMachinePaths = []string{
	"D:/go-stock", "D:\\go-stock",
	"C:/Users", "C:\\Users",
	"C:/Program Files", "C:\\Program Files",
	"/home/",
}

type testHygieneFile struct {
	path string
	src  string
	file *ast.File
}

var testHygieneFset = token.NewFileSet()

func testHygieneCollect(t *testing.T) []testHygieneFile {
	t.Helper()
	var out []testHygieneFile
	covered := map[string]bool{}
	scan := func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != "." && testHygieneSkipDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, "_test.go") {
			return nil
		}
		if filepath.Base(path) == "wb_test_hygiene_guard_test.go" {
			return nil // 本文件自己的规则表里就写着这些前缀，不扫自己
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		f, err := parser.ParseFile(testHygieneFset, path, src, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("解析 %s：%v", path, err)
		}
		name := filepath.ToSlash(path)
		covered[filepath.ToSlash(filepath.Dir(name))] = true
		out = append(out, testHygieneFile{path: name, src: string(src), file: f})
		return nil
	}
	for _, root := range []string{".", "../marketdata"} {
		if err := filepath.WalkDir(root, scan); err != nil {
			t.Fatalf("遍历 %s 的测试文件：%v", root, err)
		}
	}
	for _, dir := range []string{".", "../marketdata/contract", "backend/data"} {
		if !covered[dir] {
			t.Fatalf("missing test scan coverage in %s", dir)
		}
	}
	return out
}

// testHygieneHasLiveTag 判断文件前 5 行（build 约束必须在文件头）是否带 //go:build live。
func testHygieneHasLiveTag(src string) bool {
	lines := strings.Split(src, "\n")
	if len(lines) > 5 {
		lines = lines[:5]
	}
	for _, line := range lines {
		if strings.TrimSpace(line) == "//go:build live" {
			return true
		}
	}
	return false
}

// testHygieneStringLiterals 收集文件里所有字符串字面量的值（注释不是字面量，天然不参与）。
func testHygieneStringLiterals(f *ast.File) []*ast.BasicLit {
	var out []*ast.BasicLit
	ast.Inspect(f, func(n ast.Node) bool {
		if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
			out = append(out, lit)
		}
		return true
	})
	return out
}

// testHygieneLine 给违规点一个 file:line。
func testHygieneLine(pos token.Pos) string {
	if !pos.IsValid() {
		return "?"
	}
	return strconv.Itoa(testHygieneFset.Position(pos).Line)
}

// testHygieneRealDBInit 判断一个 db.Init 调用的实参是否指向仓库/安装版的真实库存文件。
func testHygieneRealDBInit(call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Init" {
		return false
	}
	if pkg, ok := sel.X.(*ast.Ident); !ok || pkg.Name != "db" {
		return false
	}
	if len(call.Args) != 1 {
		return false
	}
	lit, ok := call.Args[0].(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return false
	}
	v := lit.Value
	return strings.Contains(v, "data/stock.db") || strings.Contains(v, "data\\stock.db")
}

// TestTestHygieneLiveFilesAreTagged 规则 1。
func TestTestHygieneLiveFilesAreTagged(t *testing.T) {
	var missing []string
	for _, f := range testHygieneCollect(t) {
		name := filepath.Base(f.path)
		if !strings.Contains(strings.ToLower(name), "live") {
			continue
		}
		if !testHygieneHasLiveTag(f.src) {
			missing = append(missing, f.path)
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		t.Fatalf("这些测试文件名带 live 却没有 //go:build live，默认套件会去连云/连实盘：\n  %s",
			strings.Join(missing, "\n  "))
	}
}

// TestTestHygieneNoMachinePaths 规则 2。
func TestTestHygieneNoMachinePaths(t *testing.T) {
	var hits []string
	for _, f := range testHygieneCollect(t) {
		for _, lit := range testHygieneStringLiterals(f.file) {
			for _, bad := range testHygieneMachinePaths {
				if strings.Contains(lit.Value, bad) {
					hits = append(hits, f.path+":"+testHygieneLine(lit.Pos())+" "+lit.Value)
					break
				}
			}
		}
	}
	if len(hits) > 0 {
		t.Fatalf("测试里出现机器绝对路径（换台机器就不存在）：\n  %s\n改成 t.TempDir()、环境变量或设置库里的配置项。",
			strings.Join(hits, "\n  "))
	}
}

// TestTestHygieneRealDBInitRatchet 规则 3：基线只减不增。
//
// 违规主体按「文件::用例函数」记账，不按出现次数——函数改名要在基线里删旧行加新行，
// 和 contracts/baseline/go.json 其它规则的用法一致；改写走同一套 contractRatchet。
func TestTestHygieneRealDBInitRatchet(t *testing.T) {
	violations := map[string]string{}
	for _, f := range testHygieneCollect(t) {
		if testHygieneHasLiveTag(f.src) {
			continue
		}
		for _, decl := range f.file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Name == nil || fn.Body == nil {
				continue
			}
			found := false
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				if call, ok := n.(*ast.CallExpr); ok && testHygieneRealDBInit(call) {
					found = true
				}
				return true
			})
			if found {
				violations[f.path+"::"+fn.Name.Name+"|real_db_init"] = "db.Init 指向 <…>data/stock.db：默认套件读真实库"
			}
		}
	}
	contractRatchet(t, []string{"real_db_init"}, violations)
}

// TestTestHygieneNoInitDB 规则 4。
func TestTestHygieneNoInitDB(t *testing.T) {
	var hits []string
	for _, f := range testHygieneCollect(t) {
		for _, decl := range f.file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Name == nil || fn.Name.Name != "init" || fn.Body == nil {
				continue
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				if call, ok := n.(*ast.CallExpr); ok {
					if sel, ok := call.Fun.(*ast.SelectorExpr); ok {
						if pkg, ok := sel.X.(*ast.Ident); ok && pkg.Name == "db" && sel.Sel.Name == "Init" {
							hits = append(hits, f.path+":"+testHygieneLine(call.Pos()))
						}
					}
				}
				return true
			})
		}
	}
	if len(hits) > 0 {
		t.Fatalf("测试文件不许在包级 init() 里打开库（会替整包抢先连真实库）：\n  %s\n"+
			"需要的用例自己调 testsupport.TempDB / RequireEnvDB。", strings.Join(hits, "\n  "))
	}
}

const contractGoBaseline = "../marketdata/contracts/baseline/go.json"

type contractBaseline struct {
	Rule    string                  `json:"rule"`
	Updated string                  `json:"updated"`
	Entries []contractBaselineEntry `json:"entries"`
}

type contractBaselineEntry struct {
	Tool string `json:"tool"`
	Rule string `json:"rule"`
	Why  string `json:"why"`
}

// loadContractBaseline 读基线，返回「工具|规则」→ 原因。
func loadContractBaseline(t *testing.T) map[string]string {
	t.Helper()
	b, err := os.ReadFile(contractGoBaseline)
	if err != nil {
		t.Fatalf("读基线 %s：%v（缺失时测试无法区分现役违规与新增违规）", contractGoBaseline, err)
	}
	var f contractBaseline
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatalf("解析基线 %s：%v", contractGoBaseline, err)
	}
	out := make(map[string]string, len(f.Entries))
	for _, e := range f.Entries {
		key := e.Tool + "|" + e.Rule
		if _, dup := out[key]; dup {
			t.Errorf("基线里 %s 重复", key)
		}
		out[key] = e.Why
	}
	return out
}

// contractRatchet 只核对 rules 覆盖的条目：别的测试负责的规则不在这里判新旧。
func contractRatchet(t *testing.T, rules []string, violations map[string]string) {
	t.Helper()
	base := loadContractBaseline(t)
	owned := func(rule string) bool {
		for _, r := range rules {
			if rule == r {
				return true
			}
		}
		return false
	}
	keys := make([]string, 0, len(violations))
	for k := range violations {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if why, ok := base[k]; ok {
			t.Logf("基线内（允许失败）：%s —— %s", k, why)
			continue
		}
		line, _ := json.Marshal(contractBaselineEntry{Tool: k[:strings.LastIndex(k, "|")], Rule: k[strings.LastIndex(k, "|")+1:], Why: violations[k]})
		t.Errorf("新增违规 %s：%s\n确认是现役问题才记基线，加这一行到 %s：%s", k, violations[k], contractGoBaseline, line)
	}
	var stale []string
	for k := range base {
		rule := k[strings.LastIndex(k, "|")+1:]
		if !owned(rule) {
			continue
		}
		if _, ok := violations[k]; !ok {
			stale = append(stale, k)
		}
	}
	sort.Strings(stale)
	for _, k := range stale {
		t.Errorf("基线条目 %s 已经合规，从 %s 删掉（基线只许变短）", k, contractGoBaseline)
	}
	t.Logf("基线 %d 条；本次违规 %d 条；本次可删 %d 条", len(base), len(violations), len(stale))
}

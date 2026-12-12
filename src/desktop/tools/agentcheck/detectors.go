package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// 结构侦测器（config.json families[].detect）：按「概念」查，不按「写法」查。
// 例：合流 P0 删掉了 sharedDailyKlineBreaker（按名字修），但「第二个熔断器」以 resolve.NewBreaker()
// 的形式还在两处——只有「NewBreaker 只许在真源调用」这种按概念的检查才拦得住。

// dynamicRules 由 config 声明的侦测器生成的规则（ruleInfo 查询用）。
var dynamicRules = map[string]Rule{}

// registerDetectors 把各族的侦测器登记成规则：计数棘轮，修法就是族的唯一修法。
func registerDetectors(cfg *Config) error {
	dynamicRules = map[string]Rule{}
	static := map[string]bool{}
	for _, id := range staticRuleIDs() {
		static[id] = true
	}
	for _, f := range cfg.Families {
		for _, d := range f.Detect {
			if d.ID == "" || static[d.ID] || dynamicRules[d.ID].ID != "" {
				return fmt.Errorf("config.json：族 %s 的侦测器 ID %q 为空或重复", f.ID, d.ID)
			}
			switch d.Kind {
			case "exclusive", "callsite":
			default:
				return fmt.Errorf("config.json：侦测器 %s 的 kind %q 不认识", d.ID, d.Kind)
			}
			kind := "count"
			if d.Hard {
				kind = "hard"
			}
			dynamicRules[d.ID] = Rule{ID: d.ID, Kind: kind, Title: d.Title, Why: d.Why,
				Fix: f.Fix, Include: append(append([]string{}, d.Include...), d.Allow...)}
		}
	}
	return nil
}

// goSource 一个已解析的 Go 文件。
type goSource struct {
	path    string
	file    *ast.File
	src     []byte
	imports map[string]string // 本地名 → 导入路径
}

func parseGoSources(root string, files []string) (*token.FileSet, []goSource) {
	fset := token.NewFileSet()
	var out []goSource
	for _, f := range files {
		if !strings.HasSuffix(f, ".go") || !(strings.HasPrefix(f, "src/desktop/") || strings.HasPrefix(f, "src/marketdata/")) || isTestFile(f) ||
			strings.HasPrefix(f, "src/desktop/tools/agentcheck/") {
			continue
		}
		src, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(f)))
		if err != nil {
			continue
		}
		file, err := parser.ParseFile(fset, f, src, parser.SkipObjectResolution)
		if err != nil {
			continue
		}
		imports := map[string]string{}
		for _, imp := range file.Imports {
			p, _ := strconv.Unquote(imp.Path.Value)
			name := path.Base(p)
			if imp.Name != nil {
				name = imp.Name.Name
			}
			imports[name] = p
		}
		out = append(out, goSource{path: f, file: file, src: src, imports: imports})
	}
	return fset, out
}

func inScope(d Detector, file string) bool {
	return hasAnyPrefix(file, d.Include) && !hasAnyPrefix(file, d.Exclude)
}

func allowed(d Detector, file string) bool { return hasAnyPrefix(file, d.Allow) }

// scanDetectors 跑全部族的结构侦测器。
func scanDetectors(root string, cfg *Config, files []string, lines func(string) []string) []Hit {
	fset, gos := parseGoSources(root, files)
	var hits []Hit
	for _, f := range cfg.Families {
		for _, d := range f.Detect {
			switch d.Kind {
			case "exclusive":
				hits = append(hits, detectExclusive(fset, gos, files, lines, d)...)
			case "callsite":
				hits = append(hits, detectCallsite(fset, gos, d)...)
			}
		}
	}
	return hits
}

func detectExclusive(fset *token.FileSet, gos []goSource, files []string, lines func(string) []string, d Detector) []Hit {
	var hits []Hit
	add := func(file string, line int, text string) {
		hits = append(hits, Hit{Rule: d.ID, File: file, Line: line, Text: text})
	}
	var types, funcs, tsFuncs, table, keyTable *regexp.Regexp
	if d.GoTypes != "" {
		types = regexp.MustCompile(d.GoTypes)
	}
	if d.GoFuncs != "" {
		funcs = regexp.MustCompile(d.GoFuncs)
	}
	if d.TSFuncs != "" {
		tsFuncs = regexp.MustCompile(d.TSFuncs)
	}
	if d.GoTable != nil {
		table = regexp.MustCompile(d.GoTable.Pattern)
		if d.GoTable.KeyPattern != "" {
			keyTable = regexp.MustCompile(d.GoTable.KeyPattern)
		}
	}
	for _, g := range gos {
		if !inScope(d, g.path) || allowed(d, g.path) {
			continue
		}
		ast.Inspect(g.file, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.TypeSpec:
				if types != nil && x.Assign == 0 && types.MatchString(x.Name.Name) { // 别名不是新定义
					add(g.path, fset.Position(x.Pos()).Line, "type "+x.Name.Name)
				}
			case *ast.FuncDecl:
				if funcs != nil && funcs.MatchString(x.Name.Name) {
					add(g.path, fset.Position(x.Pos()).Line, "func "+x.Name.Name)
				}
			case *ast.CompositeLit:
				if table != nil {
					if n := literalTableSize(x, table, keyTable); n >= d.GoTable.Min {
						add(g.path, fset.Position(x.Pos()).Line, fmt.Sprintf("字面量表（%d 个号段 / 前缀）", n))
						return false
					}
				}
			}
			return true
		})
	}
	if tsFuncs != nil {
		for _, f := range files {
			if !(strings.HasSuffix(f, ".ts") || strings.HasSuffix(f, ".tsx")) || isTestFile(f) || !inScope(d, f) || allowed(d, f) {
				continue
			}
			for i, l := range lines(f) {
				if m := tsFuncRe.FindStringSubmatch(l); m != nil {
					name := m[1]
					if name == "" {
						name = m[2]
					}
					if tsFuncs.MatchString(name) {
						add(f, i+1, "function "+name)
					}
				}
			}
		}
	}
	return hits
}

// literalTableSize 复合字面量里有几个字符串元素 / map 键匹配号段，加上几个 map 键匹配交易所前缀。
func literalTableSize(lit *ast.CompositeLit, pat, keyPat *regexp.Regexp) int {
	n := 0
	count := func(e ast.Expr, key bool) {
		b, ok := e.(*ast.BasicLit)
		if !ok || b.Kind != token.STRING {
			return
		}
		s, err := strconv.Unquote(b.Value)
		if err != nil {
			return
		}
		if pat.MatchString(s) || (key && keyPat != nil && keyPat.MatchString(s)) {
			n++
		}
	}
	for _, e := range lit.Elts {
		if kv, ok := e.(*ast.KeyValueExpr); ok {
			count(kv.Key, true)
			continue
		}
		count(e, false)
	}
	return n
}

func splitSpec(spec string) (pkg, name string) {
	pkg, name, _ = strings.Cut(spec, "#")
	return pkg, name
}

func detectCallsite(fset *token.FileSet, gos []goSource, d Detector) []Hit {
	type call struct {
		pkg, fn string
		arg     *regexp.Regexp
	}
	var calls []call
	for _, c := range d.Calls {
		p, fn := splitSpec(c.Func)
		cc := call{pkg: p, fn: fn}
		if c.Arg != "" {
			cc.arg = regexp.MustCompile(c.Arg)
		}
		calls = append(calls, cc)
	}
	composites := map[[2]string]bool{}
	for _, c := range d.Composites {
		p, t := splitSpec(c)
		composites[[2]string{p, t}] = true
	}
	var hits []Hit
	for _, g := range gos {
		if !inScope(d, g.path) || allowed(d, g.path) {
			continue
		}
		qualified := func(e ast.Expr) (string, string, bool) {
			sel, ok := e.(*ast.SelectorExpr)
			if !ok {
				return "", "", false
			}
			id, ok := sel.X.(*ast.Ident)
			if !ok {
				return "", "", false
			}
			p, ok := g.imports[id.Name]
			return p, sel.Sel.Name, ok
		}
		ast.Inspect(g.file, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.CallExpr:
				p, fn, ok := qualified(x.Fun)
				if !ok {
					return true
				}
				for _, c := range calls {
					if c.pkg != p || c.fn != fn {
						continue
					}
					if c.arg != nil {
						if len(x.Args) == 0 {
							continue
						}
						src := string(g.src[fset.Position(x.Args[0].Pos()).Offset:fset.Position(x.Args[0].End()).Offset])
						if !c.arg.MatchString(src) {
							continue
						}
					}
					hits = append(hits, Hit{Rule: d.ID, File: g.path, Line: fset.Position(x.Pos()).Line, Text: path.Base(p) + "." + fn + "(…)"})
				}
			case *ast.CompositeLit:
				if p, t, ok := qualified(x.Type); ok && composites[[2]string{p, t}] {
					hits = append(hits, Hit{Rule: d.ID, File: g.path, Line: fset.Position(x.Pos()).Line, Text: path.Base(p) + "." + t + "{…}"})
				}
			}
			return true
		})
	}
	return hits
}

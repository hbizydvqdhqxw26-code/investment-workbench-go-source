package main

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// Hit 一次命中。Key 只用于集合型规则（例如「文件#函数名」）。
type Hit struct {
	Rule string
	File string
	Line int
	Text string
	Key  string
}

// Rule 一条检查。Kind：count = 按文件计数的棘轮；set = 条目集合棘轮；hard = 出现即失败。
type Rule struct {
	ID        string
	Title     string
	Why       string
	Fix       string
	Kind      string
	Include   []string // 仓库根相对路径前缀
	Exclude   []string
	Exts      []string
	SkipTests bool
	Pattern   *regexp.Regexp
	SkipLine  *regexp.Regexp // 命中行再匹配到这个就不算（如函数定义本身）
}

// builtinRules 数据层硬约束（AGENTS.md）对应的可执行检查。新的反复问题请加在这里。
func builtinRules() []Rule {
	desktopBackend := "src/desktop/backend/"
	marketdata := "src/marketdata/"
	goModules := []string{"src/desktop/", marketdata}
	return []Rule{
		{ID: "DS1", Kind: "count", Title: "运行时读取 WB_* 环境变量",
			Why:     "直启 / MCP / dev 三种启动方式结果不同；外部路径让本地库变成正确性前提",
			Fix:     "新来源实现 resolve.Provider（对应 a-stock-data-pro 技能端点）；历史由在线源经解析器后台补齐，不读外部归档",
			Include: goModules, Exts: []string{".go"}, SkipTests: true,
			Pattern: regexp.MustCompile(`os\.(Getenv|LookupEnv)\("WB_`)},
		{ID: "DS2", Kind: "count", Title: "取数业务代码直接调用 time.Now()",
			Why:     "时区、跨日、收盘定稿各算各的（EST 机器错日、盘后缓存冻住昨天都源于此）",
			Fix:     "用 resolve.Clock（SettlementOf / LatestDay / PhaseAt）",
			Include: []string{desktopBackend + "data/", marketdata + "market/", marketdata + "capability/", marketdata + "datasets/"},
			Exts:    []string{".go"}, SkipTests: true, Pattern: regexp.MustCompile(`\btime\.Now\(\)`)},
		{ID: "DS3", Kind: "count", Title: "取数业务代码写死超时 / 时长字面量",
			Why:     "串行 4s/6s/14s/40s 叠加就是「卡死」，且无法统一治理",
			Fix:     "预算写在 DatasetSpec.Budget，单源超时写在 Provider.Supports 的 Capability.Timeout",
			Include: []string{desktopBackend + "data/", marketdata + "market/", marketdata + "capability/"},
			Exts:    []string{".go"}, SkipTests: true,
			Pattern: regexp.MustCompile(`\b\d+\s*\*\s*time\.(Second|Millisecond|Minute)\b`)},
		{ID: "DS4", Kind: "hard", Title: "代码里读中转服务（香港 /v1/* 接口、ReadRemote*、WB_MARKET_URL）",
			Why:     "香港只是部署 / 网络中转的地方：在线源里再套一层中转就是嵌套，还让新用户依赖我们的服务器（2026-11-21 已全部删除）",
			Fix:     "直连在线源（a-stock-data-pro 技能端点）；网络中转用系统层面的 HTTP 代理，不进代码",
			Include: goModules, Exclude: []string{"src/desktop/tools/agentcheck/"}, Exts: []string{".go", ".vbs", ".cmd", ".ps1"}, SkipTests: true,
			Pattern: regexp.MustCompile(`\bReadRemote[A-Za-z]*(\[[^\]]*\])?\(|"/v1/(overview|trend|rank|boards|board-|constituents|breadth|daily/|intraday/|snapshot|index-quotes|minute-sparks)|WB_MARKET_URL`)},
		{ID: "DS5", Kind: "count", Title: "用字符串拼接表达状态 / 原因",
			Why:     "前端只能对说明文字做正则猜状态（DayKView.tsx 的 /缺|部分|失败/）",
			Fix:     "状态进 Envelope.Status，原因进 Envelope.Issues（contract.Issue）",
			Include: []string{desktopBackend, marketdata}, Exts: []string{".go"}, SkipTests: true,
			Pattern:  regexp.MustCompile(`joinMarketProblems\(|joinBreadthProblem\(|appendStockDailyNote\(|\.Note\s*\+=`),
			SkipLine: regexp.MustCompile(`^\s*func\s`)},
		{ID: "DS6", Kind: "count", Title: "前端对说明文字做正则判断状态",
			Why:     "文案一改状态就错；后端已经给出结构化 status / issues",
			Fix:     "读后端的 status 字段与 issues[].severity",
			Include: []string{"src/desktop/frontend-react/src/"}, Exts: []string{".ts", ".tsx"}, SkipTests: true,
			Pattern: regexp.MustCompile(`/[^/\n]*(缺|部分|失败|未更新)[^/\n]*/\.test\(`)},
		{ID: "DS7", Kind: "count", Title: "新建 HTTP 客户端",
			Why:     "每个新客户端都绕开物理网卡回退、限流与重试，问题会重复出现",
			Fix:     "用 market.SourceJSONGet（Provider 内）或现有共享客户端；确需新客户端时在基线里写理由",
			Include: goModules, Exts: []string{".go"}, SkipTests: true,
			Pattern: regexp.MustCompile(`&http\.Client\{|resty\.New(WithClient)?\(|http\.DefaultClient\b`)},
		{ID: "DS8", Kind: "count", Title: "数据集声明里绕过解析器（env / time.Now / 直接读库）",
			Why:     "datasets/ 只允许声明 Spec 与实现 Provider，其余交给 resolve",
			Fix:     "时间用 Clock；存储用 resolve.Store；配置用 Provider 构造参数",
			Include: []string{marketdata + "datasets/"}, Exts: []string{".go"}, SkipTests: true,
			Pattern: regexp.MustCompile(`os\.Getenv|\btime\.Now\(\)|\bdb\.Dao\b`)},
	}
}

// ruleMeta 非正则规则的说明（供 rules / 输出使用）。
var ruleMeta = map[string]Rule{
	"DS9": {ID: "DS9", Kind: "count", Title: "在 init() 中反向注入全局钩子或 Configure 回调",
		Why: "init() 反向注入制造隐式循环依赖，脱离 backend/data 链接时静默退化，还会把桌面写库副作用带进只读 CLI/MCP 进程",
		Fix: "只减不增：将共享逻辑迁入无重依赖纯包（如 contract/datasets），或由 main 显式装配，禁止在 init() 中新增 *Hook 赋值或 *.Configure* 回调"},
	"INT1": {ID: "INT1", Kind: "count", Title: "框架 import 出现在接入边界之外",
		Why: "听到名词就到处接、在框架外再包一层自制框架，最后只能推倒重建",
		Fix: "只在 config.json 的 integrations[].allowed 目录里用该框架；要扩边界先改配置并说明理由"},
	"INT2": {ID: "INT2", Kind: "hard", Title: "框架缺少端到端验收测试",
		Why: "「编译通过」不等于接通；没有端到端测试的接入大概率是半截",
		Fix: "补上 integrations[].acceptance 列出的测试（走官方入口的真实调用链）"},
	"DOC1": {ID: "DOC1", Kind: "count", Title: "文档引用了不存在的文件 / 目录",
		Why: "文档还指着已删的文件，下一个模型会照着去找、照着去做（第 2 步审查：12 份文档 68 处失效引用）",
		Fix: "删掉或改写那句话；迁移、删除文件的同一提交里顺手改文档"},
	"TOOL1": {ID: "TOOL1", Kind: "hard", Title: "新增工具入口未登记",
		Why: "未登记的脚本脱离上下文就被遗忘，下一个模型再造一个",
		Fix: "在 config.json tools[] 登记用途与使用时机；先看已有工具能否扩展（agentcheck brief 会列出）"},
}

var skipDirs = map[string]bool{".git": true, "node_modules": true, "dist": true, "build": true,
	"third_party": true, "vendor": true, "__pycache__": true, "testdata": true, ".claude": true}

func isTestFile(name string) bool {
	return strings.HasSuffix(name, "_test.go") || strings.Contains(name, ".test.") ||
		strings.HasPrefix(filepath.Base(name), "test_")
}

// walkFiles 列出仓库里所有代码文件（仓库根相对、正斜杠）。
func walkFiles(root string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if (skipDirs[d.Name()] || (filepath.Dir(path) == root && (d.Name() == "output" || d.Name() == "scratch"))) && path != root {
				return filepath.SkipDir
			}
			return nil
		}
		switch filepath.Ext(path) {
		case ".go", ".ts", ".tsx", ".mjs", ".js", ".py", ".ps1", ".cmd", ".vbs", ".sh", ".md":
			out = append(out, rel(root, path))
		}
		return nil
	})
	return out, err
}

func ruleApplies(r Rule, file string) bool {
	if !hasAnyPrefix(file, r.Include) || hasAnyPrefix(file, r.Exclude) {
		return false
	}
	if r.SkipTests && isTestFile(file) {
		return false
	}
	for _, e := range r.Exts {
		if strings.HasSuffix(file, e) {
			return true
		}
	}
	return false
}

// scanAll 跑全部规则。
func scanAll(root string, cfg *Config) ([]Hit, error) {
	files, err := walkFiles(root)
	if err != nil {
		return nil, err
	}
	rules := builtinRules()
	var hits []Hit
	cache := map[string][]string{}
	lines := func(f string) []string {
		if l, ok := cache[f]; ok {
			return l
		}
		raw, err := os.ReadFile(filepath.Join(root, f))
		if err != nil {
			return nil
		}
		l := strings.Split(string(raw), "\n")
		cache[f] = l
		return l
	}
	for _, f := range files {
		for _, r := range rules {
			if !ruleApplies(r, f) {
				continue
			}
			for i, line := range lines(f) {
				if r.Pattern.MatchString(line) && (r.SkipLine == nil || !r.SkipLine.MatchString(line)) {
					hits = append(hits, Hit{Rule: r.ID, File: f, Line: i + 1, Text: strings.TrimSpace(line)})
				}
			}
		}
	}
	hits = append(hits, scanInitHooks(root, files)...)
	hits = append(hits, scanIntegrations(root, cfg, files)...)
	hits = append(hits, scanTools(root, cfg)...)
	hits = append(hits, scanDocRefs(root, files)...)
	hits = append(hits, scanDetectors(root, cfg, files, lines)...)
	return hits, nil
}

// scanInitHooks DS9：禁止在 backend/ 的 init() 中新增反向注入钩子（*Hook 赋值或 *.Configure* / *.Set*Hook 回调）。
func scanInitHooks(root string, files []string) []Hit {
	var hits []Hit
	fset := token.NewFileSet()
	for _, f := range files {
		if !strings.HasSuffix(f, ".go") || isTestFile(f) ||
			!(strings.HasPrefix(f, "src/desktop/backend/") || (strings.HasPrefix(f, "src/marketdata/") && !strings.HasPrefix(f, "src/marketdata/cmd/"))) {
			continue
		}
		af, err := parser.ParseFile(fset, filepath.Join(root, f), nil, 0)
		if err != nil {
			continue
		}
		for _, decl := range af.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv != nil || fn.Name.Name != "init" || fn.Body == nil {
				continue
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				switch stmt := n.(type) {
				case *ast.AssignStmt:
					for _, lhs := range stmt.Lhs {
						if sel, ok := lhs.(*ast.SelectorExpr); ok {
							if pkg, ok := sel.X.(*ast.Ident); ok && strings.HasSuffix(sel.Sel.Name, "Hook") {
								hits = append(hits, Hit{
									Rule: "DS9", File: f,
									Line: fset.Position(sel.Pos()).Line,
									Text: pkg.Name + "." + sel.Sel.Name + " = ...",
								})
							}
						}
					}
				case *ast.CallExpr:
					if sel, ok := stmt.Fun.(*ast.SelectorExpr); ok {
						if pkg, ok := sel.X.(*ast.Ident); ok {
							name := sel.Sel.Name
							if strings.HasPrefix(name, "Configure") || (strings.HasPrefix(name, "Set") && strings.HasSuffix(name, "Hook")) {
								hits = append(hits, Hit{
									Rule: "DS9", File: f,
									Line: fset.Position(sel.Pos()).Line,
									Text: pkg.Name + "." + name + "(...)",
								})
							}
						}
					}
				}
				return true
			})
		}
	}
	return hits
}

var docRefPattern = regexp.MustCompile("`((?:src/desktop/|src/marketdata/|backend/|cmd/|scripts/|tools/|docs/)[^`\\s]+?)`")

// scanDocRefs 文档里用反引号写的仓库路径（src/desktop/、src/marketdata/、backend/、cmd/、scripts/、tools/、docs/ 开头）必须存在；
// 相对 src/desktop 写的也认。通配、占位（含 * 或 <）不查；「路径.标识符」只查路径部分。生成的 AGENTS.md / CLAUDE.md 不查。
func scanDocRefs(root string, files []string) []Hit {
	var docDir string // 子目录 README 里的路径可能相对它自己的目录
	exists := func(p string) bool {
		for _, c := range []string{p, "src/desktop/" + p, path.Join(docDir, p)} {
			if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(c))); err == nil {
				return true
			}
		}
		return false
	}
	var hits []Hit
	for _, f := range files {
		base := filepath.Base(f)
		if !strings.HasSuffix(f, ".md") || base == "AGENTS.md" || base == "CLAUDE.md" {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(root, f))
		if err != nil {
			continue
		}
		docDir = path.Dir(filepath.ToSlash(f))
		for i, line := range strings.Split(string(raw), "\n") {
			for _, m := range docRefPattern.FindAllStringSubmatch(line, -1) {
				ref := strings.TrimRight(m[1], "/")
				ref, _, _ = strings.Cut(ref, "#")
				if strings.ContainsAny(ref, "*<>") || exists(ref) {
					continue
				}
				if dot := strings.LastIndex(ref, "."); dot > strings.LastIndex(ref, "/") && exists(ref[:dot]) {
					continue // backend/resolve.Store：包路径加标识符
				}
				if colon := strings.Index(ref, ":"); colon > 0 && exists(ref[:colon]) {
					continue // path/file.go:123
				}
				hits = append(hits, Hit{Rule: "DOC1", File: f, Line: i + 1, Text: ref})
			}
		}
	}
	return hits
}

// scanIntegrations INT1（边界）与 INT2（验收测试存在）。
func scanIntegrations(root string, cfg *Config, files []string) []Hit {
	var hits []Hit
	fset := token.NewFileSet()
	tests := map[string]bool{}
	checkImport := func(file, path string, line int) {
		for _, in := range cfg.Integrations {
			if hasAnyPrefix(path, in.Imports) && !hasAnyPrefix(file, in.Allowed) {
				hits = append(hits, Hit{Rule: "INT1:" + in.Name, File: file, Line: line, Text: path})
			}
		}
	}
	for _, f := range files {
		full := filepath.Join(root, f)
		if strings.HasPrefix(f, "src/desktop/frontend-react/src/") {
			switch filepath.Ext(f) {
			case ".ts", ".tsx", ".mjs", ".js":
				raw, _ := os.ReadFile(full)
				if isTestFile(f) {
					for _, m := range jsTestRe.FindAllSubmatch(raw, -1) {
						tests[string(m[1])] = true
					}
					continue
				}
				for _, m := range jsImportRe.FindAllSubmatchIndex(raw, -1) {
					checkImport(f, string(raw[m[2]:m[3]]), bytes.Count(raw[:m[2]], []byte("\n"))+1)
				}
				continue
			}
		}
		if !strings.HasSuffix(f, ".go") || !(strings.HasPrefix(f, "src/desktop/") || strings.HasPrefix(f, "src/marketdata/")) {
			continue
		}
		if isTestFile(f) {
			if len(cfg.Integrations) > 0 {
				raw, _ := os.ReadFile(full)
				for _, m := range testFuncRe.FindAllStringSubmatch(string(raw), -1) {
					tests[m[1]] = true
				}
			}
			continue
		}
		file, err := parser.ParseFile(fset, full, nil, parser.ImportsOnly)
		if err != nil {
			continue
		}
		for _, imp := range file.Imports {
			path, _ := strconv.Unquote(imp.Path.Value)
			checkImport(f, path, fset.Position(imp.Pos()).Line)
		}
	}
	for _, in := range cfg.Integrations {
		for _, name := range in.Acceptance {
			if !tests[name] {
				hits = append(hits, Hit{Rule: "INT2", File: "config.json", Text: in.Name + " 的验收测试 " + name + " 不存在"})
			}
		}
	}
	return hits
}

var testFuncRe = regexp.MustCompile(`(?m)^func (Test\w+)\(`)
var jsTestRe = regexp.MustCompile(`(?m)^\s*test\(\s*['"]([^'"\r\n]+)['"]`)
var jsImportRe = regexp.MustCompile(`(?m)(?:^[ \t]*(?:import\s+(?:[^'";()]+?\s+from\s+)?|export\s+(?:\{[^}]*\}|\*)\s+from\s+)|\bimport\(\s*)['"]([^'"\r\n]+)['"]`)
var tsFuncRe = regexp.MustCompile(`(?m)^(?:export\s+)?(?:async\s+)?function\s+(\w+)|^(?:export\s+)?const\s+(\w+)\s*=\s*(?:async\s*)?\(`)

// toolEntries 列出 tool_roots 下的工具入口（直接子项）。
func toolEntries(root string, cfg *Config) []string {
	var out []string
	for _, dir := range cfg.ToolRoots {
		entries, err := os.ReadDir(filepath.Join(root, dir))
		if err != nil {
			continue
		}
		for _, e := range entries {
			name := e.Name()
			if skipDirs[name] || strings.HasPrefix(name, ".") || isTestFile(name) ||
				strings.EqualFold(name, "README.md") || name == "requirements.txt" || strings.HasSuffix(name, ".md") {
				continue
			}
			dirRoot := strings.HasSuffix(dir, "/cmd") || strings.HasSuffix(dir, "/tools")
			if e.IsDir() && !dirRoot {
				continue // 普通目录不是工具入口（例如 src/research/replay 由自己的 tool_roots 条目覆盖）
			}
			if !e.IsDir() {
				switch filepath.Ext(name) {
				case ".py", ".ps1", ".cmd", ".vbs", ".sh", ".mjs", ".js":
				default:
					continue // .go 只以 cmd/ 下的目录为入口
				}
			}
			out = append(out, strings.TrimSuffix(dir, "/")+"/"+name)
		}
	}
	return out
}

// scanTools TOOL1：工具入口必须在 config.json 登记。
func scanTools(root string, cfg *Config) []Hit {
	var hits []Hit
	for _, entry := range toolEntries(root, cfg) {
		registered := false
		for _, t := range cfg.Tools {
			if t.Path == entry || strings.HasPrefix(entry, strings.TrimSuffix(t.Path, "/")+"/") {
				registered = true
				break
			}
		}
		if !registered {
			hits = append(hits, Hit{Rule: "TOOL1", File: entry, Text: "未在 tools[] 登记"})
		}
	}
	return hits
}

// ruleInfo 规则说明（含 INT1:xxx 这类派生 ID）。
func ruleInfo(id string) Rule {
	base := id
	if i := strings.Index(id, ":"); i > 0 {
		base = id[:i]
	}
	for _, r := range builtinRules() {
		if r.ID == base {
			return r
		}
	}
	if r, ok := ruleMeta[base]; ok {
		return r
	}
	if r, ok := dynamicRules[base]; ok {
		return r
	}
	return Rule{ID: id, Kind: "hard", Title: id}
}

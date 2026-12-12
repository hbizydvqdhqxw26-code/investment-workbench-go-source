package main

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func TestCompareRatchet(t *testing.T) {
	b := &Baseline{Counts: map[string]map[string]int{"DS2": {"a.go": 2, "gone.go": 1}}, Sets: map[string][]string{}}
	hits := []Hit{
		{Rule: "DS2", File: "a.go", Line: 1}, {Rule: "DS2", File: "a.go", Line: 2}, {Rule: "DS2", File: "a.go", Line: 3}, // 超出 1
		{Rule: "DS1", File: "b.go", Line: 1},   // 新文件新违规
		{Rule: "TOOL1", File: "scripts/x.ps1"}, // 硬规则
	}
	v, s := compare(hits, b)
	if len(v) != 3 {
		t.Fatalf("violations = %+v", v)
	}
	// gone.go 已清零 → 应提示收紧
	if len(s) != 1 {
		t.Fatalf("stale = %+v", s)
	}
}

func TestScanIntegrationsChecksFrontendImportsAndAcceptance(t *testing.T) {
	const frontend = "src/desktop/frontend-react/src/"
	files := []string{frontend + "core/feed.ts", frontend + "panels/view.tsx", frontend + "core/feed.test.mjs"}
	sources := []string{
		"import {QueryObserver} from '@tanstack/react-query'\n",
		"import {\n  QueryClient,\n} from '@tanstack/react-query'\nconst lazy = import('@tanstack/query-core')\n",
		"test('feed acceptance uses the real query client', async t => {})\n",
	}
	root := t.TempDir()
	for i, file := range files {
		full := filepath.Join(root, file)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(sources[i]), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cfg := &Config{Integrations: []Integration{{
		Name: "tanstack-query", Imports: []string{"@tanstack/react-query", "@tanstack/query-core"},
		Allowed: []string{files[0]}, Acceptance: []string{"feed acceptance uses the real query client", "missing"},
	}}}
	hits := scanIntegrations(root, cfg, files)
	if len(hits) != 3 || hits[0].Rule != "INT1:tanstack-query" || hits[0].File != files[1] || hits[0].Line != 3 ||
		hits[1].Rule != "INT1:tanstack-query" || hits[1].Line != 4 || hits[2].Rule != "INT2" || !strings.Contains(hits[2].Text, "missing") {
		t.Fatalf("unexpected integration hits: %+v", hits)
	}
}

func TestConfigIsConsistent(t *testing.T) {
	root, err := repoRoot()
	if err != nil {
		t.Skip("不在仓库内")
	}
	cfg, err := loadConfig(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range cfg.Tools {
		if tool.Path[0] == '~' {
			continue
		}
		if _, err := os.Stat(filepath.Join(root, tool.Path)); err != nil {
			t.Errorf("登记的工具不存在：%s", tool.Path)
		}
	}
	for _, in := range cfg.Integrations {
		if len(in.Imports) == 0 || len(in.Allowed) == 0 {
			t.Errorf("框架 %s 缺 imports / allowed", in.Name)
		}
	}
	for _, r := range builtinRules() {
		if r.Why == "" || r.Fix == "" {
			t.Errorf("规则 %s 缺 why / fix", r.ID)
		}
	}
}

func TestRepositoryIsClean(t *testing.T) {
	root, err := repoRoot()
	if err != nil {
		t.Skip("不在仓库内")
	}
	cfg, err := loadConfig(root)
	if err != nil {
		t.Fatal(err)
	}
	hits, err := scanAll(root, cfg)
	if err != nil {
		t.Fatal(err)
	}
	b, ok, err := loadBaseline(root)
	if err != nil || !ok {
		t.Fatalf("baseline: %v %v", ok, err)
	}
	if v, _ := compare(hits, b); len(v) > 0 {
		t.Fatalf("仓库有基线之外的违规，运行 go run ./tools/agentcheck check 查看：%d 处", len(v))
	}
}

func TestNestedDocsUpToDate(t *testing.T) {
	root, err := repoRoot()
	if err != nil {
		t.Skip("不在仓库内")
	}
	cfg, err := loadConfig(root)
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range nestedDocs(cfg) {
		have, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(path)))
		if err != nil || !sameText(have, want) {
			t.Errorf("%s 与 config.json 不一致：运行 go run ./tools/agentcheck docs --write", path)
		}
	}
}

// Windows 检出（core.autocrlf）后生成文件是 CRLF，内容一致必须视为最新。
func TestNestedDocsIgnoreLineEndings(t *testing.T) {
	if !sameText([]byte("# 标题\r\n- 一条\r\n"), "# 标题\n- 一条\n") {
		t.Fatal("CRLF 检出被误判为过期")
	}
	if sameText([]byte("# 标题\r\n- 改过\r\n"), "# 标题\n- 一条\n") {
		t.Fatal("内容不同却判为一致")
	}
}

// 文档引用了已经删掉的文件，下一个模型会照着去找、照着去做（第 2 步审查：12 份文档 68 处失效引用）。
func TestDocRefsFlagOnlyMissingPaths(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "src/desktop/backend/resolve"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "src/desktop/backend/resolve/store.go"), []byte("package resolve\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	doc := "见 `backend/resolve/store.go` 与 `src/desktop/backend/resolve/store.go`、`backend/resolve.Store`，\n" +
		"已删：`cmd/guanlan-market` 和 `scripts/market-link.ps1`；通配 `backend/datasets/*` 与占位 `docs/交接/<名字>.md` 不查。\n"
	if err := os.WriteFile(filepath.Join(root, "notes.md"), []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, h := range scanDocRefs(root, []string{"notes.md"}) {
		got = append(got, h.Text)
	}
	if strings.Join(got, ",") != "cmd/guanlan-market,scripts/market-link.ps1" {
		t.Fatalf("stale doc refs = %v", got)
	}
	// 子目录 README 写的是相对自己目录的路径（如前端 README 里的 `tools/x.mjs`），存在就不算失效。
	if err := os.MkdirAll(filepath.Join(root, "app/tools"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "app/tools/check.mjs"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "app/README.md"), []byte("运行 `tools/check.mjs`；旧的 `tools/gone.mjs` 已删。\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got = nil
	for _, h := range scanDocRefs(root, []string{"app/README.md"}) {
		got = append(got, h.Text)
	}
	if strings.Join(got, ",") != "tools/gone.mjs" {
		t.Fatalf("doc-relative refs = %v", got)
	}
}

func TestScanInitHooksFlagsOnlyInitReverseInjections(t *testing.T) {
	root := t.TempDir()
	file := "src/desktop/backend/data/sample_hooks.go"
	full := filepath.Join(root, filepath.FromSlash(file))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	src := `package data

func init() {
	capability.FakeHook = func() {}
	anomaly.ConfigureSink(nil)
	market.SetCustomHook(nil)
}

func StartupExplicit() {
	market.ConfigureTradingCalendarCache("ok")
}
`
	if err := os.WriteFile(full, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	hits := scanInitHooks(root, []string{file})
	if len(hits) != 3 {
		t.Fatalf("want 3 DS9 hits inside init() and 0 inside StartupExplicit, got %+v", hits)
	}
	for _, h := range hits {
		if h.Rule != "DS9" || h.File != file {
			t.Fatalf("unexpected hit: %+v", h)
		}
	}
}

// 问题族是规矩的骨架：每条规则恰好属于一族，每个轮子 / 守卫都有族，族的真源与标杆路径必须存在。
// 少了这条，新规则会游离在族之外，同类问题又回到「各写各的规则、各给各的修法」。
func TestFamiliesCoverEveryRuleExactlyOnce(t *testing.T) {
	root, err := repoRoot()
	if err != nil {
		t.Skip("不在仓库内")
	}
	cfg, err := loadConfig(root)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	owners := map[string][]string{}
	for _, f := range cfg.Families {
		if ids[f.ID] {
			t.Errorf("族 ID 重复：%s", f.ID)
		}
		ids[f.ID] = true
		if f.Title == "" || f.Rule == "" || f.Fix == "" {
			t.Errorf("族 %s 缺 title / rule / fix", f.ID)
		}
		for _, r := range f.Rules {
			owners[r] = append(owners[r], f.ID)
		}
		for _, d := range f.Detect {
			owners[d.ID] = append(owners[d.ID], f.ID)
			if d.Title == "" || d.Why == "" {
				t.Errorf("侦测器 %s 缺 title / why", d.ID)
			}
		}
		for _, p := range f.Owner {
			if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(p))); err != nil {
				t.Errorf("族 %s 的真源不存在：%s", f.ID, p)
			}
		}
	}
	for _, id := range allRuleIDs(cfg) {
		if got := owners[id]; len(got) != 1 {
			t.Errorf("规则 %s 应恰好属于一族，现在属于 %v", id, got)
		}
		delete(owners, id)
	}
	for id := range owners {
		t.Errorf("族里登记了不存在的规则：%s", id)
	}
	for _, g := range cfg.Guards {
		if !ids[g.Family] {
			t.Errorf("守卫 %s 的族 %q 不存在", g.Name, g.Family)
		}
	}
}

func testFamilyConfig() *Config {
	return &Config{
		Families: []Family{
			{ID: "F1", Title: "时间", Rule: "只能有一处", Owner: []string{"clock.go"}, Fix: "用 Clock", Rules: []string{"DS2"}},
			{ID: "F3", Title: "上游", Rule: "客户端只能有一处", Owner: []string{"source.go"}, Fix: "用 SourceJSONGet", Rules: []string{"DS7"}},
			{ID: "F6", Title: "形状", Rule: "一种结构", Fix: "用生成类型"},
		},
	}
}

// 同一族的命中放在一起，抬头带真源与唯一修法；进度按族汇总，没有侦测器的族写「未侦测」而不是 0。
func TestViolationsAreGroupedByFamily(t *testing.T) {
	cfg := testFamilyConfig()
	b := &Baseline{Counts: map[string]map[string]int{}, Sets: map[string][]string{}}
	hits := []Hit{
		{Rule: "DS7", File: "a.go", Line: 3, Text: "&http.Client{}"},
		{Rule: "DS2", File: "b.go", Line: 5, Text: "time.Now()"},
		{Rule: "DS7", File: "c.go", Line: 7, Text: "resty.New()"},
	}
	v, _ := compare(hits, b)
	var out strings.Builder
	printFindings(&out, cfg, v, nil, false)
	got := out.String()
	f1 := strings.Index(got, "━ F1 时间")
	f3 := strings.Index(got, "━ F3 上游")
	if f1 < 0 || f3 < 0 || f1 > f3 {
		t.Fatalf("应按族顺序分组输出：\n%s", got)
	}
	for _, want := range []string{"真源：source.go", "修法：用 SourceJSONGet"} {
		if !strings.Contains(got[f3:], want) {
			t.Fatalf("F3 抬头缺 %q：\n%s", want, got)
		}
	}
	if strings.Count(got, "━ F3") != 1 || !strings.Contains(got[f3:], "c.go:7") || !strings.Contains(got[f3:], "a.go:3") {
		t.Fatalf("两处 DS7 应同在 F3 一组：\n%s", got)
	}
	if p := cfg.familyProgress(&Baseline{Counts: map[string]map[string]int{"DS2": {"b.go": 4}, "DS7": {"a.go": 1}}}); p != "F1·4  F3·1  F6·未侦测" {
		t.Fatalf("按族计量的进度 = %q", p)
	}
}

func writeFiles(t *testing.T, root string, files map[string]string) []string {
	t.Helper()
	var out []string
	for p, src := range files {
		full := filepath.Join(root, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
		out = append(out, p)
	}
	return out
}

func hitTexts(hits []Hit) map[string][]string {
	out := map[string][]string{}
	for _, h := range hits {
		out[h.Rule] = append(out[h.Rule], h.File+"|"+h.Text)
	}
	for k := range out {
		sort.Strings(out[k])
	}
	return out
}

// 两种结构侦测器按「概念」查：换个名字、换个别名重写一份也拦得住；枚举列表、类型别名、变量时区不误报。
func TestStructuralDetectors(t *testing.T) {
	const D = "src/desktop/"
	root := t.TempDir()
	files := writeFiles(t, root, map[string]string{
		D + "backend/resolve/clock.go":   "package resolve\n\ntype Phase string\n",
		D + "backend/resolve/breaker.go": "package resolve\n\nfunc NewBreaker() int { return 0 }\nvar DefaultBreaker = NewBreaker()\n",
		D + "backend/market/calendar.go": "package market\n\nimport (\n\tr \"go-stock/backend/resolve\"\n\t\"net/http\"\n\t\"time\"\n)\n\n" +
			"type TradingPhase string\ntype Alias = TradingPhase\n\n" +
			"var b = r.NewBreaker()\nvar tr = &http.Transport{}\nvar loc, _ = time.LoadLocation(\"Asia/Shanghai\")\n\n" +
			"func zoneOf(z string) { time.LoadLocation(z) }\n",
		D + "backend/data/codes.go": "package data\n\nfunc normalizeLhbCode(s string) string { return s }\n" +
			"var markets = []string{\"sh\", \"sz\", \"bj\"}\nvar number = map[string]int{\"sh\": 1, \"sz\": 0, \"bj\": 2}\n" +
			"var segs = []string{\"60\", \"68\", \"00\"}\n",
		D + "backend/contract/code.go":           "package contract\n\nfunc NormalizeCode(s string) string { return s }\n",
		D + "frontend-react/src/lib/contract.ts": "export function normalizeCode(s: string) { return s }\n",
		D + "frontend-react/src/lib/format.ts":   "export function normalizeCode(s: string) { return s }\n",
	})
	sort.Strings(files)
	cfg := &Config{Families: []Family{
		{ID: "F1", Owner: []string{D + "backend/resolve/clock.go", D + "backend/market/calendar.go"}, Detect: []Detector{
			{ID: "F1-EX", Kind: "exclusive", Allow: []string{D + "backend/resolve/clock.go"}, Include: []string{D}, GoTypes: "^(Trading|Market|Session)?Phase$"},
			{ID: "F1-TZ", Kind: "callsite", Include: []string{D}, Calls: []CallSpec{{Func: "time#LoadLocation", Arg: `^"Asia/Shanghai"$`}}},
		}},
		{ID: "F2", Owner: []string{D + "backend/contract/code.go", D + "frontend-react/src/lib/contract.ts"}, Detect: []Detector{
			{ID: "F2-EX", Kind: "exclusive", Allow: []string{D + "backend/contract/code.go", D + "frontend-react/src/lib/contract.ts"}, Include: []string{D},
				GoFuncs: "(?i)^normali[sz]e\\w*codes?$", TSFuncs: "(?i)^normali[sz]e\\w*codes?$",
				GoTable: &LiteralTable{Pattern: "^(00|60|68)$", KeyPattern: "(?i)^(sh|sz|bj)$", Min: 3}},
		}},
		{ID: "F3", Detect: []Detector{{ID: "F3-CS", Kind: "callsite", Allow: []string{D + "backend/resolve/breaker.go"}, Include: []string{D},
			Calls: []CallSpec{{Func: "go-stock/backend/resolve#NewBreaker"}}, Composites: []string{"net/http#Transport"}}}},
	}}
	if err := registerDetectors(cfg); err != nil {
		t.Fatal(err)
	}
	defer func() { dynamicRules = map[string]Rule{} }()
	readLines := func(f string) []string {
		raw, _ := os.ReadFile(filepath.Join(root, filepath.FromSlash(f)))
		return strings.Split(string(raw), "\n")
	}
	got := hitTexts(scanDetectors(root, cfg, files, readLines))
	want := map[string][]string{
		"F1-EX": {D + "backend/market/calendar.go|type TradingPhase"},                                                                                                                                                           // 别名 Alias 不算
		"F1-TZ": {D + "backend/market/calendar.go|time.LoadLocation(…)"},                                                                                                                                                        // LoadLocation(z) 不算
		"F2-EX": {D + "backend/data/codes.go|func normalizeLhbCode", D + "backend/data/codes.go|字面量表（3 个号段 / 前缀）", D + "backend/data/codes.go|字面量表（3 个号段 / 前缀）", D + "frontend-react/src/lib/format.ts|function normalizeCode"}, // 市场枚举列表不算
		"F3-CS": {D + "backend/market/calendar.go|http.Transport{…}", D + "backend/market/calendar.go|resolve.NewBreaker(…)"},
	}
	for rule, w := range want {
		if strings.Join(got[rule], "\n") != strings.Join(w, "\n") {
			t.Errorf("%s:\n got  %q\n want %q", rule, got[rule], w)
		}
	}
	if len(got) != len(want) {
		t.Errorf("多出的规则命中：%v", got)
	}
	if ruleInfo("F3-CS").Kind != "count" || cfg.familyOfRule("F3-CS") != "F3" {
		t.Errorf("侦测器应登记为计数棘轮并归本族：%+v", ruleInfo("F3-CS"))
	}
}

// 清零后把侦测器改成 hard：出现即失败，不再受基线保护。
func TestHardDetectorFailsWithoutBaseline(t *testing.T) {
	defer func() { dynamicRules = map[string]Rule{} }()
	cfg := &Config{Families: []Family{{ID: "F3", Detect: []Detector{{ID: "F3-CS", Kind: "callsite", Hard: true}}}}}
	if err := registerDetectors(cfg); err != nil {
		t.Fatal(err)
	}
	b := &Baseline{Counts: map[string]map[string]int{"F3-CS": {"a.go": 5}}, Sets: map[string][]string{}}
	v, _ := compare([]Hit{{Rule: "F3-CS", File: "a.go", Line: 1}}, b)
	if ruleInfo("F3-CS").Kind != "hard" || len(v) != 1 {
		t.Fatalf("hard 侦测器应无视基线直接失败：kind=%s violations=%+v", ruleInfo("F3-CS").Kind, v)
	}
}

func TestRegisterDetectorsRejectsBadSpecs(t *testing.T) {
	defer func() { dynamicRules = map[string]Rule{} }()
	for _, cfg := range []*Config{
		{Families: []Family{{ID: "F1", Detect: []Detector{{ID: "DS2", Kind: "callsite"}}}}},                             // 与静态规则重名
		{Families: []Family{{ID: "F1", Detect: []Detector{{ID: "X", Kind: "callsite"}, {ID: "X", Kind: "exclusive"}}}}}, // 重复
		{Families: []Family{{ID: "F1", Detect: []Detector{{ID: "Y", Kind: "regex"}}}}},                                  // 不认识的种类
		{Families: []Family{{ID: "F7", Detect: []Detector{{ID: "Z", Kind: "layering"}}}}},                               // 已删：分层交给 depguard / dependency-cruiser
		{Families: []Family{{ID: "F2", Detect: []Detector{{ID: "W", Kind: "vector"}}}}},                                 // 已删：写一行注释就能骗过
	} {
		if registerDetectors(cfg) == nil {
			t.Errorf("应拒绝：%+v", cfg.Families[0].Detect)
		}
	}
}

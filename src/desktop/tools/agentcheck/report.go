package main

import (
	"fmt"
	"os/exec"
	"regexp"
	"sort"
	"strings"
)

func git(root string, args ...string) string {
	cmd := exec.Command("git", append([]string{"-c", "core.quotepath=false"}, args...)...)
	cmd.Dir = root
	out, _ := cmd.Output()
	return strings.TrimSpace(string(out))
}

var (
	addedExportedGo = regexp.MustCompile(`(?m)^\+func (?:\([^)]*\)\s*)?([A-Z]\w*)\(`)
	removedTestGo   = regexp.MustCompile(`(?m)^-func (Test\w+)\(`)
	addedTestGo     = regexp.MustCompile(`(?m)^\+func (Test\w+)\(`)
	addedGetenv     = regexp.MustCompile(`(?m)^\+.*os\.(Getenv|LookupEnv)\("([A-Z_]+)`)
)

// cmdReport 变更摘要：把「改了什么」自动摆出来（新文件、导出函数、环境变量、依赖、删掉的测试、门禁结果）；只摆事实，不出问答题。
func cmdReport(root string, cfg *Config, args []string) int {
	base := ""
	for i := 0; i < len(args); i++ {
		if args[i] == "--base" && i+1 < len(args) {
			base = args[i+1]
		}
	}
	if base == "" {
		base = git(root, "merge-base", "HEAD", "origin/main")
		if base == "" {
			base = "HEAD~1"
		}
	}
	status := git(root, "diff", "--name-status", base)
	untracked := git(root, "ls-files", "--others", "--exclude-standard")
	diff := git(root, "diff", base)

	fmt.Printf("## 变更摘要（agentcheck report，基准 %s）\n\n", short(base))
	added, deleted, modified := 0, 0, 0
	areas := map[string]int{}
	var newFiles []string
	for _, l := range strings.Split(status, "\n") {
		f := strings.Fields(l)
		if len(f) < 2 {
			continue
		}
		path := f[len(f)-1]
		areas[area(path)]++
		switch f[0][0] {
		case 'A':
			added++
			newFiles = append(newFiles, path)
		case 'D':
			deleted++
		default:
			modified++
		}
	}
	for _, u := range strings.Split(untracked, "\n") {
		if u != "" {
			added++
			newFiles = append(newFiles, u+"（未跟踪）")
			areas[area(u)]++
		}
	}
	fmt.Printf("- 文件：新增 %d、修改 %d、删除 %d；涉及：%s\n", added, modified, deleted, fmtAreas(areas))
	if len(newFiles) > 0 {
		fmt.Println("- 新增文件：" + strings.Join(limit(newFiles, 30), "、"))
	}
	var fns []string
	for _, f := range uniq(matchAll(addedExportedGo, diff)) {
		if !strings.HasPrefix(f, "Test") && !strings.HasPrefix(f, "Benchmark") {
			fns = append(fns, f)
		}
	}
	if len(fns) > 0 {
		fmt.Println("- 新增导出函数：" + strings.Join(limit(fns, 40), "、"))
	}
	if envs := uniq(matchAll2(addedGetenv, diff)); len(envs) > 0 {
		fmt.Println("- ⚠ 新增环境变量读取：" + strings.Join(envs, "、"))
	}
	if dep := depChanges(diff); dep != "" {
		fmt.Println("- 依赖变化：" + dep)
	}
	removed, addedT := uniq(matchAll(removedTestGo, diff)), uniq(matchAll(addedTestGo, diff))
	if len(removed) > 0 {
		fmt.Println("- ⚠ 删除的测试：" + strings.Join(limit(removed, 30), "、"))
	}
	if len(addedT) > 0 {
		fmt.Println("- 新增的测试：" + strings.Join(limit(addedT, 30), "、"))
	}
	hits, err := scanAll(root, cfg)
	if err == nil {
		if b, ok, _ := loadBaseline(root); ok {
			v, s := compare(hits, b)
			fmt.Printf("- agentcheck check：新违规 %d 处，可收紧 %d 处\n", len(v), len(s))
			if fams := violatedFamilies(cfg, v); len(fams) > 0 {
				fmt.Println("- 新违规涉及的问题族：" + strings.Join(fams, "、") + "（按各族修法改，见 agentcheck check 输出）")
			}
			fmt.Println("- 问题族进度（基线剩余，按族计量）：" + cfg.familyProgress(b))
		}
	}

	return 0
}

func short(ref string) string {
	if len(ref) > 10 {
		return ref[:10]
	}
	return ref
}

func area(path string) string {
	parts := strings.Split(path, "/")
	if len(parts) >= 4 && parts[0] == "src" {
		return strings.Join(parts[:4], "/")
	}
	if len(parts) >= 2 {
		return strings.Join(parts[:2], "/")
	}
	return path
}

func fmtAreas(m map[string]int) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return m[keys[i]] > m[keys[j]] })
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		out = append(out, fmt.Sprintf("%s(%d)", k, m[k]))
	}
	return strings.Join(limit(out, 8), " ")
}

func matchAll(re *regexp.Regexp, s string) []string {
	var out []string
	for _, m := range re.FindAllStringSubmatch(s, -1) {
		out = append(out, m[1])
	}
	return out
}

func matchAll2(re *regexp.Regexp, s string) []string {
	var out []string
	for _, m := range re.FindAllStringSubmatch(s, -1) {
		out = append(out, m[2])
	}
	return out
}

func uniq(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

func limit(in []string, n int) []string {
	if len(in) <= n {
		return in
	}
	return append(in[:n:n], fmt.Sprintf("……共 %d 项", len(in)))
}

// depChanges go.mod / package.json 里新增的依赖行。
func depChanges(diff string) string {
	var out []string
	file := ""
	for _, l := range strings.Split(diff, "\n") {
		if strings.HasPrefix(l, "+++ b/") {
			file = strings.TrimPrefix(l, "+++ b/")
			continue
		}
		if !strings.HasPrefix(l, "+") || strings.HasPrefix(l, "+++") {
			continue
		}
		t := strings.TrimSpace(strings.TrimPrefix(l, "+"))
		switch {
		case strings.HasSuffix(file, "go.mod") && strings.Contains(t, "/") && !strings.HasPrefix(t, "//"):
			out = append(out, t)
		case strings.HasSuffix(file, "package.json") && strings.Contains(t, "\":") && strings.Contains(t, "^"):
			out = append(out, t)
		}
	}
	return strings.Join(limit(out, 15), "；")
}

// violatedFamilies 新违规涉及的族（按 config.json 顺序，带标题）。
func violatedFamilies(cfg *Config, v []Finding) []string {
	seen := map[string]bool{}
	for _, f := range v {
		seen[cfg.familyOfFinding(f)] = true
	}
	var out []string
	for _, f := range cfg.Families {
		if seen[f.ID] {
			out = append(out, f.ID+" "+f.Title)
		}
	}
	if seen[""] {
		out = append(out, "未归族")
	}
	return out
}

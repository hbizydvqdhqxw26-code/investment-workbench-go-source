package main

import (
	"fmt"
	"os/exec"
	"sort"
	"strings"
)

// changedFiles 工作区相对 HEAD 的改动 + 未跟踪文件（仓库根相对）。
func changedFiles(root string) []string {
	seen := map[string]bool{}
	var out []string
	for _, args := range [][]string{{"diff", "--name-only", "HEAD"}, {"ls-files", "--others", "--exclude-standard"}} {
		cmd := exec.Command("git", append([]string{"-c", "core.quotepath=false"}, args...)...)
		cmd.Dir = root
		raw, err := cmd.Output()
		if err != nil {
			continue
		}
		for _, l := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
			if l != "" && !seen[l] {
				seen[l] = true
				out = append(out, l)
			}
		}
	}
	return out
}

func normPath(p string) string {
	p = strings.TrimPrefix(strings.ReplaceAll(p, "\\", "/"), "./")
	// 允许从 src/desktop 内给相对路径
	for _, prefix := range []string{"src/", "docs/", "AGENTS.md", "CLAUDE.md"} {
		if strings.HasPrefix(p, prefix) {
			return p
		}
	}
	return "src/desktop/" + p
}

func cmdBrief(root string, cfg *Config, args []string) int {
	var paths []string
	for _, a := range args {
		if a == "--changed" {
			paths = append(paths, changedFiles(root)...)
			continue
		}
		paths = append(paths, normPath(a))
	}
	matches := func(prefix string) bool {
		if len(paths) == 0 {
			return true
		}
		for _, p := range paths {
			if strings.HasPrefix(p, prefix) || strings.HasPrefix(prefix, p) {
				return true
			}
		}
		return false
	}

	// 只列能直接用的事实：这些路径下的现成工具与第三方框架边界。规矩本身在 AGENTS.md
	// 与各目录自动加载的 AGENTS.md / CLAUDE.md 里，这里不再复述。
	if len(paths) > 0 {
		fmt.Println("范围：", strings.Join(paths, "  "))
	}

	printed := false
	for _, in := range cfg.Integrations {
		hit := false
		for _, a := range in.Allowed {
			hit = hit || matches(a)
		}
		if !hit {
			continue
		}
		if !printed {
			fmt.Println("涉及的第三方框架（只在允许目录里用官方部件，不在外面再包一层）：")
			printed = true
		}
		fmt.Printf("  [%s] 允许目录：%s\n    官方入口：%s\n", in.Name, strings.Join(in.Allowed, "、"), in.Official)
		for _, d := range in.Do {
			fmt.Println("    用：" + d)
		}
		for _, d := range in.Dont {
			fmt.Println("    不许：" + d)
		}
		if len(in.Acceptance) > 0 {
			fmt.Println("    证明接通的端到端测试：" + strings.Join(in.Acceptance, "、"))
		}
	}

	var tools []Tool
	for _, t := range cfg.Tools {
		if len(paths) == 0 {
			tools = append(tools, t)
			continue
		}
		for _, a := range t.Areas {
			if matches(a) {
				tools = append(tools, t)
				break
			}
		}
	}
	if len(tools) > 0 {
		sort.Slice(tools, func(i, j int) bool { return tools[i].Path < tools[j].Path })
		fmt.Println("已有工具（先用 / 先扩展它们，别另写脚本）：")
		for _, t := range tools {
			fmt.Printf("  %s — %s", t.Path, t.Purpose)
			if t.UseWhen != "" {
				fmt.Printf("（%s）", t.UseWhen)
			}
			fmt.Println()
		}
	}

	if !printed && len(tools) == 0 {
		fmt.Println("这些路径下没有登记的现成工具，也不涉及第三方框架边界。")
	}
	return 0
}

// agentcheck：给编码模型用的收工门禁，把反复出现的问题变成可执行的检查（棘轮：只许变少）。
//
//	agentcheck check [--hook]              收工前必跑：全部静态规则；--hook 供钩子使用
//	agentcheck deadcode                    较慢：官方 deadcode 找「没人调用的函数」（棘轮）
//	agentcheck baseline --shrink           违规减少后收紧基线（只降不升）
//	agentcheck baseline --accept RULE FILE --reason "..."   确有必要时放宽一处（理由写进基线，进 diff 审阅）
//	agentcheck baseline --adopt RULE --reason "..."         新侦测器上线时把现状记成初始基线
//	agentcheck brief [路径...|--changed]   按需：这些路径下的现成工具与第三方框架边界
//	agentcheck report [--base REF]         按需：自动变更摘要（新增文件 / 导出函数 / 依赖 / 删除的测试 / 门禁结果）
//	agentcheck rules                       按问题族列出全部规则与已有守卫
//	agentcheck docs [--write]              由 config.json 生成各目录的 AGENTS.md / CLAUDE.md
//
// 新检查先用官方工具表达（golangci-lint / dependency-cruiser / ast-grep）；表达不了再在 rules.go 加规则（带 why / fix）。
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	args := os.Args[1:]
	if len(args) == 0 {
		args = []string{"check"}
	}
	root, err := repoRoot()
	if err != nil {
		fatal(err)
	}
	cfg, err := loadConfig(root)
	if err != nil {
		fatal(err)
	}
	switch args[0] {
	case "brief":
		os.Exit(cmdBrief(root, cfg, args[1:]))
	case "check":
		os.Exit(cmdCheck(root, cfg, args[1:]))
	case "report":
		os.Exit(cmdReport(root, cfg, args[1:]))
	case "deadcode":
		os.Exit(cmdDeadcode(root, cfg, args[1:]))
	case "baseline":
		os.Exit(cmdBaseline(root, cfg, args[1:]))
	case "rules":
		os.Exit(cmdRules(root, cfg))
	case "docs":
		os.Exit(cmdDocs(root, cfg, args[1:]))
	case "-h", "--help", "help":
		fmt.Println(usage)
	default:
		fmt.Fprintf(os.Stderr, "未知子命令 %q\n%s\n", args[0], usage)
		os.Exit(2)
	}
}

const usage = `agentcheck brief [路径...|--changed] | check [--hook] | report [--base REF] | deadcode | baseline --shrink|--init|--adopt RULE --reason TEXT|--accept RULE FILE --reason TEXT | rules | docs [--write]`

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "agentcheck:", err)
	os.Exit(2)
}

// repoRoot 从当前目录向上找 .git。
func repoRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("找不到仓库根（.git）")
		}
		dir = parent
	}
}

// moduleDir Go 模块根（src/desktop）。
func moduleDir(root string) string { return filepath.Join(root, "src", "desktop") }

func rel(root, path string) string {
	r, err := filepath.Rel(root, path)
	if err != nil {
		return filepath.ToSlash(path)
	}
	return filepath.ToSlash(r)
}

func hasAnyPrefix(s string, prefixes []string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

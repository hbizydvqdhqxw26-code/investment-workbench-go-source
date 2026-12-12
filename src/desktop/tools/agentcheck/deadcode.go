package main

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
)

// deadcodeVersion 固定版本，避免各机器结果不同。用官方工具，不自己写可达性分析。
const deadcodeVersion = "golang.org/x/tools/cmd/deadcode@v0.53.0"

var deadRule = Rule{ID: "DEAD1", Kind: "set", Title: "新增了没有任何调用方的函数（含测试在内都不可达）",
	Why: "「接了一半」的适配层、包装层通常表现为没人调用的函数；它们让下一个模型以为功能已经接通",
	Fix: "接通它（补上真实调用方与端到端测试）或删掉；确属对外接口（Wails 绑定 / MCP 工具）就在基线里写理由"}

var deadLineRe = regexp.MustCompile(`^(.+?):\d+:\d+: unreachable func: (.+)$`)

// goVersion 读 go.mod 的 go 指令，用同版本工具链跑 deadcode（否则老工具链会报「需要更新的 Go」）。
func goVersion(mod string) string {
	raw, err := os.ReadFile(filepath.Join(mod, "go.mod"))
	if err != nil {
		return ""
	}
	sc := bufio.NewScanner(bytes.NewReader(raw))
	for sc.Scan() {
		if f := strings.Fields(sc.Text()); len(f) == 2 && f[0] == "go" {
			return f[1]
		}
	}
	return ""
}

func runDeadcode(root string) ([]string, error) {
	mod := moduleDir(root)
	env := os.Environ()
	if os.Getenv("GOTOOLCHAIN") == "" {
		if v := goVersion(mod); v != "" {
			env = append(env, "GOTOOLCHAIN=go"+v)
		}
	}
	// 工具本身按本机平台编译（go run 会继承 GOOS，Windows 上会编出 Linux 程序而无法执行）。
	bin, err := os.MkdirTemp("", "agentcheck-deadcode-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(bin)
	install := exec.Command("go", "install", deadcodeVersion)
	install.Dir = mod
	install.Env = append(slices.Clone(env), "GOBIN="+bin, "GOWORK=off")
	if out, err := install.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("deadcode 安装失败：%v\n%s", err, truncate(string(out), 2000))
	}
	exe := filepath.Join(bin, "deadcode")
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	// Analyze both sets of entry points in one graph so desktop consumers count
	// as real callers of product functions. Keep the workspace outside the repo.
	work := filepath.Join(bin, "go.work")
	product := filepath.Join(root, "src", "marketdata")
	sqliteStub := filepath.Join(product, "third_party", "mattn-sqlite3-stub")
	content := fmt.Sprintf("go %s\n\nuse (\n\t%q\n\t%q\n)\n\nreplace github.com/mattn/go-sqlite3 => %q\n",
		goVersion(mod), mod, product, sqliteStub)
	if err := os.WriteFile(work, []byte(content), 0o600); err != nil {
		return nil, err
	}
	cmd := exec.Command(exe, "-test", "./src/desktop/...", "./src/marketdata/...")
	cmd.Dir = root
	// 分析固定 GOOS=linux：Windows 专属文件会改变可达性，各机器结果必须一致才能做棘轮。
	cmd.Env = append(env, "GOOS=linux", "GOARCH=amd64", "CGO_ENABLED=0", "GOWORK="+work)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("deadcode 运行失败：%v\n%s", err, truncate(stderr.String(), 2000))
	}
	var keys []string
	for _, line := range strings.Split(string(out), "\n") {
		m := deadLineRe.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil {
			continue
		}
		// 不带行号：行号会随编辑漂移。键 = 仓库根相对文件 # 函数名。
		keys = append(keys, filepath.ToSlash(m[1])+"#"+m[2])
	}
	return keys, nil
}

func cmdDeadcode(root string, cfg *Config, args []string) int {
	keys, err := runDeadcode(root)
	if err != nil {
		fatal(err)
	}
	b, _, err := loadBaseline(root)
	if err != nil {
		fatal(err)
	}
	if len(args) > 0 && (args[0] == "--init" || args[0] == "--shrink") {
		if args[0] == "--init" && len(b.Sets["DEAD1"]) > 0 {
			fmt.Fprintln(os.Stderr, "DEAD1 基线已存在；只能 --shrink")
			return 2
		}
		if args[0] == "--shrink" {
			have := map[string]bool{}
			for _, k := range keys {
				have[k] = true
			}
			kept := b.Sets["DEAD1"][:0]
			for _, k := range b.Sets["DEAD1"] {
				if have[k] {
					kept = append(kept, k)
				}
			}
			keys = kept
		}
		b.Sets["DEAD1"] = keys
		if err := saveBaseline(root, b); err != nil {
			fatal(err)
		}
		fmt.Printf("DEAD1 基线：%d 个不可达函数\n", len(keys))
		return 0
	}
	allowed := map[string]bool{}
	for _, k := range b.Sets["DEAD1"] {
		allowed[k] = true
	}
	var fresh []string
	have := map[string]bool{}
	for _, k := range keys {
		have[k] = true
		if !allowed[k] {
			fresh = append(fresh, k)
		}
	}
	gone := 0
	for _, k := range b.Sets["DEAD1"] {
		if !have[k] {
			gone++
		}
	}
	if len(fresh) == 0 {
		fmt.Printf("✓ deadcode：没有新增不可达函数（存量 %d", len(keys))
		if gone > 0 {
			fmt.Printf("，已清掉 %d 个：运行 agentcheck deadcode --shrink 收紧基线", gone)
		}
		fmt.Println("）")
		return 0
	}
	fmt.Printf("✗ [DEAD1] %s\n  为什么：%s\n  怎么改：%s\n", deadRule.Title, deadRule.Why, deadRule.Fix)
	for _, k := range fresh {
		fmt.Println("    " + k)
	}
	return 1
}

package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const generatedMark = "<!-- 由 agentcheck docs 从 src/desktop/tools/agentcheck/config.json 生成，勿手改 -->"

// nestedDocs 由 config.json 的 scopes 生成各目录的 AGENTS.md（Codex 读）与 CLAUDE.md（Claude 读，导入 AGENTS.md）。
// 规矩的唯一来源是 config.json：文档与门禁不会各说各话。
func nestedDocs(cfg *Config) map[string]string {
	out := map[string]string{}
	for _, s := range cfg.Scopes {
		if !strings.HasSuffix(s.Prefix, "/") {
			continue
		}
		var b bytes.Buffer
		fmt.Fprintf(&b, "%s\n# %s\n\n", generatedMark, s.Title)
		fmt.Fprintln(&b, "先读仓库根 AGENTS.md。收工前：`agentcheck check`；要找这个目录的现成工具或框架边界：`agentcheck brief "+s.Prefix+"`。")
		fmt.Fprintln(&b)
		for _, n := range s.Notes {
			fmt.Fprintln(&b, "- "+n)
		}
		if len(s.Read) > 0 {
			fmt.Fprintln(&b, "\n按需阅读（不要通读全部文档）：")
			for _, r := range s.Read {
				fmt.Fprintln(&b, "- "+r)
			}
		}
		if len(s.Commands) > 0 {
			fmt.Fprintln(&b, "\n收工前运行：")
			for _, c := range s.Commands {
				fmt.Fprintln(&b, "- `"+c+"`")
			}
		}
		for _, in := range cfg.Integrations {
			if !hasAnyPrefix(s.Prefix, in.Allowed) && !hasAnyPrefix(strings.TrimSuffix(s.Prefix, "/"), in.Allowed) {
				continue
			}
			fmt.Fprintf(&b, "\n框架 %s：只用官方部件（%s）\n", in.Name, in.Official)
			for _, d := range in.Do {
				fmt.Fprintln(&b, "- 用："+d)
			}
			for _, d := range in.Dont {
				fmt.Fprintln(&b, "- 不许："+d)
			}
			if len(in.Acceptance) > 0 {
				fmt.Fprintln(&b, "- 端到端验收测试："+strings.Join(in.Acceptance, "、"))
			}
		}
		out[s.Prefix+"AGENTS.md"] = b.String()
		out[s.Prefix+"CLAUDE.md"] = generatedMark + "\n@AGENTS.md\n"
	}
	return out
}

// sameText 忽略换行风格比较：Windows 上 git 默认把检出的文件转成 CRLF，内容一致不算过期。
func sameText(have []byte, want string) bool {
	return strings.ReplaceAll(string(have), "\r\n", "\n") == want
}

func cmdDocs(root string, cfg *Config, args []string) int {
	write := len(args) > 0 && args[0] == "--write"
	stale := 0
	for path, want := range nestedDocs(cfg) {
		full := filepath.Join(root, filepath.FromSlash(path))
		have, err := os.ReadFile(full)
		if err == nil && sameText(have, want) {
			continue
		}
		if err == nil && !bytes.HasPrefix(have, []byte(generatedMark)) {
			fmt.Fprintf(os.Stderr, "%s 是手写文件，不覆盖：请把内容并入 config.json 的 scopes 后删掉它\n", path)
			stale++
			continue
		}
		if write {
			if err := os.WriteFile(full, []byte(want), 0o644); err != nil {
				fatal(err)
			}
			fmt.Println("已生成 " + path)
			continue
		}
		fmt.Println("过期：" + path)
		stale++
	}
	if stale > 0 && !write {
		fmt.Println("运行 agentcheck docs --write 重新生成")
		return 1
	}
	return 0
}

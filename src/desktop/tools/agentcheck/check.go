package main

import (
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
)

// Finding 与基线比较后的一条结论。
type Finding struct {
	Rule    string
	File    string
	Allowed int
	Now     int
	Hits    []Hit
	Stale   bool // 违规比基线少了：要收紧基线
}

// compare 把命中与基线对比：超出基线 / 硬规则命中 = 违规；低于基线 = 可收紧。
func compare(hits []Hit, b *Baseline) (violations, stale []Finding) {
	type key struct{ rule, file string }
	counts := map[key][]Hit{}
	for _, h := range hits {
		switch ruleInfo(h.Rule).Kind {
		case "hard":
			violations = append(violations, Finding{Rule: h.Rule, File: h.File, Now: 1, Hits: []Hit{h}})
		default:
			k := key{h.Rule, h.File}
			counts[k] = append(counts[k], h)
		}
	}
	for k, hs := range counts {
		allowed := b.Counts[k.rule][k.file]
		if len(hs) > allowed {
			violations = append(violations, Finding{Rule: k.rule, File: k.file, Allowed: allowed, Now: len(hs), Hits: hs})
		} else if len(hs) < allowed {
			stale = append(stale, Finding{Rule: k.rule, File: k.file, Allowed: allowed, Now: len(hs), Stale: true})
		}
	}
	for rule, m := range b.Counts {
		if strings.HasPrefix(rule, "DEAD") {
			continue
		}
		for file, allowed := range m {
			if _, ok := counts[key{rule, file}]; !ok && allowed > 0 {
				stale = append(stale, Finding{Rule: rule, File: file, Allowed: allowed, Stale: true})
			}
		}
	}
	sortFindings(violations)
	sortFindings(stale)
	return violations, stale
}

func sortFindings(fs []Finding) {
	sort.Slice(fs, func(i, j int) bool {
		if fs[i].Rule != fs[j].Rule {
			return fs[i].Rule < fs[j].Rule
		}
		return fs[i].File < fs[j].File
	})
}

func printFindings(w io.Writer, cfg *Config, violations, stale []Finding, brief bool) {
	if len(violations) > 0 {
		// 按族分组：同一族的命中放在一起，抬头给出真源、标杆与唯一修法。
		sort.SliceStable(violations, func(i, j int) bool {
			return cfg.familyOrder(cfg.familyOfFinding(violations[i])) < cfg.familyOrder(cfg.familyOfFinding(violations[j]))
		})
		fmt.Fprintf(w, "✗ %d 处新违规（基线之外）：\n", len(violations))
		lastFamily, lastRule := "\x00", ""
		for _, v := range violations {
			info := ruleInfo(v.Rule)
			if fam := cfg.familyOfFinding(v); fam != lastFamily {
				fmt.Fprintln(w)
				printFamilyHeader(w, cfg.family(fam), "")
				lastFamily, lastRule = fam, ""
			}
			if v.Rule != lastRule {
				fmt.Fprintf(w, "\n  [%s] %s\n    为什么：%s\n    怎么改：%s\n", v.Rule, info.Title, info.Why, info.Fix)
				lastRule = v.Rule
			}
			if info.Kind == "count" {
				fmt.Fprintf(w, "    %s  基线 %d → 现在 %d\n", v.File, v.Allowed, v.Now)
			}
			for i, h := range v.Hits {
				if brief && i >= 3 {
					fmt.Fprintf(w, "      …… 另有 %d 处\n", len(v.Hits)-3)
					break
				}
				loc := h.File
				if h.Line > 0 {
					loc += ":" + strconv.Itoa(h.Line)
				}
				fmt.Fprintf(w, "      %s  %s\n", loc, truncate(h.Text, 120))
			}
		}
		fmt.Fprintln(w)
		fmt.Fprintln(w, "同一族的问题按同一修法改；确有必要放宽：agentcheck baseline --accept RULE FILE --reason \"为什么不能按「修法」做\"（理由进 diff 供审阅）")
	}
	if len(stale) > 0 {
		fmt.Fprintf(w, "↓ %d 处已改好，基线可以收紧：运行 agentcheck baseline --shrink 并一起提交\n", len(stale))
		if !brief {
			for _, s := range stale {
				fam := cfg.familyOfFinding(s)
				if fam == "" {
					fam = "未归族"
				}
				fmt.Fprintf(w, "    [%s %s] %s  基线 %d → 现在 %d\n", fam, s.Rule, s.File, s.Allowed, s.Now)
			}
		}
	}
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

func cmdCheck(root string, cfg *Config, args []string) int {
	hook := len(args) > 0 && args[0] == "--hook"
	hits, err := scanAll(root, cfg)
	if err != nil {
		fatal(err)
	}
	b, exists, err := loadBaseline(root)
	if err != nil {
		fatal(err)
	}
	if !exists {
		fmt.Fprintln(os.Stderr, "没有 baseline.json：先运行 agentcheck baseline --init")
		return 2
	}
	violations, stale := compare(hits, b)
	out := io.Writer(os.Stdout)
	if hook {
		out = os.Stderr
	}
	if len(violations) == 0 && len(stale) == 0 {
		if !hook {
			fmt.Printf("✓ agentcheck：没有新违规（%d 个问题族、%d 条规则，命中均在基线内）\n", len(cfg.Families), len(allRuleIDs(cfg)))
		}
		return 0
	}
	printFindings(out, cfg, violations, stale, hook)
	if len(violations) > 0 {
		if hook {
			return 2 // Claude Code Stop 钩子：退出码 2 会把 stderr 反馈给模型并要求继续处理
		}
		return 1
	}
	if hook {
		return 2
	}
	return 1
}

func cmdBaseline(root string, cfg *Config, args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "用法：agentcheck baseline --init | --shrink | --adopt RULE --reason TEXT | --accept RULE FILE --reason TEXT")
		return 2
	}
	hits, err := scanAll(root, cfg)
	if err != nil {
		fatal(err)
	}
	b, exists, err := loadBaseline(root)
	if err != nil {
		fatal(err)
	}
	current := &Baseline{Counts: map[string]map[string]int{}, Sets: map[string][]string{}}
	for _, h := range hits {
		switch ruleInfo(h.Rule).Kind {
		case "count":
			if current.Counts[h.Rule] == nil {
				current.Counts[h.Rule] = map[string]int{}
			}
			current.Counts[h.Rule][h.File]++
		}
	}
	switch args[0] {
	case "--init":
		if exists {
			fmt.Fprintln(os.Stderr, "baseline.json 已存在；只能 --shrink 或 --accept")
			return 2
		}
		current.Sets = mergeDead(current.Sets, b.Sets)
		if err := saveBaseline(root, current); err != nil {
			fatal(err)
		}
		fmt.Println("已写入初始基线（hard 规则不进基线，必须当场修）")
	case "--shrink":
		for rule, m := range b.Counts {
			if strings.HasPrefix(rule, "DEAD") {
				continue
			}
			for file, allowed := range m {
				now := current.Counts[rule][file]
				if now < allowed {
					if now == 0 {
						delete(m, file)
					} else {
						m[file] = now
					}
				}
			}
		}
		if err := saveBaseline(root, b); err != nil {
			fatal(err)
		}
		fmt.Println("基线已收紧（只降不升）")
	case "--adopt":
		// 新侦测器上线：把现状做成它的初始基线（只许用于还没有基线的规则；之后只降不升）。
		if len(args) < 4 || args[2] != "--reason" || strings.TrimSpace(args[3]) == "" {
			fmt.Fprintln(os.Stderr, "用法：agentcheck baseline --adopt RULE --reason \"为什么现在上线、现状为何先记账\"")
			return 2
		}
		rule, reason := args[1], args[3]
		if _, ok := dynamicRules[rule]; !ok {
			fmt.Fprintln(os.Stderr, rule+" 不是 config.json 里声明的侦测器；静态规则用 --accept")
			return 2
		}
		if len(b.Counts[rule]) > 0 {
			fmt.Fprintln(os.Stderr, rule+" 已有基线：只能 --shrink 或逐个 --accept")
			return 2
		}
		total := 0
		for _, n := range current.Counts[rule] {
			total += n
		}
		if total > 0 {
			b.Counts[rule] = current.Counts[rule]
		}
		b.Accepted = append(b.Accepted, Accepted{Rule: rule, File: "*", Reason: reason, Count: total})
		if err := saveBaseline(root, b); err != nil {
			fatal(err)
		}
		fmt.Printf("已为 %s 建立初始基线：%d 处（理由已记录）\n", rule, total)
	case "--accept":
		if len(args) < 5 || args[3] != "--reason" || strings.TrimSpace(args[4]) == "" {
			fmt.Fprintln(os.Stderr, "用法：agentcheck baseline --accept RULE FILE --reason \"理由\"")
			return 2
		}
		rule, file, reason := args[1], args[2], args[4]
		switch ruleInfo(rule).Kind {
		case "count":
			if b.Counts[rule] == nil {
				b.Counts[rule] = map[string]int{}
			}
			b.Counts[rule][file] = current.Counts[rule][file]
			b.Accepted = append(b.Accepted, Accepted{Rule: rule, File: file, Reason: reason, Count: current.Counts[rule][file]})
		default:
			fmt.Fprintln(os.Stderr, rule+" 是硬规则，不能放宽：按「怎么改」修")
			return 2
		}
		if err := saveBaseline(root, b); err != nil {
			fatal(err)
		}
		fmt.Printf("已放宽 %s %s（理由已记录）\n", rule, file)
	default:
		fmt.Fprintln(os.Stderr, "未知参数 "+args[0])
		return 2
	}
	return 0
}

func mergeDead(dst, src map[string][]string) map[string][]string {
	for k, v := range src {
		if strings.HasPrefix(k, "DEAD") {
			dst[k] = v
		}
	}
	return dst
}

func cmdRules(root string, cfg *Config) int {
	fmt.Println("agentcheck 规则，按问题族列出（check 运行；DEAD1 由 deadcode 子命令运行）：")
	b, _, _ := loadBaseline(root)
	if b != nil {
		fmt.Println("各族基线剩余：" + cfg.familyProgress(b))
	}
	for i := range cfg.Families {
		f := &cfg.Families[i]
		fmt.Println()
		printFamilyHeader(os.Stdout, f, "")
		for _, id := range f.Rules {
			r := ruleInfo(id)
			if id == deadRule.ID {
				r = deadRule
			}
			fmt.Printf("  %-5s %-5s %s\n        为什么：%s\n        怎么改：%s\n", r.ID, r.Kind, r.Title, r.Why, r.Fix)
		}
		for _, d := range f.Detect {
			fmt.Printf("  %-5s %-9s %s\n        为什么：%s\n", d.ID, d.Kind, d.Title, d.Why)
		}
		for _, g := range cfg.Guards {
			if g.Family == f.ID {
				fmt.Printf("  守卫  %s（%s）：%s；运行：%s\n", g.Name, g.Where, g.Covers, g.Run)
			}
		}
	}
	return 0
}

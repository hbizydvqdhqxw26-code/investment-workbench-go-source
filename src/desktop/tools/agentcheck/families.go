package main

import (
	"fmt"
	"io"
	"strings"
)

// 问题族（config.json families）：同一概念只许一个真源。每条规则 / 侦测器挂在某一族下，
// check 的命中按族分组输出真源与唯一修法：同类问题按同一办法处理。

// baseRuleID 去掉派生后缀（INT1:eino → INT1）。
func baseRuleID(id string) string {
	if i := strings.Index(id, ":"); i > 0 {
		return id[:i]
	}
	return id
}

// allRuleIDs 全部规则 ID：静态规则 + 各族声明的结构侦测器。
func allRuleIDs(cfg *Config) []string {
	ids := staticRuleIDs()
	for _, f := range cfg.Families {
		for _, d := range f.Detect {
			ids = append(ids, d.ID)
		}
	}
	return ids
}

// staticRuleIDs 写在代码里的规则：正则规则 + 非正则规则 + deadcode。
func staticRuleIDs() []string {
	var ids []string
	for _, r := range builtinRules() {
		ids = append(ids, r.ID)
	}
	for _, id := range []string{"DS9", "INT1", "INT2", "DOC1", "TOOL1"} {
		if _, ok := ruleMeta[id]; ok {
			ids = append(ids, id)
		}
	}
	return append(ids, deadRule.ID)
}

func (cfg *Config) family(id string) *Family {
	for i := range cfg.Families {
		if cfg.Families[i].ID == id {
			return &cfg.Families[i]
		}
	}
	return nil
}

// familyOfRule 规则所属的族。
func (cfg *Config) familyOfRule(rule string) string {
	rule = baseRuleID(rule)
	for _, f := range cfg.Families {
		for _, r := range f.Rules {
			if r == rule {
				return f.ID
			}
		}
		for _, d := range f.Detect {
			if d.ID == rule {
				return f.ID
			}
		}
	}
	return ""
}

func (cfg *Config) familyOfFinding(f Finding) string { return cfg.familyOfRule(f.Rule) }

// familyOrder 族在 config.json 里的顺序（输出按它排）；未归族的排最后。
func (cfg *Config) familyOrder(id string) int {
	for i, f := range cfg.Families {
		if f.ID == id {
			return i
		}
	}
	return len(cfg.Families)
}

// familyBaseline 各族在基线里还剩多少（进度按族计量，不按行数）。
func (cfg *Config) familyBaseline(b *Baseline) map[string]int {
	out := map[string]int{}
	for rule, m := range b.Counts {
		fam := cfg.familyOfRule(rule)
		for _, n := range m {
			out[fam] += n
		}
	}
	for rule, keys := range b.Sets {
		out[cfg.familyOfRule(rule)] += len(keys)
	}
	return out
}

// printFamilyHeader 族的抬头：一句话、真源、唯一修法。
func printFamilyHeader(w io.Writer, f *Family, indent string) {
	if f == nil {
		fmt.Fprintf(w, "%s━ 未归族（在 config.json families 里给它找一族）\n", indent)
		return
	}
	fmt.Fprintf(w, "%s━ %s %s：%s\n", indent, f.ID, f.Title, f.Rule)
	if len(f.Owner) > 0 {
		fmt.Fprintf(w, "%s  真源：%s\n", indent, strings.Join(f.Owner, "、"))
	}
	fmt.Fprintf(w, "%s  修法：%s\n", indent, f.Fix)
}

// familyProgress 一行进度：F1·156 …；没有任何侦测器的族写「未侦测」（0 不代表干净）。
func (cfg *Config) familyProgress(b *Baseline) string {
	left := cfg.familyBaseline(b)
	parts := make([]string, 0, len(cfg.Families))
	for _, f := range cfg.Families {
		if len(f.Rules) == 0 && len(f.Detect) == 0 {
			parts = append(parts, f.ID+"·未侦测")
			continue
		}
		parts = append(parts, fmt.Sprintf("%s·%d", f.ID, left[f.ID]))
	}
	if n := left[""]; n > 0 {
		parts = append(parts, fmt.Sprintf("未归族·%d", n))
	}
	return strings.Join(parts, "  ")
}

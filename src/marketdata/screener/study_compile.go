package screener

import (
	"fmt"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"strconv"
	"strings"
)

func studyStockBoard(code string) string {
	normalized, _ := contract.NormalizeCode(code)
	return contract.BoardForCode(normalized)
}

// isIndicatorCatalogField 返回是否为需要经指标序列求值的选股目录字段（观澜原式 + 超级图表扩展指标）。
func isIndicatorCatalogField(field string) bool {
	if _, ok := sourceRequiredBars[field]; ok {
		return true
	}
	return field == "supertrend_dir" || field == "vwap"
}

// CompileIndicatorFieldRule 将超级图表/观澜原式目录字段或 custom.<id>.<out> 规则确定性编译为白名单公式。
// 草案校验、实时选股与历史回放共用同一翻译器；非法阈值或缺失区间上界直接报错，绝不静默丢弃规则。
func CompileIndicatorFieldRule(r ScreenRule) (string, bool, error) {
	field := strings.TrimSpace(r.Field)
	isCustom := strings.HasPrefix(strings.ToLower(field), "custom.")
	if !isCustom && !isIndicatorCatalogField(field) {
		return "", false, nil
	}
	lhs := field
	if field == "supertrend_dir" {
		lhs = "supertrend_dir()"
	}
	if def, ok := FieldByID(field); ok && def.Kind == "bool" {
		op := strings.TrimSpace(r.Op)
		if op != "" && op != "==" && op != "!=" {
			return "", true, fmt.Errorf("布尔指标字段 %q 不支持操作符 %q", field, r.Op)
		}
		want, okb := ruleValBool(r.Value)
		if !okb {
			return "", true, fmt.Errorf("布尔指标字段 %q 缺少有效布尔阈值", field)
		}
		if op == "!=" {
			want = !want
		}
		if want {
			return lhs + " > 0", true, nil
		}
		return lhs + " == 0", true, nil
	}
	v1, ok1 := ruleValFloat(r.Value)
	if !ok1 {
		return "", true, fmt.Errorf("指标字段 %q 缺少有效数值阈值", field)
	}
	fmtF := func(v float64) string { return strconv.FormatFloat(v, 'g', -1, 64) }
	switch strings.TrimSpace(r.Op) {
	case ">=", "<=", ">", "<", "==", "!=":
		return fmt.Sprintf("%s %s %s", lhs, strings.TrimSpace(r.Op), fmtF(v1)), true, nil
	case "between":
		v2, ok2 := ruleValFloat(r.Value2)
		if !ok2 {
			return "", true, fmt.Errorf("指标字段 %q 的区间条件 between 缺少有效上界阈值 value2", field)
		}
		lo, hi := v1, v2
		if lo > hi {
			lo, hi = hi, lo
		}
		return fmt.Sprintf("(%s >= %s and %s <= %s)", lhs, fmtF(lo), lhs, fmtF(hi)), true, nil
	default:
		return "", true, fmt.Errorf("指标字段 %q 不支持操作符 %q", field, r.Op)
	}
}

func isStudySupportedField(field string) bool {
	if isIndicatorCatalogField(field) || strings.HasPrefix(strings.ToLower(strings.TrimSpace(field)), "custom.") {
		return true
	}
	switch field {
	case "expr", "block",
		"price", "change_pct", "amount", "volume", "amplitude",
		"turnover", "float_mv", "total_mv",
		"pct_5d", "pct_10d", "pct_20d", "pct_60d",
		"drawdown_20d", "drawdown_60d", "vol_ratio_5d", "vol_ratio_20d",
		"consec_up", "zt_count_10d", "zt_count_20d", "bias_20", "atr14_pct",
		"in_zt", "in_dt", "is_st", "board":
		return true
	default:
		return false
	}
}

// CompileStudySpec 将完整 ScreenSpec（范围、全局排雷、规则树与附加公式）
// 无损编译为历史回放可执行的 []*Program 与候选股过滤函数（桌面端与 MCP/CLI 唯一真源）。
// 任何本地盘后日线无法还原的快照/分类条件均显式报错，绝不静默丢弃导致回放与实时背离。
func CompileStudySpec(spec ScreenSpec, extraExprs []string) ([]*Program, func(string) bool, error) {
	return compileStudySpec(spec, extraExprs, nil)
}

// CompileStudySpecWithCustom binds the registered indicators used by the rule tree.
func CompileStudySpecWithCustom(spec ScreenSpec, extraExprs []string, customs []CustomIndicatorSpec) ([]*Program, func(string) bool, error) {
	registry, err := compileCustomRegistry(customs)
	if err != nil {
		return nil, nil, err
	}
	return compileStudySpec(spec, extraExprs, registry)
}

func compileStudySpec(spec ScreenSpec, extraExprs []string, registry customRegistry) ([]*Program, func(string) bool, error) {
	spec = NormalizeSpec(spec)
	tree := EffectiveRuleTree(spec)
	if err := validateRuleTree(tree); err != nil {
		return nil, nil, err
	}
	var exprs []string
	var filters []func(string) bool

	switch spec.Scope.Kind {
	case "", "all":
	case "market":
		if wantBoard := strings.TrimSpace(spec.Scope.Value); wantBoard != "" && wantBoard != "全部" {
			filters = append(filters, func(code string) bool {
				return studyStockBoard(code) == wantBoard
			})
		}
	case "codes":
		allow := make(map[string]struct{}, len(spec.Scope.Codes))
		for _, c := range spec.Scope.Codes {
			allow[c] = struct{}{}
		}
		filters = append(filters, func(code string) bool {
			_, ok := allow[strings.ToLower(strings.TrimSpace(code))]
			return ok
		})
	case "board":
		return nil, nil, fmt.Errorf("历史验证需要逐交易日的行业或概念成分，本地尚无这份历史档案")
	case "group":
		return nil, nil, fmt.Errorf("历史验证需要逐交易日的自选分组成员，本地尚无这份历史档案")
	case "pool":
		switch strings.ToLower(strings.TrimSpace(spec.Scope.Value)) {
		case "", "all":
		case "zt":
			exprs = append(exprs, "in_zt == 1")
		case "dt":
			exprs = append(exprs, "in_dt == 1")
		default:
			return nil, nil, fmt.Errorf("历史验证暂不支持范围「pool=%s」：本地盘后日线归档不含炸板/昨涨停盘中池", spec.Scope.Value)
		}
	default:
		return nil, nil, fmt.Errorf("历史验证暂不支持选股范围 %q", spec.Scope.Kind)
	}

	if spec.Exclude.ExcludeSuspended {
		exprs = append(exprs, "volume > 0")
	}
	if spec.Exclude.ExcludeNewDays > 0 {
		return nil, nil, fmt.Errorf("历史验证暂不支持排雷条件「上市不足 %d 天」：本地盘后日线归档未携带全历史上市日期", spec.Exclude.ExcludeNewDays)
	}
	if len(spec.Exclude.ExcludeBoards) > 0 {
		banned := make(map[string]bool, len(spec.Exclude.ExcludeBoards))
		for _, b := range spec.Exclude.ExcludeBoards {
			banned[b] = true
		}
		filters = append(filters, func(code string) bool {
			return !banned[studyStockBoard(code)]
		})
	}

	rules, stockRules, err := compileStudyRuleTree(tree, registry, tree.legacyRoot)
	if err != nil {
		return nil, nil, err
	}
	filters = append(filters, stockRules...)
	var programs []*Program
	for i, sources := range [][]string{exprs, extraExprs} {
		if i == 1 {
			programs = append(programs, rules...)
		}
		for _, raw := range sources {
			if src := strings.TrimSpace(raw); src != "" {
				program, err := compileStudyProgram(src, registry)
				if err != nil {
					return nil, nil, err
				}
				programs = append(programs, program)
			}
		}
	}

	var matchStock func(string) bool
	if len(filters) > 0 {
		matchStock = func(code string) bool {
			for _, fn := range filters {
				if !fn(code) {
					return false
				}
			}
			return true
		}
	}
	return programs, matchStock, nil
}

func compileStudyProgram(source string, registry customRegistry) (*Program, error) {
	program, err := compileExpr(source, registry)
	if err != nil {
		return nil, fmt.Errorf("公式 %q 编译失败：%w", source, err)
	}
	if program.UsesPureSnapshot() {
		return nil, fmt.Errorf("历史验证暂不支持仅当日快照字段（公式：%s）", program.Source)
	}
	return program, nil
}

// Legacy board rules can be pushed to the stock filter. A Where board rule
// may appear inside a time-dependent OR, so it must be a predicate in that program.
type studyStockNode struct{ match func(string) bool }

func (studyStockNode) isNode() {}

func compileStudyRuleTree(node *ScreenRuleNode, registry customRegistry, legacy bool) ([]*Program, []func(string) bool, error) {
	if !node.Enabled {
		return nil, nil, nil
	}
	if node.Kind == RuleNodeLeaf {
		rule := *node.Rule
		if !legacy {
			if def, ok := FieldByID(rule.Field); ok && def.Kind == "number" {
				if err := validateRuleThreshold(rule); err != nil {
					return nil, nil, err
				}
			}
		}
		expr, stockFilter, err := translateStudyRule(rule)
		switch {
		case err != nil:
			return nil, nil, err
		case stockFilter != nil && legacy:
			return nil, []func(string) bool{stockFilter}, nil
		case stockFilter != nil:
			program := &Program{Source: RuleLabel(rule), root: studyStockNode{stockFilter}, minBar: 1}
			return []*Program{program}, nil, nil
		case expr != "":
			program, err := compileStudyProgram(expr, registry)
			if err != nil {
				return nil, nil, err
			}
			return []*Program{program}, nil, nil
		case legacy:
			return nil, nil, nil
		default:
			return nil, nil, fmt.Errorf("条件 %s（%s）缺少有效取值，无法编译历史回放", rule.ID, rule.Field)
		}
	}

	var programs []*Program
	var filters []func(string) bool
	for i := range node.Children {
		childPrograms, childFilters, err := compileStudyRuleTree(&node.Children[i], registry, legacy)
		if err != nil {
			return nil, nil, err
		}
		if node.Kind == RuleNodeAny && len(childPrograms) > 1 {
			childPrograms = []*Program{combineStudyPrograms(childPrograms, tokAnd, " and ")}
		}
		programs = append(programs, childPrograms...)
		filters = append(filters, childFilters...)
	}
	if node.Kind == RuleNodeAny {
		if len(programs) > 0 && len(filters) > 0 {
			return nil, nil, fmt.Errorf("历史验证暂不支持在同一个 OR 规则组（%s）中混用板别过滤与时间序列公式", node.ID)
		}
		if len(programs) > 1 || (legacy && len(programs) == 1) {
			programs = []*Program{combineStudyPrograms(programs, tokOr, " or ")}
		}
		if len(filters) > 1 {
			alternatives := filters
			filters = []func(string) bool{func(code string) bool {
				for _, match := range alternatives {
					if match(code) {
						return true
					}
				}
				return false
			}}
		}
	}
	return programs, filters, nil
}

func combineStudyPrograms(programs []*Program, op tokKind, joiner string) *Program {
	combined := &Program{root: programs[0].root}
	sources := make([]string, 0, len(programs))
	for i, program := range programs {
		if i > 0 {
			combined.root = binaryNode{op: op, left: combined.root, right: program.root}
		}
		combined.minBar = max(combined.minBar, program.minBar)
		combined.usesSnapshot = combined.usesSnapshot || program.usesSnapshot
		combined.customFields = append(combined.customFields, program.customFields...)
		sources = append(sources, "("+program.Source+")")
	}
	combined.Source = "(" + strings.Join(sources, joiner) + ")"
	return combined
}

func translateStudyRule(r ScreenRule) (string, func(string) bool, error) {
	label := r.Field
	if def, ok := FieldByID(r.Field); ok {
		label = def.Label
	}

	switch r.Field {
	case "expr":
		if s, ok := r.Value.(string); ok {
			return strings.TrimSpace(s), nil, nil
		}
		return "", nil, nil

	case "block":
		expr, _, err := CompileBlockRule(r)
		if err != nil {
			return "", nil, err
		}
		return expr, nil, nil

	case "price", "change_pct", "amount", "volume", "amplitude",
		"turnover", "float_mv", "total_mv",
		"pct_5d", "pct_10d", "pct_20d", "pct_60d",
		"drawdown_20d", "drawdown_60d", "vol_ratio_5d", "vol_ratio_20d",
		"consec_up", "zt_count_10d", "zt_count_20d", "bias_20", "atr14_pct":
		ident := r.Field
		switch r.Field {
		case "price":
			ident = "close"
		case "change_pct":
			ident = "pct"
		}
		v1, ok1 := ruleValFloat(r.Value)
		if !ok1 {
			return "", nil, nil
		}
		fmtF := func(v float64) string { return strconv.FormatFloat(v, 'g', -1, 64) }
		switch r.Op {
		case ">=", "<=", ">", "<", "==", "!=":
			return fmt.Sprintf("%s %s %s", ident, r.Op, fmtF(v1)), nil, nil
		case "between":
			v2, ok2 := ruleValFloat(r.Value2)
			if !ok2 {
				return fmt.Sprintf("%s >= %s", ident, fmtF(v1)), nil, nil
			}
			lo, hi := v1, v2
			if lo > hi {
				lo, hi = hi, lo
			}
			return fmt.Sprintf("(%s >= %s and %s <= %s)", ident, fmtF(lo), ident, fmtF(hi)), nil, nil
		default:
			return fmt.Sprintf("%s >= %s", ident, fmtF(v1)), nil, nil
		}

	case "in_zt", "in_dt", "is_st":
		want, okb := ruleValBool(r.Value)
		if !okb {
			want = true
		}
		if r.Op == "!=" {
			want = !want
		}
		if want {
			return r.Field + " == 1", nil, nil
		}
		return r.Field + " == 0", nil, nil

	case "board":
		if r.Op == "in" {
			list := ruleValStrings(r.Value)
			if len(list) == 0 {
				return "", nil, nil
			}
			return "", func(code string) bool {
				b := studyStockBoard(code)
				for _, item := range list {
					if strings.EqualFold(b, item) {
						return true
					}
				}
				return false
			}, nil
		}
		target := strings.TrimSpace(fmt.Sprintf("%v", r.Value))
		if target == "" || target == "<nil>" {
			return "", nil, nil
		}
		op := r.Op
		return "", func(code string) bool {
			b := studyStockBoard(code)
			switch op {
			case "==":
				return strings.EqualFold(b, target)
			case "!=":
				return !strings.EqualFold(b, target)
			case "not_contains":
				return !strings.Contains(strings.ToLower(b), strings.ToLower(target))
			default:
				return strings.Contains(strings.ToLower(b), strings.ToLower(target))
			}
		}, nil

	default:
		if expr, matched, err := CompileIndicatorFieldRule(r); matched {
			if err != nil {
				return "", nil, fmt.Errorf("条件「%s」（%s）无效：%w", label, r.Field, err)
			}
			return expr, nil, nil
		}
		return "", nil, fmt.Errorf("历史验证暂不支持条件「%s」（%s）：本地盘后日线归档不含该实时快照/分类字段，请关闭该条件后再验证", label, r.Field)
	}
}

func ruleValBool(v any) (bool, bool) {
	switch x := v.(type) {
	case bool:
		return x, true
	case string:
		s := strings.ToLower(strings.TrimSpace(x))
		if s == "true" || s == "1" || s == "是" {
			return true, true
		}
		if s == "false" || s == "0" || s == "否" {
			return false, true
		}
		return false, false
	case float64:
		if x == 1 {
			return true, true
		}
		if x == 0 {
			return false, true
		}
		return false, false
	case int:
		if x == 1 {
			return true, true
		}
		if x == 0 {
			return false, true
		}
		return false, false
	default:
		return false, false
	}
}

func ruleValStrings(v any) []string {
	switch x := v.(type) {
	case []string:
		return x
	case []any:
		out := make([]string, 0, len(x))
		for _, it := range x {
			if s := strings.TrimSpace(fmt.Sprintf("%v", it)); s != "" {
				out = append(out, s)
			}
		}
		return out
	case string:
		parts := strings.Split(x, ",")
		out := make([]string, 0, len(parts))
		for _, p := range parts {
			if s := strings.TrimSpace(p); s != "" {
				out = append(out, s)
			}
		}
		return out
	default:
		return nil
	}
}

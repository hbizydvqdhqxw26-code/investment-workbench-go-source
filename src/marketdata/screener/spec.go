package screener

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
)

// ScreenScope 定义筛选母集范围（全部 A 股 / 分市场 / 板块 / 池子 / 自选分组 / 任意代码集串联输入）。
type ScreenScope struct {
	Kind  string   `json:"kind"`            // all | market | board | pool | group | codes
	Value string   `json:"value,omitempty"` // 主板/创业板/科创板/北交所, BKxxxx, zt/zb/yzt/dt, groupId
	Codes []string `json:"codes,omitempty"` // kind=="codes" 时的任意代码集（支持跨组件/前序结果串联）
}

// ScreenExclusions 全局常驻排雷层，独立于业务条件规则并在漏斗中显式归因。
type ScreenExclusions struct {
	ExcludeST        bool     `json:"excludeSt,omitempty"`        // 排除 ST/*ST
	ExcludeSuspended bool     `json:"excludeSuspended,omitempty"` // 排除停牌股
	ExcludeNewDays   int      `json:"excludeNewDays,omitempty"`   // 排除上市不足 N 天的次新股（<=0 不启用）
	ExcludeBoards    []string `json:"excludeBoards,omitempty"`    // 排除指定板块：主板/创业板/科创板/北交所
}

// ScreenRule 单条筛选条件，支持单条勾选启停（enabled）以便盘中反复试验。
type ScreenRule struct {
	ID      string `json:"id"`
	Field   string `json:"field"`
	Op      string `json:"op"`               // >= | <= | > | < | == | != | between | in | contains | not_contains | eval
	Value   any    `json:"value,omitempty"`  // number / string / bool / []string / block object
	Value2  any    `json:"value2,omitempty"` // between 上限或 block params
	Enabled bool   `json:"enabled"`          // false 时临时跳过但不删除
}

// UnmarshalJSON keeps the desktop boolean while defaulting omitted rule switches to on.
func (r *ScreenRule) UnmarshalJSON(raw []byte) error {
	type rule ScreenRule
	decoded := rule{Enabled: true}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return err
	}
	*r = ScreenRule(decoded)
	return nil
}

// ScreenRuleGroup 结构化规则组，支持组内 AND / OR 逻辑，顶层各启用组之间按 AND 合取。
type ScreenRuleGroup struct {
	ID      string       `json:"id"`
	Name    string       `json:"name,omitempty"`
	Logic   string       `json:"logic"`   // and | or（默认 and）
	Enabled bool         `json:"enabled"` // false 时跳过整组
	Rules   []ScreenRule `json:"rules"`
}

const (
	RuleNodeAll  = "all"
	RuleNodeAny  = "any"
	RuleNodeLeaf = "rule"

	maxRuleTreeLevels = 5
	maxRuleTreeNodes  = 50
)

// ScreenRuleNode is a boolean group or a single rule. The node owns enablement.
type ScreenRuleNode struct {
	ID       string           `json:"id"`
	Kind     string           `json:"kind"`
	Name     string           `json:"name,omitempty"`
	Enabled  bool             `json:"enabled"`
	Rule     *ScreenRule      `json:"rule,omitempty"`
	Children []ScreenRuleNode `json:"children,omitempty"`

	legacyRoot bool // projects the existing flat funnel for legacy callers
}

// ScreenSpec 统一选股筛选器、动态板块与 AI/MCP 共用的唯一筛选规范。
type ScreenSpec struct {
	ID            string            `json:"id"`
	Name          string            `json:"name"`
	Description   string            `json:"description,omitempty"`
	Scope         ScreenScope       `json:"scope"`
	Mode          string            `json:"mode,omitempty"` // live | close
	ExcludeST     bool              `json:"excludeSt"`
	Exclude       ScreenExclusions  `json:"exclude,omitempty"`
	Rules         []ScreenRule      `json:"rules"`
	RuleGroups    []ScreenRuleGroup `json:"ruleGroups,omitempty"`
	Where         *ScreenRuleNode   `json:"where,omitempty"`
	SortBy        string            `json:"sortBy,omitempty"`
	SortExpr      string            `json:"sortExpr,omitempty"` // 可选：任意白名单数值公式排序，优先于 SortBy
	SortDir       string            `json:"sortDir,omitempty"`  // desc | asc
	GroupBy       string            `json:"groupBy,omitempty"`  // "" | industry | board | board_count | board_type | reason
	Limit         int               `json:"limit,omitempty"`
	PinnedGroupID int               `json:"pinnedGroupId,omitempty"`
	BuiltIn       bool              `json:"builtIn,omitempty"`
	UpdatedAt     string            `json:"updatedAt,omitempty"`
	ForceRefresh  bool              `json:"forceRefresh,omitempty"`
}

// ScreenerUnknownItem identifies the missing input behind an unknown outcome.
type ScreenerUnknownItem struct {
	Code       string `json:"code"`
	Name       string `json:"name"`
	Stage      string `json:"stage"` // prefilter | rule
	Field      string `json:"field,omitempty"`
	FieldLabel string `json:"fieldLabel,omitempty"`
	Reason     string `json:"reason"`
}

// RuleFunnelStat 单步/单条条件的漏斗统计与未知归因，定位“0 命中”或“条件过严/缺数”根因。
type RuleFunnelStat struct {
	ID             string                `json:"id"`
	GroupID        string                `json:"groupId,omitempty"`
	GroupLogic     string                `json:"groupLogic,omitempty"` // scope | exclude | and | or
	ParentID       string                `json:"parentId,omitempty"`
	Depth          int                   `json:"depth"`              // root = 0
	NodeKind       string                `json:"nodeKind,omitempty"` // all | any | rule
	Kind           string                `json:"kind"`               // scope | exclude | rule | group
	Field          string                `json:"field,omitempty"`
	Label          string                `json:"label"`
	BeforeCount    int                   `json:"beforeCount"`
	PassCount      int                   `json:"passCount"`
	MissCount      int                   `json:"missCount"`
	UnknownCount   int                   `json:"unknownCount,omitempty"`
	UnknownSamples []ScreenerUnknownItem `json:"unknownSamples,omitempty"`
	AfterCount     int                   `json:"afterCount"`
	StandaloneHit  int                   `json:"standaloneHit"`
}

// ScreenerGroupAggregate 命中结果的分组聚合统计（按行业/板块/连板梯队/板型/涨停原因）。
type ScreenerGroupAggregate struct {
	Key             string   `json:"key"`
	Label           string   `json:"label"`
	Count           int      `json:"count"`
	SharePct        float64  `json:"sharePct"`
	AvgChangePct    *float64 `json:"avgChangePct,omitempty"`
	MedianChangePct *float64 `json:"medianChangePct,omitempty"`
	UpCount         int      `json:"upCount"`
	DownCount       int      `json:"downCount"`
	FlatCount       int      `json:"flatCount"`
	LimitUpCount    int      `json:"limitUpCount"`
	TotalAmount     float64  `json:"totalAmount"`
	LeaderCode      string   `json:"leaderCode,omitempty"`
	LeaderName      string   `json:"leaderName,omitempty"`
	LeaderChangePct *float64 `json:"leaderChangePct,omitempty"`
	SampleCodes     []string `json:"sampleCodes,omitempty"`
}

// CompiledBlockPreview 草案校验时返回的参数化形态积木编译预览。
type CompiledBlockPreview struct {
	RuleID  string `json:"ruleId"`
	BlockID string `json:"blockId"`
	Summary string `json:"summary"`
	Expr    string `json:"expr"`
}

// ScreenSpecDraftValidation 结构化选股草案静态校验回执（纯只读，不落盘，供桌面 AI 回填与 MCP 共用）。
type ScreenSpecDraftValidation struct {
	Valid             bool                   `json:"valid"`
	Errors            []string               `json:"errors,omitempty"`
	Warnings          []string               `json:"warnings,omitempty"`
	Normalized        ScreenSpec             `json:"normalized"`
	Summary           string                 `json:"summary"`
	CompiledBlocks    []CompiledBlockPreview `json:"compiledBlocks,omitempty"`
	CompiledExprs     []string               `json:"compiledExprs,omitempty"`
	RequiredBars      int                    `json:"requiredBars"`
	RequiredDatasets  []string               `json:"requiredDatasets,omitempty"`
	HistoryCompatible bool                   `json:"historyCompatible"`
	HistoryBlockers   []string               `json:"historyBlockers,omitempty"`
}

var validBoards = map[string]bool{
	"主板":  true,
	"创业板": true,
	"科创板": true,
	"北交所": true,
}

var validGroupBys = map[string]bool{
	"":            true,
	"industry":    true,
	"board":       true,
	"board_count": true,
	"board_type":  true,
	"reason":      true,
}

// ValidGroupBy 判断分组聚合维度是否受支持。
func ValidGroupBy(groupBy string) bool {
	return validGroupBys[strings.TrimSpace(strings.ToLower(groupBy))]
}

// CanonicalCodeList 将任意代码列表规范化为小写带交易所前缀、去重升序的标准列表。
func CanonicalCodeList(raw []string) []string {
	if len(raw) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		norm, ok := contract.NormalizeCode(item)
		if !ok || norm == "" {
			continue
		}
		if _, dup := seen[norm]; dup {
			continue
		}
		seen[norm] = struct{}{}
		out = append(out, norm)
	}
	sort.Strings(out)
	return out
}

// NormalizeSpec 规范化选股规范：同步 ExcludeST、标准化代码集与板块排雷列表、补全默认 ID/逻辑/排序。
func NormalizeSpec(spec ScreenSpec) ScreenSpec {
	spec.ID = strings.TrimSpace(spec.ID)
	spec.Name = strings.TrimSpace(spec.Name)
	spec.Description = strings.TrimSpace(spec.Description)
	spec.ForceRefresh = false

	spec.Scope.Kind = strings.TrimSpace(strings.ToLower(spec.Scope.Kind))
	spec.Scope.Value = strings.TrimSpace(spec.Scope.Value)
	if spec.Scope.Kind == "" {
		if len(spec.Scope.Codes) > 0 {
			spec.Scope.Kind = "codes"
		} else {
			spec.Scope.Kind = "all"
		}
	}
	if len(spec.Scope.Codes) > 0 {
		spec.Scope.Codes = CanonicalCodeList(spec.Scope.Codes)
	}

	if spec.Mode == "" {
		spec.Mode = "live"
	}

	// 双向兼容旧顶层 ExcludeST 与新 Exclude.ExcludeST
	if spec.ExcludeST || spec.Exclude.ExcludeST {
		spec.ExcludeST = true
		spec.Exclude.ExcludeST = true
	}
	if spec.Exclude.ExcludeNewDays < 0 {
		spec.Exclude.ExcludeNewDays = 0
	}
	if len(spec.Exclude.ExcludeBoards) > 0 {
		seen := make(map[string]struct{}, len(spec.Exclude.ExcludeBoards))
		cleaned := make([]string, 0, len(spec.Exclude.ExcludeBoards))
		for _, b := range spec.Exclude.ExcludeBoards {
			tb := strings.TrimSpace(b)
			if tb == "" {
				continue
			}
			if _, ok := seen[tb]; ok {
				continue
			}
			seen[tb] = struct{}{}
			cleaned = append(cleaned, tb)
		}
		sort.Strings(cleaned)
		spec.Exclude.ExcludeBoards = cleaned
	}

	spec.SortBy = strings.TrimSpace(spec.SortBy)
	spec.SortExpr = strings.TrimSpace(spec.SortExpr)
	if _, _, ok := splitCustomReference(strings.ToLower(spec.SortBy)); ok && spec.SortExpr == "" {
		spec.SortExpr = spec.SortBy
		spec.SortBy = ""
	}
	if spec.SortBy == "" {
		spec.SortBy = "change_pct"
	}
	if spec.SortDir != "asc" {
		spec.SortDir = "desc"
	}
	spec.GroupBy = strings.TrimSpace(strings.ToLower(spec.GroupBy))

	if spec.Rules == nil {
		spec.Rules = []ScreenRule{}
	} else {
		cp := make([]ScreenRule, len(spec.Rules))
		copy(cp, spec.Rules)
		spec.Rules = cp
	}
	for i := range spec.Rules {
		spec.Rules[i] = normalizeScreenRule(spec.Rules[i], fmt.Sprintf("r_%d", i+1))
	}

	if len(spec.RuleGroups) > 0 {
		groups := make([]ScreenRuleGroup, len(spec.RuleGroups))
		for i, g := range spec.RuleGroups {
			g.ID = strings.TrimSpace(g.ID)
			if g.ID == "" {
				g.ID = fmt.Sprintf("g_%d", i+1)
			}
			g.Name = strings.TrimSpace(g.Name)
			g.Logic = strings.TrimSpace(strings.ToLower(g.Logic))
			if g.Logic != "or" {
				g.Logic = "and"
			}
			rules := make([]ScreenRule, len(g.Rules))
			copy(rules, g.Rules)
			for j := range rules {
				rules[j] = normalizeScreenRule(rules[j], fmt.Sprintf("%s_r_%d", g.ID, j+1))
			}
			g.Rules = rules
			groups[i] = g
		}
		spec.RuleGroups = groups
	}
	if spec.Where != nil && checkRuleTreeSize(spec.Where) == nil {
		spec.Where = normalizeRuleTree(spec.Where)
	}
	return spec
}

func normalizeScreenRule(rule ScreenRule, fallbackID string) ScreenRule {
	rule.Field = strings.TrimSpace(rule.Field)
	rule.Op = strings.TrimSpace(rule.Op)
	if strings.TrimSpace(rule.ID) == "" {
		rule.ID = fallbackID
	}
	return normalizeCustomRule(rule)
}

func normalizeCustomRule(rule ScreenRule) ScreenRule {
	if _, _, ok := splitCustomReference(strings.ToLower(rule.Field)); !ok {
		return rule
	}
	expr := rule.Field
	if rule.Op != "eval" {
		first, ok := ruleValFloat(rule.Value)
		if !ok || !finite(first) {
			return rule
		}
		switch rule.Op {
		case "between":
			second, ok := ruleValFloat(rule.Value2)
			if !ok || !finite(second) {
				return rule
			}
			expr = fmt.Sprintf("%s >= %g and %s <= %g", expr, first, expr, second)
		case "", "=", "==", "!=", "<", "<=", ">", ">=":
			op := rule.Op
			if op == "" {
				op = "=="
			}
			expr = fmt.Sprintf("%s %s %g", expr, op, first)
		default:
			return rule
		}
	}
	rule.Field, rule.Op, rule.Value, rule.Value2 = "expr", "eval", expr, nil
	return rule
}

// EffectiveRuleTree uses Where when present. Legacy flat rules are an implicit
// AND group and the explicit groups are combined with it using AND.
func EffectiveRuleTree(spec ScreenSpec) *ScreenRuleNode {
	if spec.Where != nil {
		return spec.Where
	}
	spec = NormalizeSpec(spec)
	groups := spec.RuleGroups
	if len(spec.Rules) != 0 {
		groups = append([]ScreenRuleGroup{{
			ID: "default", Name: "默认条件", Logic: "and", Enabled: true, Rules: spec.Rules,
		}}, groups...)
	}
	return liftRuleGroups(groups)
}

func liftRuleGroups(groups []ScreenRuleGroup) *ScreenRuleNode {
	root := &ScreenRuleNode{ID: "where", Kind: RuleNodeAll, Enabled: true, legacyRoot: true}
	for _, group := range groups {
		kind := RuleNodeAll
		if group.Logic == "or" {
			kind = RuleNodeAny
		}
		node := ScreenRuleNode{ID: group.ID, Kind: kind, Name: group.Name, Enabled: group.Enabled}
		for _, rule := range group.Rules {
			node.Children = append(node.Children, ScreenRuleNode{
				ID: rule.ID, Kind: RuleNodeLeaf, Enabled: rule.Enabled && rule.Field != "", Rule: &rule,
			})
		}
		root.Children = append(root.Children, node)
	}
	return root
}

func checkRuleTreeSize(root *ScreenRuleNode) error {
	count := 0
	var visit func(*ScreenRuleNode, int) error
	visit = func(node *ScreenRuleNode, level int) error {
		count++
		if level > maxRuleTreeLevels {
			return fmt.Errorf("规则树深度不能超过 %d 层", maxRuleTreeLevels)
		}
		if count > maxRuleTreeNodes {
			return fmt.Errorf("规则树节点总数不能超过 %d", maxRuleTreeNodes)
		}
		for i := range node.Children {
			if err := visit(&node.Children[i], level+1); err != nil {
				return err
			}
		}
		return nil
	}
	return visit(root, 1)
}

func normalizeRuleTree(root *ScreenRuleNode) *ScreenRuleNode {
	used := map[string]bool{}
	var reserveIDs func(ScreenRuleNode)
	reserveIDs = func(node ScreenRuleNode) {
		if id := strings.TrimSpace(node.ID); id != "" {
			used[id] = true
		}
		for _, child := range node.Children {
			reserveIDs(child)
		}
	}
	reserveIDs(*root)
	var normalize func(ScreenRuleNode, string) ScreenRuleNode
	normalize = func(node ScreenRuleNode, path string) ScreenRuleNode {
		node.legacyRoot = false
		node.ID = strings.TrimSpace(node.ID)
		if node.ID == "" {
			node.ID = path
			for i := 2; used[node.ID]; i++ {
				node.ID = fmt.Sprintf("%s_%d", path, i)
			}
			used[node.ID] = true
		}
		node.Kind = strings.ToLower(strings.TrimSpace(node.Kind))
		node.Name = strings.TrimSpace(node.Name)
		if node.Rule != nil {
			rule := *node.Rule
			rule.ID = strings.TrimSpace(rule.ID)
			rule.Enabled = node.Enabled
			rule = normalizeScreenRule(rule, node.ID)
			node.Rule = &rule
		}
		if len(node.Children) > 0 {
			children := make([]ScreenRuleNode, len(node.Children))
			for i, child := range node.Children {
				children[i] = normalize(child, fmt.Sprintf("%s_%d", path, i+1))
			}
			node.Children = children
		}
		return node
	}
	normalized := normalize(*root, "where")
	return &normalized
}

func validateRuleTree(root *ScreenRuleNode) error {
	// The limits govern the recursive wire format. Previously saved legacy
	// lists can still run even if their lifted tree would exceed that cap.
	if root.legacyRoot {
		return nil
	}
	if err := checkRuleTreeSize(root); err != nil {
		return err
	}
	seen := map[string]bool{}
	var visit func(*ScreenRuleNode) error
	visit = func(node *ScreenRuleNode) error {
		if seen[node.ID] {
			return fmt.Errorf("规则树节点 ID %q 重复", node.ID)
		}
		seen[node.ID] = true
		switch node.Kind {
		case RuleNodeLeaf:
			if node.Rule == nil || len(node.Children) != 0 {
				return fmt.Errorf("规则树节点 %q 必须有一条规则且不能有子节点", node.ID)
			}
		case RuleNodeAll, RuleNodeAny:
			if node.Rule != nil {
				return fmt.Errorf("规则树分组 %q 不能带有叶子规则", node.ID)
			}
		default:
			return fmt.Errorf("规则树节点 %q 的 kind=%q 无效（可选：all/any/rule）", node.ID, node.Kind)
		}
		for i := range node.Children {
			if err := visit(&node.Children[i]); err != nil {
				return err
			}
		}
		return nil
	}
	return visit(root)
}

// ActiveRules returns enabled leaf occurrences in traversal order.
func (node *ScreenRuleNode) ActiveRules() []*ScreenRule {
	var rules []*ScreenRule
	var visit func(*ScreenRuleNode)
	visit = func(node *ScreenRuleNode) {
		if !node.Enabled {
			return
		}
		if node.Kind == RuleNodeLeaf {
			if node.Rule != nil {
				rules = append(rules, node.Rule)
			}
			return
		}
		for i := range node.Children {
			visit(&node.Children[i])
		}
	}
	if node != nil {
		visit(node)
	}
	return rules
}

func (node *ScreenRuleNode) summarize(leaf func(ScreenRule) string, wrapAll bool) string {
	if !node.Enabled {
		return ""
	}
	if node.Kind == RuleNodeLeaf {
		return leaf(*node.Rule)
	}
	var parts []string
	for i := range node.Children {
		if part := node.Children[i].summarize(leaf, wrapAll); part != "" {
			parts = append(parts, part)
		}
	}
	joiner := " 且 "
	if node.Kind == RuleNodeAny {
		joiner = " 或 "
	}
	summary := strings.Join(parts, joiner)
	if len(parts) > 1 && (wrapAll || node.Kind == RuleNodeAny) {
		return "(" + summary + ")"
	}
	return summary
}

// DerivedFieldMinBars 返回多周期日线派生字段所需的最小历史交易日根数（单一真源）。
func DerivedFieldMinBars(field string) int {
	trimmed := strings.TrimSpace(field)
	if bars, ok := sourceRequiredBars[trimmed]; ok {
		return bars
	}
	switch trimmed {
	case "supertrend_dir":
		return 15
	case "pct_250d":
		return 251
	case "pct_120d", "chip_profit_ratio":
		return 121
	case "pct_60d", "drawdown_60d", "pos_60d":
		return 61
	case "pct_20d":
		return 21
	case "drawdown_20d", "vol_ratio_20d", "zt_count_20d", "bias_20":
		return 20
	case "atr14_pct":
		return 15
	case "pct_10d":
		return 11
	case "zt_count_10d":
		return 10
	case "consec_up":
		return 30
	case "pct_5d":
		return 6
	case "vol_ratio_5d":
		return 5
	case "amplitude":
		return 1
	default:
		return 0
	}
}

// CompileBlockRule 将 field=="block" 的参数化中文形态积木确定性编译为白名单公式（唯一真源）。
func CompileBlockRule(r ScreenRule) (expr string, summary string, err error) {
	var blockID string
	var params map[string]float64

	parseParams := func(raw any) map[string]float64 {
		switch m := raw.(type) {
		case map[string]float64:
			return m
		case map[string]any:
			out := make(map[string]float64, len(m))
			for k, v := range m {
				if f, ok := ruleValFloat(v); ok {
					out[k] = f
				}
			}
			return out
		default:
			return nil
		}
	}

	switch v := r.Value.(type) {
	case string:
		blockID = strings.TrimSpace(v)
		params = parseParams(r.Value2)
	case map[string]any:
		if id, ok := v["id"].(string); ok {
			blockID = strings.TrimSpace(id)
		}
		params = parseParams(v["params"])
	}
	if blockID == "" {
		return "", "", fmt.Errorf("形态积木缺少 id")
	}
	blk, ok := BlockByID(blockID)
	if !ok {
		return "", "", fmt.Errorf("未知形态积木 %q", blockID)
	}
	return blk.Compile(params)
}

func ruleValFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, !math.IsNaN(x) && !math.IsInf(x, 0)
	case float32:
		return float64(x), true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case string:
		s := strings.TrimSpace(x)
		if s == "" {
			return 0, false
		}
		f, err := strconv.ParseFloat(s, 64)
		return f, err == nil && !math.IsNaN(f) && !math.IsInf(f, 0)
	default:
		return 0, false
	}
}

// ValidateDraft 对结构化选股草案执行纯静态校验、编译预览、数据集依赖推导与历史回放兼容性分析。
// 本函数零网络、零落盘，绝不修改任何用户已保存的动态板块配置。
func ValidateDraft(spec ScreenSpec) ScreenSpecDraftValidation {
	return validateDraft(spec, nil)
}

// ValidateSpec 对规则、公式和排序执行与草案相同的静态校验。
func ValidateSpec(spec ScreenSpec) ScreenSpecDraftValidation {
	return ValidateDraft(spec)
}

// ValidateSpecWithCustom 检查已登记输出，并推导加载窗口与数据依赖。
func ValidateSpecWithCustom(spec ScreenSpec, customs []CustomIndicatorSpec) ScreenSpecDraftValidation {
	return ValidateDraftWithCustom(spec, customs)
}

// ValidateDraftWithCustom 执行带自定义指标上下文的草案校验。
func ValidateDraftWithCustom(spec ScreenSpec, customs []CustomIndicatorSpec) ScreenSpecDraftValidation {
	registry, err := compileCustomRegistry(customs)
	if err != nil {
		res := validateDraft(spec, make(customRegistry))
		res.Valid = false
		res.Errors = append([]string{err.Error()}, res.Errors...)
		return res
	}
	return validateDraft(spec, registry)
}

func validateDraft(spec ScreenSpec, registry customRegistry) ScreenSpecDraftValidation {
	rawCodesCount := len(spec.Scope.Codes)
	norm := NormalizeSpec(spec)
	res := ScreenSpecDraftValidation{
		Valid:             true,
		Normalized:        norm,
		RequiredBars:      0,
		HistoryCompatible: true,
	}

	dsSet := map[string]struct{}{}
	addDataset := func(ds string) {
		if ds != "" {
			dsSet[ds] = struct{}{}
		}
	}
	addError := func(msg string) {
		res.Valid = false
		res.Errors = append(res.Errors, msg)
	}
	addWarning := func(msg string) {
		res.Warnings = append(res.Warnings, msg)
	}
	addHistoryBlocker := func(msg string) {
		res.HistoryCompatible = false
		res.HistoryBlockers = append(res.HistoryBlockers, msg)
	}
	addProgram := func(program *Program) {
		res.RequiredBars = max(res.RequiredBars, program.RequiredBars())
		addDataset(DatasetTDXDaily)
		for _, ident := range program.UsedIdents() {
			addDataset(datasetForExprIdent(ident))
		}
		for _, ident := range program.customFields {
			addDataset(datasetForExprIdent(ident))
		}
	}

	// 1. 校验 Scope
	switch norm.Scope.Kind {
	case "all":
	case "market":
		if norm.Scope.Value != "" && norm.Scope.Value != "全部" && !validBoards[norm.Scope.Value] {
			addError(fmt.Sprintf("不支持的板块范围 %q（可选：主板/创业板/科创板/北交所）", norm.Scope.Value))
		}
	case "pool":
		switch strings.ToLower(norm.Scope.Value) {
		case "", "all":
		case "zt", "dt":
			addDataset(DatasetPools)
		case "zb", "yzt":
			addDataset(DatasetPools)
			addHistoryBlocker(fmt.Sprintf("范围 pool=%s 依赖盘中炸板/昨涨停池，暂不支持历史回放", norm.Scope.Value))
		default:
			addError(fmt.Sprintf("不支持的短线池范围 %q（可选：zt/zb/yzt/dt）", norm.Scope.Value))
		}
	case "board":
		if norm.Scope.Value == "" {
			addError("scope.kind=board 时须指定板块代码 scope.value")
		}
		addHistoryBlocker("范围 kind=board 缺少历史逐日行业/概念成分归档，暂不支持历史回放")
	case "group":
		addHistoryBlocker("范围 kind=group 缺少历史逐日自选分组成员归档，暂不支持历史回放")
	case "codes":
		if rawCodesCount > 0 && len(norm.Scope.Codes) == 0 {
			addError("scope.codes 中无有效 A 股证券代码")
		} else if len(norm.Scope.Codes) == 0 {
			addWarning("scope.kind=codes 但代码列表为空，求值将命中 0 只标的")
		}
	default:
		addError(fmt.Sprintf("不支持的选股范围 kind=%q（可选：all/market/board/pool/group/codes）", norm.Scope.Kind))
	}

	// 2. 校验全局排雷层
	for _, b := range norm.Exclude.ExcludeBoards {
		if !validBoards[b] {
			addError(fmt.Sprintf("全局排雷包含不支持的板块 %q（可选：主板/创业板/科创板/北交所）", b))
		}
	}
	if norm.Exclude.ExcludeNewDays > 0 {
		addDataset(DatasetQuotes)
		addHistoryBlocker("全局排雷 excludeNewDays 需逐日上市天数，历史验证暂不支持")
	}
	if norm.Exclude.ExcludeSuspended {
		addDataset(DatasetQuotes)
	}

	// 3. 校验 GroupBy
	if !ValidGroupBy(norm.GroupBy) {
		addError(fmt.Sprintf("不支持的分组聚合维度 groupBy=%q（可选：industry/board/board_count/board_type/reason）", norm.GroupBy))
	}

	// 4. 校验 SortBy 与 SortExpr
	if norm.SortExpr != "" {
		prog, err := compileExpr(norm.SortExpr, registry)
		if err != nil {
			addError(fmt.Sprintf("排序公式 sortExpr 语法错误：%v", err))
		} else {
			addProgram(prog)
		}
	} else if norm.SortBy != "" && norm.SortBy != "code" && norm.SortBy != "name" {
		if def, ok := FieldByID(norm.SortBy); !ok {
			addError(fmt.Sprintf("未知排序字段 sortBy=%q", norm.SortBy))
		} else {
			addDataset(def.Dataset)
			if def.Status == FieldStatusPlanned {
				addWarning(fmt.Sprintf("排序字段 %s（%s）尚处于 Batch 2 预留状态", def.Label, def.ID))
			}
			if bars := DerivedFieldMinBars(def.ID); bars > res.RequiredBars {
				res.RequiredBars = bars
			}
		}
	}

	// 5. 校验所有启用的规则与规则组
	tree := EffectiveRuleTree(norm)
	summaryParts := make([]string, 0, 6)
	if norm.Scope.Kind == "codes" {
		summaryParts = append(summaryParts, fmt.Sprintf("代码集(%d只)", len(norm.Scope.Codes)))
	} else if norm.Scope.Kind != "all" {
		summaryParts = append(summaryParts, fmt.Sprintf("范围:%s=%s", norm.Scope.Kind, norm.Scope.Value))
	}
	if norm.Exclude.ExcludeST {
		summaryParts = append(summaryParts, "排除ST")
	}
	if norm.Exclude.ExcludeSuspended {
		summaryParts = append(summaryParts, "排除停牌")
	}
	if norm.Exclude.ExcludeNewDays > 0 {
		summaryParts = append(summaryParts, fmt.Sprintf("上市≥%d天", norm.Exclude.ExcludeNewDays))
	}
	if len(norm.Exclude.ExcludeBoards) > 0 {
		summaryParts = append(summaryParts, "排除"+strings.Join(norm.Exclude.ExcludeBoards, "/"))
	}

	validateRule := func(r ScreenRule) string {
		switch r.Field {
		case "expr":
			src, _ := r.Value.(string)
			src = strings.TrimSpace(src)
			if src == "" {
				addError(fmt.Sprintf("条件 %s（expr）公式为空", r.ID))
				return ""
			}
			prog, err := compileExpr(src, registry)
			if err != nil {
				addError(fmt.Sprintf("条件 %s 公式语法错误：%v", r.ID, err))
				return ""
			}
			res.CompiledExprs = append(res.CompiledExprs, prog.Source)
			addProgram(prog)
			if prog.UsesPureSnapshot() {
				addHistoryBlocker(fmt.Sprintf("条件 %s 公式 %q 引用仅当日快照字段，暂不支持历史回放", r.ID, prog.Source))
			}
			return prog.Source

		case "block":
			expr, sum, err := CompileBlockRule(r)
			if err != nil {
				addError(fmt.Sprintf("条件 %s 形态积木无效：%v", r.ID, err))
				return ""
			}
			prog, err := compileExpr(expr, registry)
			if err != nil {
				addError(fmt.Sprintf("条件 %s 积木编译结果非法：%v", r.ID, err))
				return ""
			}
			blkID := ""
			if s, ok := r.Value.(string); ok {
				blkID = strings.TrimSpace(s)
			} else if m, ok := r.Value.(map[string]any); ok {
				blkID, _ = m["id"].(string)
			}
			res.CompiledBlocks = append(res.CompiledBlocks, CompiledBlockPreview{
				RuleID:  r.ID,
				BlockID: blkID,
				Summary: sum,
				Expr:    prog.Source,
			})
			res.CompiledExprs = append(res.CompiledExprs, prog.Source)
			addProgram(prog)
			if prog.UsesPureSnapshot() {
				addHistoryBlocker(fmt.Sprintf("积木 %s 引用仅当日快照字段，暂不支持历史回放", sum))
			}
			return sum

		default:
			if strings.HasPrefix(strings.ToLower(strings.TrimSpace(r.Field)), "custom.") {
				expr, _, err := CompileIndicatorFieldRule(r)
				if err != nil {
					addError(fmt.Sprintf("条件 %s：%v", r.ID, err))
					return ""
				}
				prog, err := compileExpr(expr, registry)
				if err != nil {
					addError(fmt.Sprintf("条件 %s 自定义指标引用无效：%v", r.ID, err))
					return ""
				}
				res.CompiledExprs = append(res.CompiledExprs, prog.Source)
				addProgram(prog)
				return formatRulePreview(r.Field, r)
			}
			def, ok := FieldByID(r.Field)
			if !ok {
				addError(fmt.Sprintf("条件 %s 使用未知字段 %q（请先查 screener_catalog）", r.ID, r.Field))
				return ""
			}
			if def.Status == FieldStatusPlanned {
				addWarning(fmt.Sprintf("字段「%s」（%s）为 Batch 2 预留槽位，当前求值将归为未知", def.Label, def.ID))
			}
			if r.Op != "" && !opAllowedForField(def, r.Op) {
				addError(fmt.Sprintf("条件 %s 字段「%s」不支持操作符 %q（允许：%s）", r.ID, def.Label, r.Op, strings.Join(def.Ops, "/")))
			}
			if !tree.legacyRoot && def.Kind == "number" {
				if err := validateRuleThreshold(r); err != nil {
					addError(err.Error())
					return ""
				}
			}
			if expr, matched, err := CompileIndicatorFieldRule(r); matched {
				if err != nil {
					addError(fmt.Sprintf("条件 %s（%s）：%v", r.ID, def.Label, err))
					return ""
				}
				prog, err := compileExpr(expr, registry)
				if err != nil {
					addError(fmt.Sprintf("条件 %s（%s）公式无效：%v", r.ID, def.Label, err))
					return ""
				}
				addProgram(prog)
			}
			addDataset(def.Dataset)
			if bars := DerivedFieldMinBars(def.ID); bars > res.RequiredBars {
				res.RequiredBars = bars
			}
			if def.HistoryMode != HistoryPointInTime {
				addHistoryBlocker(fmt.Sprintf("字段「%s」（%s）为 snapshot_only，暂不支持历史回放", def.Label, def.ID))
			} else if !isStudySupportedField(def.ID) {
				addHistoryBlocker(fmt.Sprintf("字段「%s」（%s）暂未接入历史回放编译器", def.Label, def.ID))
			}
			return formatRulePreview(def.Label, r)
		}
	}
	hasRules := false
	if err := validateRuleTree(tree); err != nil {
		addError(err.Error())
	} else {
		hasRules = len(tree.ActiveRules()) > 0
		if tree.legacyRoot {
			for i := range tree.Children {
				child := &tree.Children[i]
				if part := child.summarize(validateRule, false); part != "" {
					summaryParts = append(summaryParts, part)
				}
			}
		} else if part := tree.summarize(validateRule, true); part != "" {
			summaryParts = append(summaryParts, part)
		}
	}

	if res.Valid && !hasRules && norm.Scope.Kind == "all" && !norm.Exclude.ExcludeST && !norm.Exclude.ExcludeSuspended && norm.Exclude.ExcludeNewDays == 0 && len(norm.Exclude.ExcludeBoards) == 0 {
		addWarning("当前未设置任何筛选条件或范围过滤，将返回全市场样本")
	}

	// 用完整历史编译器复核规则树与回放兼容性。
	if res.Valid && res.HistoryCompatible && (hasRules || norm.Scope.Kind != "all" || len(norm.Exclude.ExcludeBoards) > 0) {
		_, _, studyErr := compileStudySpec(norm, nil, registry)
		if studyErr != nil {
			addHistoryBlocker(studyErr.Error())
		}
	}

	if len(dsSet) > 0 {
		dsList := make([]string, 0, len(dsSet))
		for k := range dsSet {
			dsList = append(dsList, k)
		}
		sort.Strings(dsList)
		res.RequiredDatasets = dsList
	}
	res.Summary = strings.Join(summaryParts, "；")
	return res
}

func validateRuleThreshold(rule ScreenRule) error {
	if value, ok := ruleValFloat(rule.Value); !ok || !finite(value) {
		return fmt.Errorf("条件 %s（%s）缺少有效数值阈值", rule.ID, rule.Field)
	}
	if rule.Op == "between" {
		if value, ok := ruleValFloat(rule.Value2); !ok || !finite(value) {
			return fmt.Errorf("条件 %s（%s）的 between 缺少有效上界 value2", rule.ID, rule.Field)
		}
	}
	return nil
}

func opAllowedForField(def FieldDef, op string) bool {
	for _, allowed := range def.Ops {
		if allowed == op {
			return true
		}
	}
	// 布尔与数值字段兼容 != / ==
	if def.Kind == "bool" && op == "!=" {
		return true
	}
	if def.Kind == "number" && (op == "==" || op == "!=") {
		return true
	}
	return false
}

func datasetForExprIdent(ident string) string {
	switch ident {
	case "roe", "revenue_yoy", "profit_yoy", "gross_margin":
		return DatasetFinancials
	case "in_lhb", "lhb_net_buy":
		return DatasetLHB
	case "sina_net_amount", "sina_net_pct":
		return DatasetMoneyFlowSina
	case "board_count", "prev_board", "seal_breaks", "seal_fund", "seal_amount_ratio", "seal_mv_ratio", "in_zb", "in_yzt":
		return DatasetPools
	case "turnover", "volume_ratio", "speed", "float_mv", "total_mv", "main_net", "main_net_pct", "pe_ttm", "pe_static", "pb", "dividend_yield":
		return DatasetQuotes
	case "margin_balance", "margin_net_buy":
		return DatasetMargin
	case "northbound_ratio":
		return DatasetNorthbound
	case "forecast_profit_yoy":
		return DatasetEventsForecast
	case "unlock_days":
		return DatasetEventsUnlock
	case "reduce_plan":
		return DatasetEventsReduce
	case "buyback_active":
		return DatasetEventsBuyback
	case "pledge_ratio":
		return DatasetEventsPledge
	case "inst_survey_30d":
		return DatasetEventsSurvey
	case "hot_rank":
		return DatasetHotRank
	case "pe_percentile_3y", "pb_percentile_3y":
		return DatasetValuation
	default:
		return DatasetTDXDaily
	}
}

func formatRulePreview(label string, r ScreenRule) string {
	switch r.Op {
	case "between":
		return fmt.Sprintf("%s ∈ [%v, %v]", label, r.Value, r.Value2)
	case "":
		return fmt.Sprintf("%s=%v", label, r.Value)
	default:
		return fmt.Sprintf("%s %s %v", label, r.Op, r.Value)
	}
}

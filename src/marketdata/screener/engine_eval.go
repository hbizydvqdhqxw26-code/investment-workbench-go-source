package screener

import (
	"fmt"
	"math"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
)

// CandidateRuleEvalResult 单只标的经所有规则组求值后的最终汇总结果。
type CandidateRuleEvalResult struct {
	Outcome      EvalOutcome
	Reasons      []string
	Evidences    []HitEvidence
	SnapUnknown  bool
	UnknownItems []ScreenerUnknownItem
}

const (
	maxFunnelUnknownSamples = 20
	maxResultUnknownItems   = 50
)

// CollectUnknownItems retains the reasons for candidates whose final decision
// is unknown. The funnel also carries standalone unknowns for individual steps.
func CollectUnknownItems(prefilters [][]ScreenerUnknownItem, rules []CandidateRuleEvalResult) []ScreenerUnknownItem {
	var items []ScreenerUnknownItem
	for i, result := range rules {
		if result.Outcome != EvalUnknown {
			continue
		}
		if i < len(prefilters) {
			for _, item := range prefilters[i] {
				items = appendUnknownSample(items, item, maxResultUnknownItems)
			}
		}
		for _, item := range result.UnknownItems {
			items = appendUnknownSample(items, item, maxResultUnknownItems)
		}
	}
	return items
}

func appendUnknownSample(items []ScreenerUnknownItem, item ScreenerUnknownItem, limit int) []ScreenerUnknownItem {
	at, found := slices.BinarySearchFunc(items, item, compareUnknownItems)
	if found || at >= limit {
		return items
	}
	if len(items) == limit {
		items = items[:limit-1]
	}
	return slices.Insert(items, at, item)
}

func compareUnknownItems(a, b ScreenerUnknownItem) int {
	for _, pair := range [][2]string{{a.Code, b.Code}, {a.Stage, b.Stage}, {a.Field, b.Field}, {a.FieldLabel, b.FieldLabel}, {a.Reason, b.Reason}} {
		if cmp := strings.Compare(pair[0], pair[1]); cmp != 0 {
			return cmp
		}
	}
	return 0
}

func ruleUnknown(rule ScreenRule, code, name, reason string) ScreenerUnknownItem {
	field, label := rule.Field, rule.Field
	if def, ok := FieldByID(field); ok {
		label = def.Label
	}
	if field == "block" {
		switch value := rule.Value.(type) {
		case string:
			field = value
		case map[string]any:
			if id, ok := value["id"].(string); ok {
				field = id
			}
		}
		if block, ok := BlockByID(field); ok {
			label = block.Name
		}
	} else if field == "expr" {
		label = "自定义公式"
	}
	if reason == "" {
		reason = fmt.Sprintf("缺少「%s」数据", label)
	}
	return ScreenerUnknownItem{Code: code, Name: name, Stage: "rule", Field: field, FieldLabel: label, Reason: reason}
}

// UnknownReason describes missing history within the window evaluated by a
// technical rule. Scalar rules use the corresponding catalog field label.
func (p *Program) UnknownReason(s *Series, day string) string {
	if p.UsesPureSnapshot() {
		for _, ident := range p.UsedIdents() {
			if s == nil || !finite(seriesValue(evalIdent(ident, s), s.Len()-1)) {
				if def, ok := FieldByID(ident); ok {
					return fmt.Sprintf("缺少「%s」数据", def.Label)
				}
			}
		}
		return "缺少公式所需快照数据"
	}
	if s.Len() == 0 || s.Dates[s.Len()-1] != day {
		return "缺少目标日日线数据"
	}
	if s.suspendedAt(s.Len() - 1) {
		return "目标日停牌，无成交日线"
	}
	required := p.RequiredBars()
	var gaps []string
	traded := 0
	start := s.windowStart(s.Len(), required)
	for i := s.Len() - 1; i >= start; i-- {
		if s.marketGapAt(i) && len(gaps) < 3 {
			gaps = append(gaps, s.Dates[i])
		}
		if value := sourceRawOrPrice(s.rawClose, s.Close, i); finite(value) && value > 0 {
			traded++
		}
	}
	if len(gaps) > 0 {
		return fmt.Sprintf("缺少 %s 的日线数据", strings.Join(gaps, "、"))
	}
	if traded < required {
		return fmt.Sprintf("历史日线不足（当前 %d 根）", traded)
	}
	return "缺少公式所需的日线或指标输入"
}

// RuleEvalFunc 由调用方注入的单条规则求值回调（复用桌面端或 capability 的标量/公式求值）。
type RuleEvalFunc func(candIdx int, rule ScreenRule) (outcome EvalOutcome, reason string, ev *HitEvidence, snapUnknown bool)

// RuleLabelFunc 生成可读的规则标签（用于漏斗归因展示）。
func RuleLabel(r ScreenRule) string {
	switch r.Field {
	case "block":
		if _, sum, err := CompileBlockRule(r); err == nil && sum != "" {
			return sum
		}
		return "形态积木"
	case "expr":
		if s, ok := r.Value.(string); ok && strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
		return "自定义公式"
	default:
		label := r.Field
		if def, ok := FieldByID(r.Field); ok {
			label = def.Label
		}
		return formatRulePreview(label, r)
	}
}

// EvalRuleGroupsWithFunnel keeps the flat-rule API on top of the tree evaluator.
func EvalRuleGroupsWithFunnel(candidateCount int, initial []EvalOutcome, groups []ScreenRuleGroup, evalRule RuleEvalFunc, collectFunnel bool) ([]CandidateRuleEvalResult, []RuleFunnelStat) {
	return EvalRuleTreeWithFunnel(candidateCount, initial, liftRuleGroups(groups),
		func(i int, rule *ScreenRule) (EvalOutcome, string, *HitEvidence, bool) { return evalRule(i, *rule) }, collectFunnel)
}

type ruleEvalNode struct {
	rule      *ScreenRule
	any       bool
	children  []*ruleEvalNode
	statIndex int
}

// EvalRuleTreeWithFunnel evaluates enabled nodes using strict Kleene logic.
// The callback receives the same leaf pointers as ActiveRules, so two rule
// occurrences can have distinct compiled programs even when their IDs repeat.
// A funnel visits every enabled branch to measure standalone hits. Without it,
// evaluation stops once the result is decided.
// Callbacks may run concurrently for different candidate indices on large scans.
func EvalRuleTreeWithFunnel(candidateCount int, initial []EvalOutcome, root *ScreenRuleNode,
	evalRule func(int, *ScreenRule) (EvalOutcome, string, *HitEvidence, bool), collectFunnel bool,
	identity ...func(int) (code, name string),
) ([]CandidateRuleEvalResult, []RuleFunnelStat) {
	results := make([]CandidateRuleEvalResult, candidateCount)
	if candidateCount == 0 {
		return results, nil
	}

	legacy := root != nil && root.legacyRoot
	var stats []RuleFunnelStat
	var build func(*ScreenRuleNode, *ScreenRuleNode, int) *ruleEvalNode
	build = func(node, parent *ScreenRuleNode, depth int) *ruleEvalNode {
		if node == nil || !node.Enabled {
			return nil
		}
		plan := &ruleEvalNode{rule: node.Rule, any: node.Kind == RuleNodeAny, statIndex: -1}
		var stat RuleFunnelStat
		track := collectFunnel && (!legacy || node.Kind == RuleNodeLeaf || plan.any)
		if collectFunnel {
			stat = RuleFunnelStat{ID: node.ID, Label: node.Name, Depth: depth, NodeKind: node.Kind}
			if parent != nil {
				stat.ParentID = parent.ID
			}
			if node.Kind == RuleNodeLeaf && node.Rule != nil {
				stat.Kind, stat.Field = "rule", node.Rule.Field
				if stat.Label == "" {
					stat.Label = RuleLabel(*node.Rule)
				}
				if parent != nil {
					stat.GroupID, stat.GroupLogic = parent.ID, "and"
					if parent.Kind == RuleNodeAny {
						stat.GroupLogic = "or"
					}
				}
			} else {
				stat.Kind, stat.GroupID, stat.GroupLogic = "group", node.ID, "and"
				if plan.any {
					stat.GroupLogic = "or"
				}
			}
			if !legacy {
				plan.statIndex = len(stats)
				stats = append(stats, stat)
			}
		}
		for i := range node.Children {
			if child := build(&node.Children[i], node, depth+1); child != nil {
				plan.children = append(plan.children, child)
			}
		}
		if plan.rule == nil && len(plan.children) == 0 {
			if plan.statIndex >= 0 {
				stats = stats[:plan.statIndex]
			}
			return nil
		}
		if track {
			if stat.Label == "" {
				label := "全部满足"
				if plan.any {
					label = "任一满足"
				}
				stat.Label = fmt.Sprintf("%s（%d 条条件）", label, len(plan.children))
			}
			if legacy {
				plan.statIndex = len(stats)
				stats = append(stats, stat)
			} else {
				stats[plan.statIndex] = stat
			}
		}
		return plan
	}
	tree := build(root, nil, 0)

	var eval func(*ruleEvalNode, int, bool, []RuleFunnelStat) CandidateRuleEvalResult
	eval = func(node *ruleEvalNode, index int, inFunnel bool, local []RuleFunnelStat) CandidateRuleEvalResult {
		result := CandidateRuleEvalResult{Outcome: EvalHit}
		if node.rule != nil {
			out, reason, ev, snapUnknown := evalRule(index, node.rule)
			result.Outcome, result.SnapUnknown = out, out == EvalUnknown && snapUnknown
			if out == EvalUnknown && len(identity) > 0 {
				code, name := identity[0](index)
				result.UnknownItems = []ScreenerUnknownItem{ruleUnknown(*node.rule, code, name, reason)}
			}
			if out == EvalHit {
				if reason != "" {
					result.Reasons = []string{reason}
				}
				if ev != nil {
					copyEv := *ev
					if copyEv.RuleID == "" {
						copyEv.RuleID = node.rule.ID
					}
					result.Evidences = []HitEvidence{copyEv}
				}
			}
		} else {
			decisive := EvalMiss
			if node.any {
				result.Outcome, decisive = EvalMiss, EvalHit
			}
			for _, child := range node.children {
				// AND siblings narrow the input in order. OR alternatives share
				// the same input, and the parent counts their union once.
				childResult := eval(child, index, inFunnel && (node.any || result.Outcome == EvalHit), local)
				if childResult.Outcome == decisive {
					result.Outcome = decisive
				} else if childResult.Outcome == EvalUnknown && result.Outcome != decisive {
					result.Outcome = EvalUnknown
					result.SnapUnknown = result.SnapUnknown || childResult.SnapUnknown
					result.UnknownItems = append(result.UnknownItems, childResult.UnknownItems...)
				}
				if childResult.Outcome == EvalHit {
					result.Reasons = append(result.Reasons, childResult.Reasons...)
					result.Evidences = append(result.Evidences, childResult.Evidences...)
				}
				if result.Outcome == decisive && !collectFunnel && !(legacy && node.any) {
					break
				}
			}
			if result.Outcome != EvalHit {
				result.Reasons, result.Evidences = nil, nil
			}
			result.SnapUnknown = result.Outcome == EvalUnknown && result.SnapUnknown
			if result.Outcome != EvalUnknown {
				result.UnknownItems = nil
			}
		}
		if node.statIndex >= 0 {
			stat := &local[node.statIndex]
			if result.Outcome == EvalHit {
				stat.StandaloneHit++
			}
			if inFunnel {
				stat.BeforeCount++
				//exhaustive:enforce
				switch result.Outcome {
				case EvalHit:
					stat.PassCount++
					stat.AfterCount++
				case EvalMiss:
					stat.MissCount++
				case EvalUnknown:
					stat.UnknownCount++
					if len(result.UnknownItems) > 0 {
						stat.UnknownSamples = appendUnknownSample(stat.UnknownSamples, result.UnknownItems[0], maxFunnelUnknownSamples)
					}
				}
			}
		}
		return result
	}

	evalRange := func(start, end int, local []RuleFunnelStat) {
		for i := start; i < end; i++ {
			outcome := EvalHit
			if i < len(initial) {
				outcome = initial[i]
			}
			results[i] = CandidateRuleEvalResult{Outcome: outcome, SnapUnknown: outcome == EvalUnknown}
			if tree == nil || (!collectFunnel && outcome == EvalMiss) {
				continue
			}
			result := eval(tree, i, outcome == EvalHit, local)
			switch {
			case outcome == EvalMiss || result.Outcome == EvalMiss:
				results[i] = CandidateRuleEvalResult{Outcome: EvalMiss}
			case outcome == EvalUnknown:
				// An unknown prefilter only becomes known if a rule rejects it.
				results[i].UnknownItems = result.UnknownItems
			default:
				results[i] = result
			}
		}
	}

	workers := min(runtime.GOMAXPROCS(0), 8)
	if tree == nil || candidateCount < 256 || workers == 1 {
		evalRange(0, candidateCount, stats)
		return results, stats
	}
	workerStats := make([][]RuleFunnelStat, workers)
	var wg sync.WaitGroup
	for i := range workers {
		wg.Go(func() {
			local := make([]RuleFunnelStat, len(stats))
			evalRange(i*candidateCount/workers, (i+1)*candidateCount/workers, local)
			workerStats[i] = local
		})
	}
	wg.Wait()
	for _, local := range workerStats {
		for i, from := range local {
			to := &stats[i]
			to.BeforeCount += from.BeforeCount
			to.PassCount += from.PassCount
			to.AfterCount += from.AfterCount
			to.MissCount += from.MissCount
			to.UnknownCount += from.UnknownCount
			to.StandaloneHit += from.StandaloneHit
			for _, sample := range from.UnknownSamples {
				to.UnknownSamples = appendUnknownSample(to.UnknownSamples, sample, maxFunnelUnknownSamples)
			}
		}
	}
	return results, stats
}

// GroupRowInput 分组聚合的通用精简行输入，供桌面端 ScreenerRow 与 capability/MCP 共享同一聚合实现。
type GroupRowInput struct {
	Code       string
	Name       string
	ChangePct  *float64
	Amount     *float64
	InZT       bool
	Industry   string
	Board      string
	BoardCount *int
	BoardType  string
	Reason     string
}

// AggregateGroups 按指定维度（industry/board/board_count/board_type/reason）对命中行做统计聚合。
func AggregateGroups(rows []GroupRowInput, groupBy string) []ScreenerGroupAggregate {
	groupBy = strings.TrimSpace(strings.ToLower(groupBy))
	if groupBy == "" || len(rows) == 0 {
		return nil
	}

	type bucket struct {
		key     string
		label   string
		members []GroupRowInput
	}
	buckets := map[string]*bucket{}
	for _, r := range rows {
		key, label := groupKeyAndLabel(r, groupBy)
		b, ok := buckets[key]
		if !ok {
			b = &bucket{key: key, label: label}
			buckets[key] = b
		}
		b.members = append(b.members, r)
	}

	total := float64(len(rows))
	out := make([]ScreenerGroupAggregate, 0, len(buckets))
	for _, b := range buckets {
		agg := ScreenerGroupAggregate{
			Key:      b.key,
			Label:    b.label,
			Count:    len(b.members),
			SharePct: math.Round(float64(len(b.members))/total*10000) / 100,
		}
		pcts := make([]float64, 0, len(b.members))
		sumPct := 0.0
		var leader *GroupRowInput
		for i := range b.members {
			m := &b.members[i]
			if m.InZT {
				agg.LimitUpCount++
			}
			if m.Amount != nil && *m.Amount > 0 && !math.IsNaN(*m.Amount) {
				agg.TotalAmount += *m.Amount
			}
			if m.ChangePct != nil && !math.IsNaN(*m.ChangePct) {
				p := *m.ChangePct
				pcts = append(pcts, p)
				sumPct += p
				switch {
				case p > 0:
					agg.UpCount++
				case p < 0:
					agg.DownCount++
				default:
					agg.FlatCount++
				}
				if leader == nil || *leader.ChangePct < p || (*leader.ChangePct == p && m.Code < leader.Code) {
					leader = m
				}
			}
		}
		if len(pcts) > 0 {
			avg := math.Round((sumPct/float64(len(pcts)))*100) / 100
			agg.AvgChangePct = &avg
			sort.Float64s(pcts)
			mid := len(pcts) / 2
			var med float64
			if len(pcts)%2 == 1 {
				med = pcts[mid]
			} else {
				med = (pcts[mid-1] + pcts[mid]) / 2
			}
			med = math.Round(med*100) / 100
			agg.MedianChangePct = &med
		}
		if leader != nil {
			agg.LeaderCode = leader.Code
			agg.LeaderName = leader.Name
			if leader.ChangePct != nil {
				v := *leader.ChangePct
				agg.LeaderChangePct = &v
			}
		}
		// 组内按涨幅降序取前 5 只代码作为下钻样本
		sorted := make([]GroupRowInput, len(b.members))
		copy(sorted, b.members)
		sort.SliceStable(sorted, func(i, j int) bool {
			pi, pj := sorted[i].ChangePct, sorted[j].ChangePct
			switch {
			case pi == nil && pj == nil:
				return sorted[i].Code < sorted[j].Code
			case pi == nil:
				return false
			case pj == nil:
				return true
			case *pi != *pj:
				return *pi > *pj
			default:
				return sorted[i].Code < sorted[j].Code
			}
		})
		sampleN := len(sorted)
		if sampleN > 5 {
			sampleN = 5
		}
		agg.SampleCodes = make([]string, sampleN)
		for i := 0; i < sampleN; i++ {
			agg.SampleCodes[i] = sorted[i].Code
		}
		out = append(out, agg)
	}

	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		ai, aj := out[i].AvgChangePct, out[j].AvgChangePct
		switch {
		case ai == nil && aj != nil:
			return false
		case ai != nil && aj == nil:
			return true
		case ai != nil && aj != nil && *ai != *aj:
			return *ai > *aj
		}
		return out[i].Key < out[j].Key
	})
	return out
}

func groupKeyAndLabel(r GroupRowInput, groupBy string) (string, string) {
	switch groupBy {
	case "industry":
		v := strings.TrimSpace(r.Industry)
		if v == "" {
			return "未分类", "未分类"
		}
		return v, v
	case "board":
		v := strings.TrimSpace(r.Board)
		if v == "" {
			return "未知板块", "未知板块"
		}
		return v, v
	case "board_count":
		if r.BoardCount == nil {
			return "unknown", "连板未知"
		}
		if *r.BoardCount <= 0 {
			return "0", "未连板"
		}
		if *r.BoardCount == 1 {
			return "1", "首板"
		}
		return fmt.Sprintf("%d", *r.BoardCount), fmt.Sprintf("%d连板", *r.BoardCount)
	case "board_type":
		v := strings.TrimSpace(r.BoardType)
		if v == "" {
			return "非涨停/未知", "非涨停/未知"
		}
		return v, v
	case "reason":
		v := market.PrimaryThemeToken(r.Reason)
		if idx := strings.Index(v, "/"); idx > 0 {
			v = strings.TrimSpace(v[:idx])
		}
		if v == "" {
			return "无主因", "无主因"
		}
		return v, v
	default:
		return "未分类", "未分类"
	}
}

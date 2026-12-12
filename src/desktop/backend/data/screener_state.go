package data

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/screener"
)

type DynamicBoardEventKind = screener.DynamicBoardEventKind
type DynamicBoardMember = screener.DynamicBoardMember
type DynamicBoardEvent = screener.DynamicBoardEvent
type DynamicBoardState = screener.DynamicBoardState

const (
	DynamicBoardEventEnter = screener.DynamicBoardEventEnter
	DynamicBoardEventExit  = screener.DynamicBoardEventExit

	maxDynamicBoardRecentEvents = 200
)

func cloneFloatPtr(p *float64) *float64 {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func cloneBoardState(st *DynamicBoardState) DynamicBoardState {
	if st == nil {
		return DynamicBoardState{Members: map[string]DynamicBoardMember{}}
	}
	cp := *st
	cp.Members = make(map[string]DynamicBoardMember, len(st.Members))
	for k, m := range st.Members {
		mCopy := m
		mCopy.EnterPrice = cloneFloatPtr(m.EnterPrice)
		mCopy.LastPrice = cloneFloatPtr(m.LastPrice)
		mCopy.ChangePct = cloneFloatPtr(m.ChangePct)
		mCopy.HitReasons = append([]string(nil), m.HitReasons...)
		cp.Members[k] = mCopy
	}
	if len(st.RecentEvents) > 0 {
		cp.RecentEvents = make([]DynamicBoardEvent, len(st.RecentEvents))
		for i, ev := range st.RecentEvents {
			evCopy := ev
			evCopy.Price = cloneFloatPtr(ev.Price)
			evCopy.ChangePct = cloneFloatPtr(ev.ChangePct)
			evCopy.HitReasons = append([]string(nil), ev.HitReasons...)
			cp.RecentEvents[i] = evCopy
		}
	}
	return cp
}

func cloneAllBoardStates(src map[string]*DynamicBoardState) map[string]*DynamicBoardState {
	dst := make(map[string]*DynamicBoardState, len(src))
	for id, st := range src {
		if st == nil {
			continue
		}
		cp := cloneBoardState(st)
		dst[id] = &cp
	}
	return dst
}

func isBoardSettledFor(st *DynamicBoardState, targetDate, specHash string) bool {
	if st == nil || targetDate == "" || specHash == "" {
		return false
	}
	return st.BaselineSpecHash == specHash && st.LastSettledDate == targetDate && st.SettledSpecHash == specHash
}

// GetDynamicBoardState 返回单个动态板块当前已确认的在池成员与状态快照（从统一原子文档读取）。
func GetDynamicBoardState(boardID string) (DynamicBoardState, error) {
	boardID = strings.TrimSpace(boardID)
	if boardID == "" {
		return DynamicBoardState{Members: map[string]DynamicBoardMember{}}, fmt.Errorf("缺少动态板块 ID")
	}
	dynamicBoardsMu.Lock()
	defer dynamicBoardsMu.Unlock()
	doc, err := loadDynamicBoardsDocLocked()
	if err != nil {
		return DynamicBoardState{Members: map[string]DynamicBoardMember{}}, err
	}
	// 当板块配置落盘且存在对应配置项时校验规则指纹；未落盘的纯内存单测按原状态返回
	if dynamicBoardsPath != "" {
		var found *ScreenSpec
		for i := range doc.Boards {
			if doc.Boards[i].ID == boardID {
				found = &doc.Boards[i]
				break
			}
		}
		if found == nil {
			return DynamicBoardState{BoardID: boardID, Members: map[string]DynamicBoardMember{}}, nil
		}
		curHash := computeScreenSpecHash(*found)
		st, ok := doc.States[boardID]
		if !ok || st == nil {
			return DynamicBoardState{BoardID: boardID, SpecHash: curHash, Members: map[string]DynamicBoardMember{}}, nil
		}
		cp := cloneBoardState(st)
		if cp.SpecHash != curHash {
			cp.SpecHash = curHash
			cp.LastSettledDate = ""
			cp.SettledSpecHash = ""
		}
		return cp, nil
	}
	st, ok := doc.States[boardID]
	if !ok || st == nil {
		return DynamicBoardState{BoardID: boardID, Members: map[string]DynamicBoardMember{}}, nil
	}
	return cloneBoardState(st), nil
}

// ListDynamicBoardEvents 返回单个（或全部，当 boardID 为空时）动态板块最近的入池/出池变动事件（最新在前）。
func ListDynamicBoardEvents(boardID string, limit int) ([]DynamicBoardEvent, error) {
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	boardID = strings.TrimSpace(boardID)
	dynamicBoardsMu.Lock()
	defer dynamicBoardsMu.Unlock()
	doc, err := loadDynamicBoardsDocLocked()
	if err != nil {
		return nil, err
	}
	activeIDs := map[string]bool(nil)
	if dynamicBoardsPath != "" {
		activeIDs = make(map[string]bool, len(doc.Boards))
		for _, b := range doc.Boards {
			activeIDs[b.ID] = true
		}
	}
	var out []DynamicBoardEvent
	if boardID != "" {
		if activeIDs != nil && !activeIDs[boardID] {
			return []DynamicBoardEvent{}, nil
		}
		if st, ok := doc.States[boardID]; ok && st != nil {
			cp := cloneBoardState(st)
			out = append(out, cp.RecentEvents...)
		}
	} else {
		for id, st := range doc.States {
			if st == nil || (activeIDs != nil && !activeIDs[id]) {
				continue
			}
			cp := cloneBoardState(st)
			out = append(out, cp.RecentEvents...)
		}
		sort.SliceStable(out, func(i, j int) bool {
			if out[i].At != out[j].At {
				return out[i].At > out[j].At
			}
			return out[i].ID > out[j].ID
		})
	}
	if len(out) > limit {
		out = out[:limit]
	}
	if out == nil {
		out = []DynamicBoardEvent{}
	}
	return out, nil
}

// computeScreenSpecHash 计算影响筛选结果的规范指纹（忽略展示排序与条数上限，规则顺序无关）。
func computeScreenSpecHash(spec ScreenSpec) string {
	return computeScreenSpecHashWithSemantics(spec, screener.BuiltinIndicatorSemanticsVersion)
}

func computeScreenSpecHashWithSemantics(spec ScreenSpec, version string) string {
	spec = normalizeScreenSpec(spec)
	tree := screener.EffectiveRuleTree(spec)
	semantics := ""
	var customs []screener.CustomIndicatorSpec
	customsLoaded := false
	for _, rule := range tree.ActiveRules() {
		expr := rule.Field
		switch rule.Field {
		case "expr":
			expr, _ = rule.Value.(string)
		case "block":
			expr, _, _ = screener.CompileBlockRule(*rule)
		}
		if program, err := screener.Compile(expr); err == nil {
			// Expand saved custom outputs through the same compiler as real scans.
			// Ordinary strategies need no registry I/O and retain their legacy payload.
			for _, ident := range program.UsedIdents() {
				if !strings.HasPrefix(ident, "custom.") {
					continue
				}
				if !customsLoaded {
					customs, _ = ListCustomIndicators()
					customsLoaded = true
				}
				if bound, err := screener.CompileWithCustom(expr, customs); err == nil {
					program = bound
				}
				break
			}
			for _, ident := range program.UsedIdents() {
				if strings.HasPrefix(ident, "td_") || strings.HasPrefix(ident, "boxz_") || strings.HasPrefix(ident, "pvol_") || strings.HasPrefix(ident, "fish_") {
					semantics = version
					break
				}
			}
		}
		if semantics != "" {
			break
		}
	}
	rules := []string{}
	var groups []string
	var where string
	if spec.Where != nil {
		where = screenRuleTreeFingerprint(tree)
	} else {
		// Encode the lifted legacy groups exactly as existing state files did.
		for i := range tree.Children {
			group := &tree.Children[i]
			active := group.ActiveRules()
			if len(active) == 0 {
				continue
			}
			groupRules := make([]string, 0, len(active))
			for _, rule := range active {
				groupRules = append(groupRules, screenRuleFingerprint(rule))
			}
			sort.Strings(groupRules)
			if i == 0 && len(spec.Rules) > 0 {
				rules = groupRules
				continue
			}
			logic := "and"
			if group.Kind == screener.RuleNodeAny {
				logic = "or"
			}
			b, _ := json.Marshal(struct {
				Logic string   `json:"logic"`
				Rules []string `json:"rules"`
			}{logic, groupRules})
			groups = append(groups, string(b))
		}
		sort.Strings(groups)
	}

	// Keep the original fingerprint for specifications that use only the legacy fields.
	var exclude *ScreenExclusions
	if spec.Exclude.ExcludeSuspended || spec.Exclude.ExcludeNewDays > 0 || len(spec.Exclude.ExcludeBoards) > 0 {
		exclude = &spec.Exclude
	}
	payload, _ := json.Marshal(struct {
		Scope                     ScreenScope       `json:"scope"`
		Mode                      string            `json:"mode"`
		ExcludeST                 bool              `json:"excludeSt"`
		Rules                     []string          `json:"rules"`
		Exclude                   *ScreenExclusions `json:"exclude,omitempty"`
		Groups                    []string          `json:"ruleGroups,omitempty"`
		Where                     string            `json:"where,omitempty"`
		BuiltinIndicatorSemantics string            `json:"builtinIndicatorSemantics,omitempty"`
	}{
		Scope:                     spec.Scope,
		Mode:                      spec.Mode,
		ExcludeST:                 spec.ExcludeST,
		Rules:                     rules,
		Exclude:                   exclude,
		Groups:                    groups,
		Where:                     where,
		BuiltinIndicatorSemantics: semantics,
	})
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:8])
}

func screenRuleFingerprint(rule *ScreenRule) string {
	b, _ := json.Marshal(struct {
		Field  string `json:"f"`
		Op     string `json:"o"`
		Value  any    `json:"v"`
		Value2 any    `json:"v2"`
	}{rule.Field, rule.Op, rule.Value, rule.Value2})
	return string(b)
}

func screenRuleTreeFingerprint(node *screener.ScreenRuleNode) string {
	if !node.Enabled {
		return ""
	}
	if node.Kind == screener.RuleNodeLeaf && node.Rule != nil {
		return screenRuleFingerprint(node.Rule)
	}
	var children []string
	for i := range node.Children {
		if child := screenRuleTreeFingerprint(&node.Children[i]); child != "" {
			children = append(children, child)
		}
	}
	if len(children) == 0 {
		return ""
	}
	sort.Strings(children)
	b, _ := json.Marshal(struct {
		Kind     string   `json:"kind"`
		Children []string `json:"children"`
	}{node.Kind, children})
	return string(b)
}

// applyBoardEvaluation 仅用完整且按时间推进的求值结果更新成员。
// 首次求值及规则变更后静默建立基线。同一基线上的后续完整结果按逐股三态处理：
//   - 单只股票为 EvalHit：未在池中则入池并记事件，已在池中则刷新最新价与命中依据；
//   - 单只股票为 EvalMiss：在池中则出池并记事件；
//   - 单只股票为 EvalUnknown 或未出现在本轮结果中：保留上次确认状态，绝不制造假出池。
func applyBoardEvaluation(
	state *DynamicBoardState,
	spec ScreenSpec,
	eval screenEvaluation,
	nowStr string,
	settled bool,
) (events []DynamicBoardEvent, applied bool) {
	result := eval.result
	tradeDate := result.TargetDate
	if tradeDate == "" || tradeDate < state.LastTargetDate {
		return nil, false
	}

	hash := computeScreenSpecHash(spec)
	rebuild := state.BaselineSpecHash != hash
	canSettle := settled && eval.hasTargetTDX && !eval.historyIncomplete && !eval.snapshotIncomplete
	complete := (result.DataStatus == contract.StatusOK || eval.minorPerStockPartial) && !result.Stale && result.Error == "" && !eval.valuationIncomplete
	asOf := ""
	if complete {
		var ok bool
		asOf, ok = contract.NormalizeAsOf(result.AsOf, result.QuoteDate, "")
		if !ok || asOf[:len(contract.AsOfDateLayout)] != tradeDate {
			return nil, false
		}
		// 纯盘后包只有日期，其截面时点为当日收盘。
		if canSettle && asOf == tradeDate {
			closeMinute := market.MinuteAfternoonClose
			asOf = fmt.Sprintf("%s %02d:%02d:00", tradeDate, closeMinute/60, closeMinute%60)
		}
		// 已用过的时点只允许静默重建基线，或补记首次盘后定稿。
		if asOf < state.LastAppliedAsOf ||
			(asOf == state.LastAppliedAsOf && !rebuild && (!canSettle || isBoardSettledFor(state, tradeDate, hash))) {
			return nil, false
		}
	}

	state.BoardID = spec.ID
	state.BoardName = spec.Name
	state.SpecHash = hash
	state.LastEvalAt = nowStr
	state.LastTargetDate = tradeDate
	state.LastDataStatus = result.DataStatus
	if !complete {
		return nil, false
	}

	if rebuild && state.SettledSpecHash != hash {
		state.LastSettledDate = ""
		state.SettledSpecHash = ""
	}
	// 仅目标日盘后包到齐且策略依赖完整时，标记本日定稿完成。
	if canSettle {
		state.LastSettledDate = tradeDate
		state.SettledSpecHash = hash
	}
	if !rebuild && asOf == state.LastAppliedAsOf {
		return nil, true
	}
	if rebuild || state.Members == nil {
		state.Members = map[string]DynamicBoardMember{}
	}
	state.BaselineSpecHash = hash
	state.LastAppliedAsOf = asOf

	codes := make([]string, 0, len(eval.outcomes))
	for code := range eval.outcomes {
		codes = append(codes, code)
	}
	sort.Strings(codes)

	for _, code := range codes {
		outcome := eval.outcomes[code]
		existing, inPool := state.Members[code]
		switch outcome {
		case screener.EvalHit:
			hitRow := eval.hitRows[code]
			if !inPool {
				member := DynamicBoardMember{
					Code:       code,
					Name:       hitRow.Name,
					EnteredAt:  nowStr,
					EnterDate:  tradeDate,
					EnterPrice: cloneFloatPtr(hitRow.Price),
					LastPrice:  cloneFloatPtr(hitRow.Price),
					ChangePct:  cloneFloatPtr(hitRow.ChangePct),
					HitReasons: append([]string(nil), hitRow.HitReasons...),
				}
				state.Members[code] = member
				if rebuild {
					continue
				}
				events = append(events, DynamicBoardEvent{
					ID:         fmt.Sprintf("%s:%s:%s:%s:%s", spec.ID, tradeDate, nowStr, DynamicBoardEventEnter, code),
					BoardID:    spec.ID,
					BoardName:  spec.Name,
					Kind:       DynamicBoardEventEnter,
					Code:       code,
					Name:       hitRow.Name,
					TradeDate:  tradeDate,
					At:         nowStr,
					Price:      cloneFloatPtr(hitRow.Price),
					ChangePct:  cloneFloatPtr(hitRow.ChangePct),
					HitReasons: append([]string(nil), hitRow.HitReasons...),
					Settled:    settled,
				})
			} else {
				if hitRow.Name != "" {
					existing.Name = hitRow.Name
				}
				existing.LastPrice = cloneFloatPtr(hitRow.Price)
				existing.ChangePct = cloneFloatPtr(hitRow.ChangePct)
				existing.HitReasons = append([]string(nil), hitRow.HitReasons...)
				state.Members[code] = existing
			}
		case screener.EvalMiss:
			if inPool {
				cand := eval.candidateRows[code]
				name := firstNonEmptyStr(cand.Name, existing.Name)
				delete(state.Members, code)
				events = append(events, DynamicBoardEvent{
					ID:        fmt.Sprintf("%s:%s:%s:%s:%s", spec.ID, tradeDate, nowStr, DynamicBoardEventExit, code),
					BoardID:   spec.ID,
					BoardName: spec.Name,
					Kind:      DynamicBoardEventExit,
					Code:      code,
					Name:      name,
					TradeDate: tradeDate,
					At:        nowStr,
					Price:     cloneFloatPtr(cand.Price),
					ChangePct: cloneFloatPtr(cand.ChangePct),
					Settled:   settled,
				})
			}
		case screener.EvalUnknown:
			// 明确保留上次确认状态（在池中继续留池，不在池中不入池）
		}
	}

	if len(events) > 0 {
		next := make([]DynamicBoardEvent, 0, len(events)+len(state.RecentEvents))
		next = append(next, events...)
		next = append(next, state.RecentEvents...)
		if len(next) > maxDynamicBoardRecentEvents {
			next = next[:maxDynamicBoardRecentEvents]
		}
		state.RecentEvents = next
	}
	return events, true
}

package data

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/screener"
)

// ScreenScope 定义筛选母集范围（复用 backend/screener 单一真源，人机同源）。
type ScreenScope = screener.ScreenScope

// ScreenExclusions 全局常驻排雷层（复用 backend/screener 单一真源）。
type ScreenExclusions = screener.ScreenExclusions

// ScreenRule 单条筛选条件（复用 backend/screener 单一真源）。
type ScreenRule = screener.ScreenRule

// ScreenRuleGroup 结构化 AND/OR 规则组（复用 backend/screener 单一真源）。
type ScreenRuleGroup = screener.ScreenRuleGroup

// ScreenRuleNode 是可嵌套的布尔条件或单条叶子规则。
type ScreenRuleNode = screener.ScreenRuleNode

// ScreenSpec 统一选股筛选器、动态板块与 AI/MCP 共用的唯一筛选规范。
type ScreenSpec = screener.ScreenSpec

// RuleFunnelStat 单步/单条规则漏斗统计与未知归因。
type RuleFunnelStat = screener.RuleFunnelStat

// ScreenerGroupAggregate 命中结果的分组聚合统计。
type ScreenerGroupAggregate = screener.ScreenerGroupAggregate

// ScreenSpecDraftValidation 结构化选股草案静态校验回执。
type ScreenSpecDraftValidation = screener.ScreenSpecDraftValidation

type dynamicBoardsDoc = screener.DynamicBoardsDocument[*DynamicBoardState]

const currentBuiltInSyncVersion = 2

type legacyDynamicBoardStateDoc struct {
	Version int                           `json:"version"`
	Boards  map[string]*DynamicBoardState `json:"boards"`
	States  map[string]*DynamicBoardState `json:"states"`
}

var (
	dynamicBoardsMu   sync.Mutex
	dynamicBoardsPath string
	dynamicBoardsMem  *dynamicBoardsDoc
)

// ConfigureDynamicBoardsFile 配置动态板块与成员状态的统一 JSON 持久化文件路径（同文件原子提交）。
func ConfigureDynamicBoardsFile(path string) {
	dynamicBoardsMu.Lock()
	dynamicBoardsPath = strings.TrimSpace(path)
	dynamicBoardsMem = nil
	dynamicBoardsMu.Unlock()
}

func defaultDynamicBoards() []ScreenSpec {
	now := time.Now().In(market.TradingLocation).Format(time.RFC3339)
	return []ScreenSpec{
		{
			ID:          "dyn_first_board",
			Name:        "首板涨停·非ST",
			Description: "今日涨停池首板（连板数 = 1），排除 ST 与停牌",
			Scope:       ScreenScope{Kind: "pool", Value: "zt"},
			Mode:        "live",
			ExcludeST:   true,
			Exclude:     ScreenExclusions{ExcludeST: true, ExcludeSuspended: true},
			Rules: []ScreenRule{
				{ID: "r_board1", Field: "board_count", Op: "==", Value: 1, Enabled: true},
			},
			SortBy:    "amount",
			SortDir:   "desc",
			BuiltIn:   true,
			UpdatedAt: now,
		},
		{
			ID:          "dyn_active_breakout",
			Name:        "放量突破多头",
			Description: "涨幅 ≥ 3%、成交额 ≥ 10 亿、均线多头排列，排除 ST、停牌与 60 日次新",
			Scope:       ScreenScope{Kind: "all"},
			Mode:        "live",
			ExcludeST:   true,
			Exclude:     ScreenExclusions{ExcludeST: true, ExcludeSuspended: true, ExcludeNewDays: 60},
			Rules: []ScreenRule{
				{ID: "r_chg3", Field: "change_pct", Op: ">=", Value: 3, Enabled: true},
				{ID: "r_amt10e", Field: "amount", Op: ">=", Value: 1000000000, Enabled: true},
				{ID: "r_blk_bull", Field: "block", Op: "eval", Value: "ma_bull_align", Enabled: true},
			},
			SortBy:    "change_pct",
			SortDir:   "desc",
			GroupBy:   "industry",
			BuiltIn:   true,
			UpdatedAt: now,
		},
		{
			ID:          "dyn_yzt",
			Name:        "昨日涨停连板池",
			Description: "前一交易日收盘封住涨停的标的，盘中跟踪溢价与晋级",
			Scope:       ScreenScope{Kind: "pool", Value: "yzt"},
			Mode:        "live",
			ExcludeST:   true,
			Exclude:     ScreenExclusions{ExcludeST: true},
			Rules:       []ScreenRule{},
			SortBy:      "change_pct",
			SortDir:     "desc",
			BuiltIn:     true,
			UpdatedAt:   now,
		},
		{
			ID:          "dyn_value_growth",
			Name:        "高ROE绩优成长",
			Description: "ROE ≥ 15% 且净利同比 ≥ 20%、PE 0~40 倍，排除 ST 与停牌",
			Scope:       ScreenScope{Kind: "all"},
			Mode:        "live",
			ExcludeST:   true,
			Exclude:     ScreenExclusions{ExcludeST: true, ExcludeSuspended: true},
			Rules: []ScreenRule{
				{ID: "r_roe15", Field: "roe", Op: ">=", Value: 15, Enabled: true},
				{ID: "r_py20", Field: "profit_yoy", Op: ">=", Value: 20, Enabled: true},
				{ID: "r_pe40", Field: "pe_ttm", Op: "between", Value: 0, Value2: 40, Enabled: true},
			},
			SortBy:    "profit_yoy",
			SortDir:   "desc",
			GroupBy:   "industry",
			BuiltIn:   true,
			UpdatedAt: now,
		},
		{
			ID:          "dyn_lianban",
			Name:        "连板强势·非ST",
			Description: "今日连续 2 板及以上涨停标的",
			Scope:       ScreenScope{Kind: "pool", Value: "zt"},
			Mode:        "live",
			ExcludeST:   true,
			Exclude:     ScreenExclusions{ExcludeST: true, ExcludeSuspended: true},
			Rules: []ScreenRule{
				{ID: "r_board2", Field: "board_count", Op: ">=", Value: 2, Enabled: true},
			},
			SortBy:    "board_count",
			SortDir:   "desc",
			BuiltIn:   true,
			UpdatedAt: now,
		},
		{
			ID:          "dyn_sprint_zt",
			Name:        "冲刺涨停",
			Description: "涨幅 ≥ 7% 且尚未封板，排除 ST",
			Scope:       ScreenScope{Kind: "all"},
			Mode:        "live",
			ExcludeST:   true,
			Rules: []ScreenRule{
				{ID: "r_chg7", Field: "change_pct", Op: ">=", Value: 7, Enabled: true},
				{ID: "r_not_zt", Field: "in_zt", Op: "==", Value: false, Enabled: true},
			},
			SortBy:    "change_pct",
			SortDir:   "desc",
			BuiltIn:   true,
			UpdatedAt: now,
		},
		{
			ID:          "dyn_active_vol",
			Name:        "放量活跃股",
			Description: "涨幅 ≥ 3%、换手 ≥ 5%、成交额 ≥ 3 亿、排除 ST",
			Scope:       ScreenScope{Kind: "all"},
			Mode:        "live",
			ExcludeST:   true,
			Rules: []ScreenRule{
				{ID: "r_chg3", Field: "change_pct", Op: ">=", Value: 3, Enabled: true},
				{ID: "r_turn5", Field: "turnover", Op: ">=", Value: 5, Enabled: true},
				{ID: "r_amt3e", Field: "amount", Op: ">=", Value: 300000000, Enabled: true},
			},
			SortBy:    "amount",
			SortDir:   "desc",
			BuiltIn:   true,
			UpdatedAt: now,
		},
		{
			ID:          "dyn_small_cap",
			Name:        "小盘高换手",
			Description: "流通市值 ≤ 100 亿、换手率 ≥ 8%、涨幅 ≥ 2%",
			Scope:       ScreenScope{Kind: "all"},
			Mode:        "live",
			ExcludeST:   true,
			Rules: []ScreenRule{
				{ID: "r_mv100", Field: "float_mv", Op: "<=", Value: 10000000000, Enabled: true},
				{ID: "r_turn8", Field: "turnover", Op: ">=", Value: 8, Enabled: true},
				{ID: "r_chg2", Field: "change_pct", Op: ">=", Value: 2, Enabled: true},
			},
			SortBy:    "turnover",
			SortDir:   "desc",
			BuiltIn:   true,
			UpdatedAt: now,
		},
	}
}

func cloneScreenSpecs(src []ScreenSpec) []ScreenSpec {
	out := make([]ScreenSpec, len(src))
	for i, s := range src {
		out[i] = cloneScreenSpec(s)
	}
	return out
}

func cloneScreenSpec(spec ScreenSpec) ScreenSpec {
	cloneRules := func(rules []ScreenRule) []ScreenRule {
		out := slices.Clone(rules)
		for i := range out {
			out[i] = cloneScreenRule(out[i])
		}
		return out
	}
	spec.Scope.Codes = slices.Clone(spec.Scope.Codes)
	spec.Exclude.ExcludeBoards = slices.Clone(spec.Exclude.ExcludeBoards)
	spec.Rules = cloneRules(spec.Rules)
	spec.RuleGroups = slices.Clone(spec.RuleGroups)
	for i := range spec.RuleGroups {
		spec.RuleGroups[i].Rules = cloneRules(spec.RuleGroups[i].Rules)
	}
	if spec.Where != nil {
		where := cloneScreenRuleNode(*spec.Where)
		spec.Where = &where
	}
	return spec
}

func cloneScreenRule(rule ScreenRule) ScreenRule {
	rule.Value = cloneScreenRuleValue(rule.Value)
	rule.Value2 = cloneScreenRuleValue(rule.Value2)
	return rule
}

func cloneScreenRuleNode(node ScreenRuleNode) ScreenRuleNode {
	if node.Rule != nil {
		rule := cloneScreenRule(*node.Rule)
		node.Rule = &rule
	}
	node.Children = slices.Clone(node.Children)
	for i := range node.Children {
		node.Children[i] = cloneScreenRuleNode(node.Children[i])
	}
	return node
}

func cloneScreenRuleValue(value any) any {
	switch v := value.(type) {
	case []string:
		return slices.Clone(v)
	case []any:
		out := slices.Clone(v)
		for i := range out {
			out[i] = cloneScreenRuleValue(out[i])
		}
		return out
	case map[string]any:
		out := maps.Clone(v)
		for k, item := range v {
			out[k] = cloneScreenRuleValue(item)
		}
		return out
	case map[string]float64:
		return maps.Clone(v)
	default:
		return value
	}
}

func cloneDynamicBoardsDoc(doc *dynamicBoardsDoc) *dynamicBoardsDoc {
	if doc == nil {
		return &dynamicBoardsDoc{
			Version:             1,
			BuiltInSyncVersion:  currentBuiltInSyncVersion,
			LegacyStateMigrated: true,
			Boards:              []ScreenSpec{},
			States:              map[string]*DynamicBoardState{},
		}
	}
	return &dynamicBoardsDoc{
		Version:             1,
		BuiltInSyncVersion:  doc.BuiltInSyncVersion,
		LegacyStateMigrated: doc.LegacyStateMigrated,
		Boards:              cloneScreenSpecs(doc.Boards),
		States:              cloneAllBoardStates(doc.States),
	}
}

// syncBuiltInDynamicBoardsLocked 一次性将新版默认内置板块（首板涨停·非ST、放量突破多头、昨日涨停连板池、高ROE绩优成长）
// 补齐到已有内置板块的 dynamic-boards.json；仅按 BuiltInSyncVersion 执行一次，绝不覆盖用户自建或复原已删板块。
func syncBuiltInDynamicBoardsLocked(doc *dynamicBoardsDoc) bool {
	if doc == nil || doc.BuiltInSyncVersion >= currentBuiltInSyncVersion {
		return false
	}
	hasBuiltIn := false
	for _, b := range doc.Boards {
		if b.BuiltIn {
			hasBuiltIn = true
			break
		}
		switch b.ID {
		case "dyn_yzt", "dyn_first_board", "dyn_lianban", "dyn_sprint_zt", "dyn_active_vol", "dyn_small_cap":
			hasBuiltIn = true
		}
		if hasBuiltIn {
			break
		}
	}
	if !hasBuiltIn {
		doc.BuiltInSyncVersion = currentBuiltInSyncVersion
		return false
	}
	defaults := defaultDynamicBoards()
	byID := make(map[string]int, len(doc.Boards))
	for i, b := range doc.Boards {
		byID[b.ID] = i
	}
	var missing []ScreenSpec
	for _, id := range []string{"dyn_first_board", "dyn_active_breakout", "dyn_yzt", "dyn_value_growth"} {
		var def ScreenSpec
		found := false
		for _, d := range defaults {
			if d.ID == id {
				def = d
				found = true
				break
			}
		}
		if !found {
			continue
		}
		if idx, exists := byID[id]; exists {
			// 仅同步旧默认占位文案，不覆盖用户自定义规则或改名
			if doc.Boards[idx].BuiltIn {
				if id == "dyn_first_board" && doc.Boards[idx].Name == "首板涨停；非ST" {
					doc.Boards[idx].Name = def.Name
				}
				if id == "dyn_yzt" && doc.Boards[idx].Name == "昨日涨停" {
					doc.Boards[idx].Name = def.Name
				}
			}
			continue
		}
		missing = append(missing, def)
	}
	if len(missing) > 0 {
		doc.Boards = append(missing, doc.Boards...)
	}
	doc.BuiltInSyncVersion = currentBuiltInSyncVersion
	return true
}

// migrateLegacyDynamicBoardStateLocked 一次性把旧版独立状态文件（dynamic-board-state.json）
// 中的匹配板块状态合并进单文件 dynamic-boards.json；完成后持久化 LegacyStateMigrated=true，
// 不删除旧文件且后续重启不再重复导入。
func migrateLegacyDynamicBoardStateLocked(doc *dynamicBoardsDoc) bool {
	if doc == nil || doc.LegacyStateMigrated || dynamicBoardsPath == "" {
		return false
	}
	legacyPath := filepath.Join(filepath.Dir(dynamicBoardsPath), "dynamic-board-state.json")
	raw, err := os.ReadFile(legacyPath)
	if err != nil {
		if os.IsNotExist(err) {
			doc.LegacyStateMigrated = true
		}
		return false
	}
	var legacy legacyDynamicBoardStateDoc
	if err := json.Unmarshal(raw, &legacy); err != nil {
		// 旧文件损坏或解析失败时不得标记已迁移，保留恢复旧文件后重试迁移的机会。
		return false
	}
	if doc.States == nil {
		doc.States = map[string]*DynamicBoardState{}
	}
	boardByID := make(map[string]ScreenSpec, len(doc.Boards))
	for _, b := range doc.Boards {
		boardByID[b.ID] = b
	}
	legacyStates := legacy.Boards
	if len(legacyStates) == 0 {
		legacyStates = legacy.States
	}
	for id, st := range legacyStates {
		if st == nil {
			continue
		}
		spec, exists := boardByID[id]
		if !exists {
			continue
		}
		if _, already := doc.States[id]; already {
			continue
		}
		cp := cloneBoardState(st)
		cp.BoardID = id
		specHash := computeScreenSpecHash(spec)
		if cp.SpecHash != "" && cp.SpecHash != specHash {
			continue
		}
		if cp.SpecHash == "" {
			cp.SpecHash = specHash
		}
		doc.States[id] = &cp
	}
	doc.LegacyStateMigrated = true
	return true
}

func loadDynamicBoardsDocLocked() (*dynamicBoardsDoc, error) {
	if dynamicBoardsMem != nil {
		return dynamicBoardsMem, nil
	}
	if dynamicBoardsPath == "" {
		dynamicBoardsMem = &dynamicBoardsDoc{
			Version:             1,
			BuiltInSyncVersion:  currentBuiltInSyncVersion,
			LegacyStateMigrated: true,
			Boards:              defaultDynamicBoards(),
			States:              map[string]*DynamicBoardState{},
		}
		return dynamicBoardsMem, nil
	}
	raw, err := os.ReadFile(dynamicBoardsPath)
	if err != nil {
		if os.IsNotExist(err) {
			doc := &dynamicBoardsDoc{
				Version:            1,
				BuiltInSyncVersion: currentBuiltInSyncVersion,
				Boards:             defaultDynamicBoards(),
				States:             map[string]*DynamicBoardState{},
			}
			migrateLegacyDynamicBoardStateLocked(doc)
			_ = commitDynamicBoardsDocLocked(doc)
			dynamicBoardsMem = doc
			return doc, nil
		}
		return nil, err
	}
	var doc dynamicBoardsDoc
	if err := json.Unmarshal(raw, &doc); err != nil {
		doc = dynamicBoardsDoc{
			Version:             1,
			BuiltInSyncVersion:  currentBuiltInSyncVersion,
			LegacyStateMigrated: true,
			Boards:              defaultDynamicBoards(),
			States:              map[string]*DynamicBoardState{},
		}
		dynamicBoardsMem = &doc
		return &doc, nil
	}
	if doc.Boards == nil {
		doc.Boards = []ScreenSpec{}
	}
	for i := range doc.Boards {
		doc.Boards[i] = normalizeScreenSpec(doc.Boards[i])
	}
	if doc.States == nil {
		doc.States = map[string]*DynamicBoardState{}
	}
	for id, st := range doc.States {
		if st == nil {
			delete(doc.States, id)
			continue
		}
		if st.Members == nil {
			st.Members = map[string]DynamicBoardMember{}
		}
	}
	migrated := migrateLegacyDynamicBoardStateLocked(&doc)
	synced := syncBuiltInDynamicBoardsLocked(&doc)
	if migrated || synced {
		if err := commitDynamicBoardsDocLocked(&doc); err == nil {
			return dynamicBoardsMem, nil
		}
	}
	dynamicBoardsMem = &doc
	return &doc, nil
}

// commitDynamicBoardsDocLocked 将板块配置与成员状态写入同一份临时文件后单次原子重命名落盘；
// 落盘成功前绝不切换内存引用，确保任意时刻崩溃或写盘失败都只会保留完整旧版本或完整新版本。
func commitDynamicBoardsDocLocked(next *dynamicBoardsDoc) error {
	if next == nil {
		return nil
	}
	if dynamicBoardsPath != "" {
		dir := filepath.Dir(dynamicBoardsPath)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		raw, err := json.MarshalIndent(next, "", "  ")
		if err != nil {
			return err
		}
		tmp := dynamicBoardsPath + ".tmp"
		if err := os.WriteFile(tmp, raw, 0o644); err != nil {
			return err
		}
		if err := os.Rename(tmp, dynamicBoardsPath); err != nil {
			_ = os.Remove(tmp)
			return err
		}
	}
	dynamicBoardsMem = next
	return nil
}

// ListDynamicBoards 返回全部已保存的动态板块（首次启动自动初始化常用模板）。
func ListDynamicBoards() ([]ScreenSpec, error) {
	dynamicBoardsMu.Lock()
	defer dynamicBoardsMu.Unlock()
	doc, err := loadDynamicBoardsDocLocked()
	if err != nil {
		return nil, err
	}
	return cloneScreenSpecs(doc.Boards), nil
}

// SaveDynamicBoard 新增或更新一个动态板块；配置变更与旧规则成员重置在同一份文件内单次原子提交。
func SaveDynamicBoard(spec ScreenSpec) (ScreenSpec, error) {
	if spec.Where != nil {
		draft := ValidateScreenSpecDraft(spec)
		if !draft.Valid {
			return ScreenSpec{}, fmt.Errorf("动态板块规则无效：%s", strings.Join(draft.Errors, "；"))
		}
		spec = draft.Normalized
	} else {
		spec = normalizeScreenSpec(spec)
	}
	spec = cloneScreenSpec(spec)
	if strings.TrimSpace(spec.Name) == "" {
		return ScreenSpec{}, fmt.Errorf("动态板块名称不能为空")
	}
	if strings.TrimSpace(spec.ID) == "" {
		spec.ID = fmt.Sprintf("dyn_%d", time.Now().UnixMilli())
	}
	spec.UpdatedAt = time.Now().In(market.TradingLocation).Format(time.RFC3339)

	dynamicBoardsMu.Lock()
	defer dynamicBoardsMu.Unlock()
	doc, err := loadDynamicBoardsDocLocked()
	if err != nil {
		return ScreenSpec{}, err
	}
	next := cloneDynamicBoardsDoc(doc)
	replaced := false
	for i := range next.Boards {
		if next.Boards[i].ID == spec.ID {
			if next.Boards[i].BuiltIn {
				return ScreenSpec{}, fmt.Errorf("内置动态板块不能修改")
			}
			next.Boards[i] = spec
			replaced = true
			break
		}
	}
	if !replaced {
		next.Boards = append([]ScreenSpec{spec}, next.Boards...)
	}
	newHash := computeScreenSpecHash(spec)
	if st, ok := next.States[spec.ID]; ok && st != nil && st.SpecHash != newHash {
		st.SpecHash = newHash
		st.LastSettledDate = ""
		st.SettledSpecHash = ""
	}
	if err := commitDynamicBoardsDocLocked(next); err != nil {
		return ScreenSpec{}, err
	}
	return cloneScreenSpec(spec), nil
}

// DeleteDynamicBoard 按 ID 删除一个动态板块及其成员状态与事件记录（同文件单次原子提交，绝无半提交状态）。
func DeleteDynamicBoard(id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return fmt.Errorf("缺少动态板块 ID")
	}
	dynamicBoardsMu.Lock()
	defer dynamicBoardsMu.Unlock()
	doc, err := loadDynamicBoardsDocLocked()
	if err != nil {
		return err
	}
	next := cloneDynamicBoardsDoc(doc)
	filtered := make([]ScreenSpec, 0, len(next.Boards))
	for _, b := range next.Boards {
		if b.ID == id {
			if b.BuiltIn {
				return fmt.Errorf("内置动态板块不能删除")
			}
			continue
		}
		filtered = append(filtered, b)
	}
	next.Boards = filtered
	delete(next.States, id)
	return commitDynamicBoardsDocLocked(next)
}

func normalizeScreenSpec(spec ScreenSpec) ScreenSpec {
	return screener.NormalizeSpec(spec)
}

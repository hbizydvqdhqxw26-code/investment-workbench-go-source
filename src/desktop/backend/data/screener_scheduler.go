package data

import (
	"context"
	"sync"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/screener"
)

// DynamicBoardTickCron 交易日每分钟第 30 秒唤醒一次；是否实际执行由 resolve.Clock.PhaseAt 与盘后包定稿状态决定，
// 午休、盘前、非交易日及已完成当日盘后定稿重算的时段直接跳过，零网络零计算开销。
const DynamicBoardTickCron = "CRON_TZ=Asia/Shanghai 30 * * * * 1-5"

// DynamicBoardUpdateEvent 动态板块定时求值与入池/出池变动的 Wails 前端推送事件名。
const DynamicBoardUpdateEvent = "dynamicBoard:update"

// DynamicBoardTickBoardReport 单轮调度中单个动态板块的状态机执行结果。
type DynamicBoardTickBoardReport struct {
	BoardID        string `json:"boardId"`
	BoardName      string `json:"boardName"`
	DataStatus     string `json:"dataStatus"`
	ConfirmedCount int    `json:"confirmedCount"`
	EnterCount     int    `json:"enterCount"`
	ExitCount      int    `json:"exitCount"`
	UnknownCount   int    `json:"unknownCount,omitempty"`
	Applied        bool   `json:"applied"`
	Settled        bool   `json:"settled,omitempty"`
	Error          string `json:"error,omitempty"`
}

// DynamicBoardTickReport 单轮动态板块调度的完整回执（同时作为 Wails 推送载荷）。
type DynamicBoardTickReport struct {
	At         string                        `json:"at"`
	TargetDate string                        `json:"targetDate"`
	Phase      resolve.Phase                 `json:"phase"`
	Settled    bool                          `json:"settled,omitempty"`
	Skipped    bool                          `json:"skipped,omitempty"`
	SkipReason string                        `json:"skipReason,omitempty"`
	Boards     []DynamicBoardTickBoardReport `json:"boards,omitempty"`
	Events     []DynamicBoardEvent           `json:"events,omitempty"`
	Summaries  []DynamicBoardSummary         `json:"summaries,omitempty"`
}

var (
	dynamicBoardTickMu        sync.Mutex
	onBeforeDynamicBoardWrite func() // 仅测试用：用于验证在规则复核与单文件原子落盘之间编辑规则会被配置锁严格互斥
)

// RunDynamicBoardTick 执行一次时钟驱动的动态板块定时评估与入池/出池状态机推进。
// 内置非重入锁，防止慢网络下前后两轮重叠执行；结果在原子落盘成功后经 data.EmitEvent 推送至前端。
func RunDynamicBoardTick(ctx context.Context) (DynamicBoardTickReport, error) {
	if !dynamicBoardTickMu.TryLock() {
		return DynamicBoardTickReport{Skipped: true, SkipReason: "上一轮调度仍在执行"}, nil
	}
	defer dynamicBoardTickMu.Unlock()

	clk := resolve.OfflineSystemClock()
	return runDynamicBoardTickWithSnapshotFields(ctx, clk, nil, nil, func(c context.Context, forceRefresh bool, fields []string) screenerUniverse {
		return loadScreenerUniverseWithDepsAndFields(c, screener.ScanClock(c), forceRefresh, defaultScreenerUniverseDeps(), fields)
	}, nil)
}

func runDynamicBoardTickWithDeps(
	ctx context.Context,
	clock resolve.Clock,
	boardsOverride []ScreenSpec,
	boardFilter func(ScreenSpec) bool,
	loadUniverse func(ctx context.Context, forceRefresh bool) screenerUniverse,
	panelOverride *screener.Panel,
) (DynamicBoardTickReport, error) {
	var loadWithFields func(context.Context, bool, []string) screenerUniverse
	if loadUniverse != nil {
		loadWithFields = func(ctx context.Context, refresh bool, _ []string) screenerUniverse {
			return loadUniverse(ctx, refresh)
		}
	}
	return runDynamicBoardTickWithSnapshotFields(ctx, clock, boardsOverride, boardFilter, loadWithFields, panelOverride)
}

func runDynamicBoardTickWithSnapshotFields(
	ctx context.Context,
	clock resolve.Clock,
	boardsOverride []ScreenSpec,
	boardFilter func(ScreenSpec) bool,
	loadUniverse func(ctx context.Context, forceRefresh bool, fields []string) screenerUniverse,
	panelOverride *screener.Panel,
) (DynamicBoardTickReport, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if clock.Calendar == nil || clock.Now == nil {
		clock = resolve.OfflineSystemClock()
	}
	loc := clock.Location
	if loc == nil {
		loc = market.TradingLocation
	}
	nowStr := clock.Now().In(loc).Format(time.DateTime)
	phase := clock.PhaseAt(market.TDXDailyFinalizeAfter)
	report := DynamicBoardTickReport{
		At:    nowStr,
		Phase: phase,
	}

	type stateSnap struct {
		settledDate  string
		settledHash  string
		baselineHash string
		lastTarget   string
		lastStatus   string
	}
	var boards []ScreenSpec
	snaps := map[string]stateSnap{}

	// 一次性在单锁内读取板块列表与当前已定稿快照，随后立即放锁执行外部取数与求值
	dynamicBoardsMu.Lock()
	doc, err := loadDynamicBoardsDocLocked()
	if err != nil {
		dynamicBoardsMu.Unlock()
		return report, err
	}
	if boardsOverride != nil {
		boards = cloneScreenSpecs(boardsOverride)
	} else {
		boards = cloneScreenSpecs(doc.Boards)
	}
	for id, st := range doc.States {
		if st != nil {
			snaps[id] = stateSnap{
				settledDate:  st.LastSettledDate,
				settledHash:  st.SettledSpecHash,
				baselineHash: st.BaselineSpecHash,
				lastTarget:   st.LastTargetDate,
				lastStatus:   st.LastDataStatus,
			}
		}
	}
	dynamicBoardsMu.Unlock()

	if boardFilter != nil {
		filtered := make([]ScreenSpec, 0, len(boards))
		for _, b := range boards {
			if boardFilter(b) {
				filtered = append(filtered, b)
			}
		}
		boards = filtered
	}
	if len(boards) == 0 {
		report.Skipped = true
		report.SkipReason = "无已保存动态板块"
		return report, nil
	}

	targetDate, calErr := clock.LatestDay()
	if calErr != nil || targetDate == "" {
		report.Skipped = true
		report.SkipReason = "交易日历不可用"
		return report, nil
	}
	report.TargetDate = targetDate

	var eligible []ScreenSpec
	settledRun := false
	forceUniverseRefresh := false

	switch phase {
	case resolve.PhaseAuction:
		report.Skipped = true
		report.SkipReason = "集合竞价暂停调度"
		return report, nil
	case resolve.PhaseContinuous:
		for _, b := range boards {
			spec := normalizeScreenSpec(b)
			if spec.Mode == "close" {
				continue
			}
			eligible = append(eligible, spec)
		}
		if len(eligible) == 0 {
			report.Skipped = true
			report.SkipReason = "盘中无可调度动态板块"
			return report, nil
		}
	default:
		// 午休、盘前、非交易日、收盘待定稿及盘后已定稿阶段：
		// 按 (targetDate, specHash) 判定是否已完成定稿；盘后规则修改或首轮缺数未定稿均允许同日补算。
		var needSettle []ScreenSpec
		for _, b := range boards {
			spec := normalizeScreenSpec(b)
			hash := computeScreenSpecHash(spec)
			snap := snaps[spec.ID]
			if snap.settledDate != targetDate || snap.settledHash != hash || snap.baselineHash != hash {
				needSettle = append(needSettle, spec)
				// 同日此前已经尝试过但因缺数/陈旧未能完成定稿：本轮补算强制刷新行情与四池
				if snap.lastTarget == targetDate && snap.lastStatus != "" && snap.lastStatus != contract.StatusOK {
					forceUniverseRefresh = true
				}
			}
		}
		if len(needSettle) == 0 {
			report.Skipped = true
			report.SkipReason = "非盘中时段且目标日已完成定稿"
			return report, nil
		}

		hasTargetTDX := false
		if panelOverride != nil && panelOverride.Coverage.HasTargetTDX && panelOverride.Coverage.TargetDate == targetDate {
			hasTargetTDX = true
		} else {
			if rows, err := sources.TDXDay(resolve.WithOffline(ctx), targetDate, true); err == nil && len(rows) > 0 {
				hasTargetTDX = true
			}
		}
		if !hasTargetTDX {
			if phase == resolve.PhaseClosed && !resolve.Offline(ctx) && sources.Writable() {
				sources.BackfillTDXDays([]string{targetDate})
			}
			report.Skipped = true
			if phase == resolve.PhaseLunch {
				report.SkipReason = "午间休市暂停调度"
			} else {
				report.SkipReason = "等待目标日盘后包到齐"
			}
			return report, nil
		}

		settledRun = true
		eligible = needSettle
	}

	report.Settled = settledRun

	var u screenerUniverse
	if loadUniverse != nil {
		var fields []string
		for _, spec := range eligible {
			if plan, err := compileScreen(spec); err == nil {
				fields = plan.appendSnapshotFields(fields)
			}
		}
		loadCtx := ctx
		if !resolve.Offline(loadCtx) {
			loadCtx = resolve.WithFresh(loadCtx)
		}
		u = loadUniverse(loadCtx, forceUniverseRefresh, fields)
	}

	sharedPanel := panelOverride
	if sharedPanel == nil {
		if needDays := maxExprDaysAcrossSpecs(eligible); needDays > 0 {
			sharedPanel = loadPanelAndEnqueueBackfill(ctx, clock, targetDate, needDays)
		} else if settledRun {
			sharedPanel = screener.LoadSettledDay(ctx, targetDate)
		}
	}

	type boardEvalPair struct {
		spec     ScreenSpec
		specHash string
		eval     screenEvaluation
	}
	evals := make([]boardEvalPair, 0, len(eligible))
	for _, spec := range eligible {
		scopeFilter, scopeWarning := buildScopeFilter(ctx, spec.Scope)
		eval := evaluateScreenFull(ctx, clock, spec, u, scopeFilter, scopeWarning, false, sharedPanel)
		evals = append(evals, boardEvalPair{
			spec:     spec,
			specHash: computeScreenSpecHash(spec),
			eval:     eval,
		})
	}

	// 单锁单文件原子提交（copy-on-write）：
	// 在 dynamicBoardsMu 锁内核对最新板块配置、演算 nextDoc.States、单次原子重命名落盘并切换内存，
	// 与 SaveDynamicBoard / DeleteDynamicBoard 严格互斥且不存在双文件半提交窗口。
	dynamicBoardsMu.Lock()
	curDoc, err := loadDynamicBoardsDocLocked()
	if err != nil {
		dynamicBoardsMu.Unlock()
		return DynamicBoardTickReport{}, err
	}
	var liveBoards []ScreenSpec
	if boardsOverride != nil {
		liveBoards = boardsOverride
	} else {
		liveBoards = curDoc.Boards
	}
	liveHashByID := make(map[string]string, len(liveBoards))
	for _, b := range liveBoards {
		nb := normalizeScreenSpec(b)
		liveHashByID[nb.ID] = computeScreenSpecHash(nb)
	}

	nextDoc := cloneDynamicBoardsDoc(curDoc)
	committedAny := false
	for _, pair := range evals {
		spec := pair.spec
		liveHash, stillExists := liveHashByID[spec.ID]
		if !stillExists || liveHash != pair.specHash {
			continue
		}
		committedAny = true
		eval := pair.eval
		st := nextDoc.States[spec.ID]
		if st == nil {
			st = &DynamicBoardState{
				BoardID: spec.ID,
				Members: map[string]DynamicBoardMember{},
			}
			nextDoc.States[spec.ID] = st
		}
		evs, applied := applyBoardEvaluation(st, spec, eval, nowStr, settledRun)
		enters, exits := 0, 0
		for _, ev := range evs {
			switch ev.Kind {
			case DynamicBoardEventEnter:
				enters++
			case DynamicBoardEventExit:
				exits++
			}
		}
		report.Events = append(report.Events, evs...)
		report.Boards = append(report.Boards, DynamicBoardTickBoardReport{
			BoardID:        spec.ID,
			BoardName:      spec.Name,
			DataStatus:     eval.result.DataStatus,
			ConfirmedCount: len(st.Members),
			EnterCount:     enters,
			ExitCount:      exits,
			UnknownCount:   eval.result.UnknownCount,
			Applied:        applied,
			Settled:        isBoardSettledFor(st, targetDate, pair.specHash),
			Error:          eval.result.Error,
		})
		enabledRules := len(screener.EffectiveRuleTree(spec).ActiveRules())
		report.Summaries = append(report.Summaries, DynamicBoardSummary{
			ID:                spec.ID,
			Name:              spec.Name,
			Description:       spec.Description,
			MatchedCount:      eval.result.MatchedCount,
			EvaluableCount:    eval.result.EvaluableCount,
			UnknownCount:      eval.result.UnknownCount,
			DataStatus:        eval.result.DataStatus,
			TargetDate:        eval.result.TargetDate,
			QuoteDate:         eval.result.QuoteDate,
			PendingSettlement: eval.result.PendingSettlement,
			Stale:             eval.result.Stale,
			ArchiveDays:       eval.result.ArchiveDays,
			ArchiveMissing:    eval.result.ArchiveMissing,
			AvgChangePct:      eval.result.Summary.AvgChangePct,
			UpCount:           eval.result.Summary.UpCount,
			DownCount:         eval.result.Summary.DownCount,
			LimitUpCount:      eval.result.Summary.LimitUpCount,
			TotalAmount:       eval.result.Summary.TotalAmount,
			LeaderCode:        eval.result.Summary.LeaderCode,
			LeaderName:        eval.result.Summary.LeaderName,
			LeaderChangePct:   eval.result.Summary.LeaderChangePct,
			RuleCount:         enabledRules,
			BuiltIn:           spec.BuiltIn,
			AsOf:              eval.result.AsOf,
			Provider:          eval.result.Provider,
			Error:             eval.result.Error,
		})
	}
	if !committedAny {
		dynamicBoardsMu.Unlock()
		report.Skipped = true
		report.SkipReason = "目标板块已变更或删除"
		return report, nil
	}
	if hook := onBeforeDynamicBoardWrite; hook != nil {
		hook()
	}
	if writeErr := commitDynamicBoardsDocLocked(nextDoc); writeErr != nil {
		dynamicBoardsMu.Unlock()
		return DynamicBoardTickReport{}, writeErr
	}
	dynamicBoardsMu.Unlock()

	// 落盘且内存切换成功后才推送前端事件（测试/无 Wails ctx 自动静默跳过）
	if len(report.Boards) > 0 && hasAnyAppliedOrStatus(report.Boards) {
		EmitEvent(ctx, DynamicBoardUpdateEvent, report)
	}
	return report, nil
}

func hasAnyAppliedOrStatus(boards []DynamicBoardTickBoardReport) bool {
	for _, b := range boards {
		if b.Applied || b.DataStatus != contract.StatusOK {
			return true
		}
	}
	return false
}

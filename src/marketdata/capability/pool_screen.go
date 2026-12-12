package capability

// 池子命名筛选（R-WB-205/206，规格《涨停池字段与命名筛选》FR-04~07）。
//
// 唯一清单在 contracts/pool_presets.json：名字、批次、口径文本、依赖字段与可用过滤字段；
// 本文件是它唯一的实现。前端筛选栏与侧栏工具 wb_screen_pool 都经 Go 的 ScreenPool 入口，
// 不各写一份筛选条件（人机同源）。
//
// 口径：
//   - 首批 6 个预设只用今日快照的四池与连板天梯；第二批 3 个用按交易日落盘的历史池子明细。
//   - 昨日/近期按交易日历取，不靠 AddDate 猜；日历不可用直接 unavailable。
//   - 缺数据用 unavailable；允许保留已证实命中的跨日筛选用 partial。真的 0 家才是 empty。
//   - 过滤只做客观量价与池子字段的阈值/等值组合，不生成吸筹/派发等主观打分。

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/pools"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ScreenPreset 一条命名筛选的元数据，字段与 contracts/pool_presets.json 一一对应。
type ScreenPreset struct {
	Name    string   `json:"name"`
	Batch   int      `json:"batch"`
	Source  string   `json:"source"`
	Rule    string   `json:"rule"`
	Depends []string `json:"depends"`
}

// ScreenField 显式过滤可用的字段；unit 为空表示文本/时刻，不带单位。
type ScreenField struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
	Unit string `json:"unit"`
}

// PoolScreenPresets 一份完整清单：预设、可过滤字段、运算符与题材分组规则。
type PoolScreenPresets struct {
	Presets       []ScreenPreset `json:"presets"`
	Fields        []ScreenField  `json:"fields"`
	Ops           []string       `json:"ops"`
	ThemeSplit    []string       `json:"theme_split"`
	ThemeFallback string         `json:"theme_fallback"`
}

// screenPresets 与 contracts/pool_presets.json 的 presets 逐项一致（pool_screen_test.go 守）。
var screenPresets = []ScreenPreset{
	{Name: "昨日涨停", Batch: 1, Source: "yzt", Rule: "前一交易日收盘封住涨停：今日快照 yzt[] 的全部行", Depends: []string{"今日快照 yzt[]"}},
	{Name: "昨日首板", Batch: 1, Source: "yzt", Rule: "昨日涨停且 prev_board == 1", Depends: []string{"今日快照 yzt[]"}},
	{Name: "昨日连板", Batch: 1, Source: "yzt", Rule: "昨日涨停且 prev_board >= 2", Depends: []string{"今日快照 yzt[]"}},
	{Name: "昨日断板", Batch: 1, Source: "yzt", Rule: "昨日涨停、今日 price < limit_price（与晋级率同口径：price >= limit_price 才算晋级）", Depends: []string{"今日快照 yzt[]"}},
	{Name: "今日炸板", Batch: 1, Source: "zb", Rule: "今日炸板池 zb[] 的全部行", Depends: []string{"今日快照 zb[]"}},
	{Name: "最近多板", Batch: 1, Source: "ladder", Rule: "近 5 个交易日任一天出现在连板（boards >= 2）名单；按出现过的最高板与最近日期标注依据", Depends: []string{"GetLadderHistory(5)"}},
	{Name: "昨日炸板", Batch: 2, Source: "history_zb", Rule: "前一交易日炸板池明细（本地历史按交易日一份，保留 30 个交易日）", Depends: []string{"池子历史"}},
	{Name: "昨日烂板", Batch: 2, Source: "history_zt", Rule: "前一交易日收盘封住、seal_breaks > 0、首封到末封的持续交易时长超过 600 秒（跨午休时段不计）", Depends: []string{"池子历史"}},
	{Name: "近期炸板", Batch: 2, Source: "history", Rule: "近 3 个交易日出现在炸板池、且这 3 个交易日都没有出现在涨停池", Depends: []string{"池子历史"}},
}

// screenFields 与 contracts/pool_presets.json 的 filter_fields 逐项一致（pool_screen_test.go 守）。
var screenFields = []ScreenField{
	{Name: "price", Kind: "number", Unit: "元"},
	{Name: "change_pct", Kind: "number", Unit: "百分数（3.5 表示 3.5%）"},
	{Name: "amount", Kind: "number", Unit: "元"},
	{Name: "float_mv", Kind: "number", Unit: "元"},
	{Name: "turnover", Kind: "number", Unit: "百分数（3.5 表示 3.5%）"},
	{Name: "amplitude", Kind: "number", Unit: "百分数（3.5 表示 3.5%）"},
	{Name: "suc_rate", Kind: "number", Unit: "百分数（3.5 表示 3.5%）"},
	{Name: "seal_fund", Kind: "number", Unit: "元"},
	{Name: "limit_price", Kind: "number", Unit: "元"},
	{Name: "board_count", Kind: "number", Unit: "天"},
	{Name: "prev_board", Kind: "number", Unit: "天"},
	{Name: "days", Kind: "number", Unit: "天"},
	{Name: "boards", Kind: "number", Unit: "天"},
	{Name: "seal_breaks", Kind: "number", Unit: "次"},
	{Name: "first_seal", Kind: "time", Unit: ""},
	{Name: "last_seal", Kind: "time", Unit: ""},
	{Name: "industry", Kind: "text", Unit: ""},
	{Name: "reason", Kind: "text", Unit: ""},
	{Name: "board_type", Kind: "text", Unit: ""},
}

var screenOps = []string{">=", "<=", ">", "<", "==", "!=", "in"}

// 题材分组分隔符统一复用 backend/market.PrimaryThemeSplitters（不再多处维护分裂规则）。
var (
	screenThemeSplit    = market.PrimaryThemeSplitters
	screenThemeFallback = ""
)

// PoolScreenPresetList 返回筛选清单（前端筛选栏与工具描述共用）。
func PoolScreenPresetList() PoolScreenPresets {
	return PoolScreenPresets{
		Presets:       append([]ScreenPreset(nil), screenPresets...),
		Fields:        append([]ScreenField(nil), screenFields...),
		Ops:           append([]string(nil), screenOps...),
		ThemeSplit:    append([]string(nil), screenThemeSplit...),
		ThemeFallback: screenThemeFallback,
	}
}

func screenPresetByName(name string) (ScreenPreset, bool) {
	name = strings.TrimSpace(name)
	for _, p := range screenPresets {
		if p.Name == name {
			return p, true
		}
	}
	return ScreenPreset{}, false
}

func screenFieldByName(name string) (ScreenField, bool) {
	name = strings.TrimSpace(name)
	for _, f := range screenFields {
		if f.Name == name {
			return f, true
		}
	}
	return ScreenField{}, false
}

func screenOpKnown(op string) bool {
	for _, item := range screenOps {
		if item == op {
			return true
		}
	}
	return false
}

// ScreenFilter 一条显式结构化过滤条件；Value 由 JSON 解出（数字是 float64，文本是 string，in 是 []any）。
type ScreenFilter struct {
	Field string `json:"field"`
	Op    string `json:"op"`
	Value any    `json:"value"`
}

// ScreenQuery 一次筛选请求：preset 给命名预设，filters 给显式条件（可同时给，filters 在预设结果上再收紧）。
type ScreenQuery struct {
	Preset  string         `json:"preset"`
	Pool    string         `json:"pool"`
	Filters []ScreenFilter `json:"filters"`
	Date    string         `json:"date"`
}

// ScreenRow 命中一行：字段与 market.PoolStock 同形（前端直接复用行换算），why 写命中依据。
type ScreenRow struct {
	Code       string         `json:"code"`
	Name       string         `json:"name"`
	Price      *float64       `json:"price,omitempty"`
	ChangePct  *float64       `json:"change_pct,omitempty"`
	Amount     *float64       `json:"amount,omitempty"`
	FloatMV    *float64       `json:"float_mv,omitempty"`
	Turnover   *float64       `json:"turnover,omitempty"`
	BoardCount *int           `json:"board_count,omitempty"`
	PrevBoard  *int           `json:"prev_board,omitempty"`
	Days       *int           `json:"days,omitempty"`
	Boards     *int           `json:"boards,omitempty"`
	FirstSeal  string         `json:"first_seal,omitempty"`
	LastSeal   string         `json:"last_seal,omitempty"`
	SealFund   *float64       `json:"seal_fund,omitempty"`
	SealBreaks *int           `json:"seal_breaks,omitempty"`
	LimitPrice *float64       `json:"limit_price,omitempty"`
	Amplitude  *float64       `json:"amplitude,omitempty"`
	Industry   string         `json:"industry,omitempty"`
	Reason     string         `json:"reason,omitempty"`
	BoardType  string         `json:"board_type,omitempty"`
	SucRate    *float64       `json:"suc_rate,omitempty"`
	Why        map[string]any `json:"why,omitempty"`
}

type ScreenInput struct {
	Date      string `json:"date"`
	Layer     string `json:"layer,omitempty"`
	Provider  string `json:"provider,omitempty"`
	FetchedAt string `json:"fetched_at,omitempty"`
}

// ScreenResult 一次筛选的结果。Status 为 ok/empty/partial/unavailable。
// Total 是筛选前的池子基数（不是全市场家数），Rows 只含命中行。
type ScreenResult struct {
	Name      string            `json:"name"`
	Date      string            `json:"date"`  // 数据日期 YYYYMMDD
	AsOf      string            `json:"as_of"` // C01 写法 YYYY-MM-DD（池日期只有日）
	Status    string            `json:"status"`
	Rows      []ScreenRow       `json:"rows"`
	Total     int               `json:"total"`
	Filters   string            `json:"filters"`
	FetchedAt string            `json:"fetched_at"`
	Layer     string            `json:"layer,omitempty"`
	Provider  string            `json:"provider,omitempty"`
	Inputs    []ScreenInput     `json:"inputs,omitempty"`
	Reason    string            `json:"reason,omitempty"`
	Errors    map[string]string `json:"errors,omitempty"`
}

// 取数深口：单测替换快照与天梯，不碰网络。
var (
	poolScreenSnapshot = func(date string) market.PoolSnapshot { return pools.Snapshot(context.Background(), date) }
	poolScreenLadder   = screenLadderForSessions
)

const (
	// screenLadderDays 最近多板看几个交易日（规格 FR-05：近 5 个交易日）。
	screenLadderDays = 5
	// screenRecentDays 近期炸板看几个交易日。
	screenRecentDays = 3
)

// ScreenPool 筛选入口：唯一实现，前端命令 pool.screen 与侧栏 wb_screen_pool 都调它。
func ScreenPool(q ScreenQuery) ScreenResult {
	now := resolve.SystemClock().Now().In(market.TradingLocation)
	session, err := screenSessionDate(q.Date, now)
	res := ScreenResult{
		Name:   strings.TrimSpace(q.Preset),
		Status: statusOKName,
		Rows:   []ScreenRow{},
	}
	if err != nil {
		return screenUnavailable(res, "基准交易日取不到："+err.Error())
	}

	preset, hasPreset := screenPresetByName(q.Preset)
	if !hasPreset && strings.TrimSpace(q.Preset) != "" {
		return screenUnavailable(res, "清单里没有这个预设："+strings.TrimSpace(q.Preset)+"；可选 "+screenPresetNames())
	}
	if !hasPreset && len(q.Filters) == 0 {
		return screenUnavailable(res, "要至少给出 preset 或 filters；预设可选 "+screenPresetNames())
	}
	for _, f := range q.Filters {
		if reason := validateScreenFilter(f); reason != "" {
			return screenUnavailable(res, reason)
		}
	}

	filterText := screenFilterText(q.Filters)
	if hasPreset {
		applied, ok := applyScreenPreset(preset, session, res)
		if !ok {
			return applied
		}
		res = applied
	} else {
		pool := strings.ToLower(strings.TrimSpace(q.Pool))
		if pool == "" {
			pool = "zt"
		}
		if pool != "zt" && pool != "zb" && pool != "dt" && pool != "yzt" {
			return screenUnavailable(res, "不支持的池："+q.Pool+"；可用 zt / zb / dt / yzt")
		}
		snap := poolScreenSnapshotForDate(session.Format("20060102"))
		if reason := snapshotPoolError(snap, strings.ToUpper(pool)); reason != "" {
			return screenUnavailable(res, reason)
		}
		rows := poolRowsOf(snap, pool)
		res.Name = "结构化过滤"
		res.addSnapshotInput(snap, strings.ToUpper(pool))
		res.Total = len(rows)
		res.Rows = rowsToScreenRows(rows, nil)
		res.Filters = "池=" + pool
	}

	if len(q.Filters) > 0 {
		filtered, reason := applyScreenFilters(res.Rows, q.Filters)
		if reason != "" {
			return screenUnavailable(res, reason)
		}
		res.Rows = filtered
		if res.Filters == "" {
			res.Filters = filterText
		} else {
			res.Filters = res.Filters + "；" + filterText
		}
	}

	if res.Status == statusOKName && len(res.Rows) == 0 {
		res.Status = statusEmptyName
	}
	if res.Status == statusOKName && strings.TrimSpace(res.Filters) == "" {
		res.Status = statusUnavailableName
		res.Reason = "没有可执行的条件"
	}
	return res
}

// applyScreenPreset 按预设取数并生成命中行；ok=false 时 presetResult 就是最终结果。
func applyScreenPreset(p ScreenPreset, session time.Time, base ScreenResult) (ScreenResult, bool) {
	switch p.Source {
	case "yzt":
		snap := poolScreenSnapshotForDate(session.Format("20060102"))
		if reason := snapshotPoolError(snap, "YZT"); reason != "" {
			return screenUnavailable(base, reason), false
		}
		base.addSnapshotInput(snap, "YZT")
		base.Total = len(snap.YZT)
		var rows []ScreenRow
		for _, s := range snap.YZT {
			var why map[string]any
			switch p.Name {
			case "昨日涨停":
				why = map[string]any{"prev_board": screenFieldInt(s.PrevBoard)}
			case "昨日首板":
				if s.PrevBoard == nil || *s.PrevBoard != 1 {
					continue
				}
				why = map[string]any{"prev_board": *s.PrevBoard}
			case "昨日连板":
				if s.PrevBoard == nil || *s.PrevBoard < 2 {
					continue
				}
				why = map[string]any{"prev_board": *s.PrevBoard}
			case "昨日断板":
				promoted, known := market.PoolStockPromotion(s)
				if !known || promoted || s.Price == nil {
					continue
				}
				why = map[string]any{"prev_board": screenFieldInt(s.PrevBoard), "price": *s.Price, "limit_price": screenFieldFloat(s.LimitPrice), "change_pct": screenFieldFloat(s.ChangePct)}
			}
			row := poolStockToScreenRow(s)
			row.Why = compactWhy(why)
			rows = append(rows, row)
		}
		sortScreenRows(rows, screenYztSort)
		base.Rows = rows
		base.Filters = "预设「" + p.Name + "」：" + p.Rule
		return base, true

	case "zb":
		snap := poolScreenSnapshotForDate(session.Format("20060102"))
		if reason := snapshotPoolError(snap, "ZB"); reason != "" {
			return screenUnavailable(base, reason), false
		}
		base.addSnapshotInput(snap, "ZB")
		base.Total = len(snap.ZB)
		rows := rowsToScreenRows(snap.ZB, nil)
		for i := range rows {
			rows[i].Why = compactWhy(map[string]any{"first_seal": rows[i].FirstSeal, "seal_breaks": rows[i].SealBreaks})
		}
		sortScreenRows(rows, func(a, b ScreenRow) bool { return a.FirstSeal < b.FirstSeal })
		base.Rows = rows
		base.Filters = "预设「" + p.Name + "」：" + p.Rule
		return base, true

	case "ladder":
		dates, dateErr := screenRecentSessions(session, screenLadderDays)
		sort.Strings(dates)
		hist := poolScreenLadder(session, dates)
		ladder := make(map[string]market.LadderDay, len(hist.Days))
		for _, day := range hist.Days {
			ladder[day.Date] = day
		}
		base.Errors = make(map[string]string)
		if dateErr != nil {
			base.Errors["trade_dates"] = dateErr.Error()
		} else if reason := hist.Errors["trade_dates"]; reason != "" {
			base.Errors["trade_dates"] = reason
		}
		for _, date := range dates {
			if day, ok := ladder[date]; ok {
				base.addInput(ScreenInput{Date: date, Layer: day.Layer, Provider: day.Provider, FetchedAt: day.FetchedAt})
			}
			if reason := hist.Errors[date]; reason != "" {
				base.Errors[date] = reason
			} else if _, ok := ladder[date]; !ok {
				base.Errors[date] = "涨停天梯未取到"
			}
		}
		if len(base.Inputs) == 0 {
			return screenUnavailable(base, "近 "+strconv.Itoa(screenLadderDays)+" 个交易日没有连板天梯数据"), false
		}
		if len(base.Errors) > 0 {
			base.Status = statusPartialName
			base.Reason = fmt.Sprintf("连板天梯取得 %d/%d 个交易日", len(base.Inputs), screenLadderDays)
		} else {
			base.Errors = nil
		}
		type hit struct {
			name     string
			maxBoard int
			dates    []string
		}
		byCode := map[string]*hit{}
		universe := map[string]bool{}
		for i := len(base.Inputs) - 1; i >= 0; i-- {
			day := ladder[base.Inputs[i].Date]
			for _, step := range day.Steps {
				for _, code := range step.Codes {
					universe[code] = true
					if step.Boards < 2 {
						continue
					}
					h := byCode[code]
					if h == nil {
						h = &hit{name: screenNameOfCode(day.Steps, code)}
						byCode[code] = h
					}
					if step.Boards > h.maxBoard {
						h.maxBoard = step.Boards
					}
					if len(h.dates) == 0 || h.dates[len(h.dates)-1] != day.Date {
						h.dates = append(h.dates, day.Date)
					}
				}
			}
		}
		rows := make([]ScreenRow, 0, len(byCode))
		for code, h := range byCode {
			dates := append([]string(nil), h.dates...)
			sort.Strings(dates) // 天梯来自最新在前，依据里的日期统一升序
			rows = append(rows, ScreenRow{Code: code, Name: h.name, Why: map[string]any{"max_boards": h.maxBoard, "hit_dates": dates}})
		}
		sortScreenRows(rows, screenLadderSort)
		base.Total = len(universe)
		base.Rows = rows
		base.Filters = "预设「" + p.Name + "」：" + p.Rule
		return base, true

	case "history_zb", "history_zt":
		prev, err := screenPrevSession(session)
		if err != nil {
			return screenUnavailable(base, "前一交易日取不到："+err.Error()), false
		}
		prevYMD := prev.Format("20060102")
		snap, ok, reason := poolHistorySnapshot(prevYMD)
		if !ok {
			return screenUnavailable(base, reason), false
		}
		if p.Source == "history_zb" {
			if reason := snapshotPoolError(snap, "ZB"); reason != "" {
				return screenUnavailable(base, reason), false
			}
			base.Total = len(snap.ZB)
			rows := rowsToScreenRows(snap.ZB, nil)
			for i := range rows {
				rows[i].Why = compactWhy(map[string]any{"date": prevYMD, "first_seal": rows[i].FirstSeal, "seal_breaks": rows[i].SealBreaks})
			}
			sortScreenRows(rows, func(a, b ScreenRow) bool { return a.FirstSeal < b.FirstSeal })
			base.Rows = rows
		} else {
			if reason := snapshotPoolError(snap, "ZT"); reason != "" {
				return screenUnavailable(base, reason), false
			}
			base.Total = len(snap.ZT)
			rows := make([]ScreenRow, 0)
			for _, s := range snap.ZT {
				if s.SealBreaks == nil || *s.SealBreaks <= 0 {
					continue
				}
				hold, ok := sealHoldSeconds(s.FirstSeal, s.LastSeal)
				if !ok || hold <= 600 {
					continue
				}
				row := poolStockToScreenRow(s)
				row.Why = map[string]any{"date": prevYMD, "first_seal": s.FirstSeal, "last_seal": s.LastSeal, "seal_breaks": *s.SealBreaks, "seal_seconds": hold}
				rows = append(rows, row)
			}
			sortScreenRows(rows, screenLadderSort)
			base.Rows = rows
		}
		base.addSnapshotInput(snap, strings.ToUpper(strings.TrimPrefix(p.Source, "history_")))
		base.Filters = "预设「" + p.Name + "」：" + p.Rule
		return base, true

	case "history":
		dates, err := screenRecentSessions(session, screenRecentDays)
		if err != nil {
			return screenUnavailable(base, "近 "+strconv.Itoa(screenRecentDays)+" 个交易日取不到："+err.Error()), false
		}
		zbHits := map[string][]string{}
		ztCodes := map[string]bool{}
		names := map[string]string{}
		total := 0
		for _, day := range dates {
			snap, ok, reason := poolHistorySnapshot(day)
			if !ok {
				return screenUnavailable(base, reason), false
			}
			if reason := snapshotPoolError(snap, "ZT"); reason != "" {
				return screenUnavailable(base, reason), false
			}
			if reason := snapshotPoolError(snap, "ZB"); reason != "" {
				return screenUnavailable(base, reason), false
			}
			base.addSnapshotInput(snap, "ZT/ZB")
			total += len(snap.ZT)
			for _, s := range snap.ZT {
				ztCodes[s.Code] = true
			}
			for _, s := range snap.ZB {
				names[s.Code] = s.Name
				zbHits[s.Code] = append(zbHits[s.Code], day)
			}
		}
		rows := make([]ScreenRow, 0, len(zbHits))
		for code, hitDates := range zbHits {
			if ztCodes[code] {
				continue
			}
			rows = append(rows, ScreenRow{Code: code, Name: names[code], Why: map[string]any{"hit_dates": hitDates}})
		}
		sortScreenRows(rows, screenDateSort)
		base.Total = total
		base.Rows = rows
		base.Filters = "预设「" + p.Name + "」：" + p.Rule
		return base, true
	}
	return screenUnavailable(base, "预设没有实现："+p.Name), false
}

// poolScreenSnapshotForDate 统一经 pools.Snapshot（四池数据集负责定稿与历史，不再另存一份本地历史）。
func poolScreenSnapshotForDate(ymd string) market.PoolSnapshot {
	return screenPoolSnapshotOnDate(ymd, poolScreenSnapshot(ymd))
}

func screenPoolSnapshotOnDate(ymd string, snap market.PoolSnapshot) market.PoolSnapshot {
	if ymd == "" || market.PoolDate(snap.Date) == ymd {
		return snap
	}
	reason := snap.Errors["date"]
	if reason == "" {
		if snap.Date == "" {
			reason = "来源未确认请求交易日 " + ymd
		} else {
			reason = "池子日期 " + snap.Date + " 与请求交易日 " + ymd + " 不一致"
		}
	}
	for _, kind := range market.PoolKinds {
		if msg := snap.Errors[kind]; msg != "" {
			reason += "；" + PoolNameCN(kind) + "：" + msg
		}
	}
	return market.PoolSnapshot{RequestedDate: ymd, Errors: map[string]string{"date": reason}}
}

// poolHistorySnapshot 供第二批预设使用，取不到时保留原因。
func poolHistorySnapshot(ymd string) (market.PoolSnapshot, bool, string) {
	snap := poolScreenSnapshotForDate(ymd)
	if snap.Date == "" {
		return snap, false, "池子历史 " + ymd + " 取不到：" + snap.Errors["date"]
	}
	if snap.Errors["ZT"] != "" && snap.Errors["ZB"] != "" {
		return snap, false, "池子历史 " + ymd + " 取不到：" + snap.Errors["ZT"]
	}
	return snap, true, ""
}

func snapshotPoolError(snap market.PoolSnapshot, pool string) string {
	if err := snap.Errors["date"]; err != "" {
		return err
	}
	if err := snap.Errors[pool]; err != "" {
		return PoolNameCN(pool) + "未取到：" + err
	}
	return ""
}

// PoolNameCN 池名中文（报错与回执用）。实现在 market，四池数据集与选股器共用。
func PoolNameCN(pool string) string { return market.PoolNameCN(pool) }

func poolRowsOf(snap market.PoolSnapshot, pool string) []market.PoolStock {
	switch pool {
	case "zb":
		return snap.ZB
	case "dt":
		return snap.DT
	case "yzt":
		return snap.YZT
	}
	return snap.ZT
}

func rowsToScreenRows(rows []market.PoolStock, why map[string]any) []ScreenRow {
	out := make([]ScreenRow, 0, len(rows))
	for _, s := range rows {
		row := poolStockToScreenRow(s)
		if why != nil {
			row.Why = why
		}
		out = append(out, row)
	}
	return out
}

func poolStockToScreenRow(s market.PoolStock) ScreenRow {
	return ScreenRow{
		Code: s.Code, Name: s.Name, Price: s.Price, ChangePct: s.ChangePct,
		Amount: s.Amount, FloatMV: s.FloatMV, Turnover: s.Turnover,
		BoardCount: s.BoardCount, PrevBoard: s.PrevBoard, Days: s.Days, Boards: s.Boards,
		FirstSeal: s.FirstSeal, LastSeal: s.LastSeal, SealFund: s.SealFund,
		SealBreaks: s.SealBreaks, LimitPrice: s.LimitPrice, Amplitude: s.Amplitude,
		Industry: s.Industry, Reason: s.Reason, BoardType: s.BoardType, SucRate: s.SucRate,
	}
}

func compactWhy(why map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range why {
		if v != nil {
			out[k] = v
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func screenNameOfCode(steps []market.LadderStep, code string) string {
	for _, step := range steps {
		for i, c := range step.Codes {
			if c == code && i < len(step.Names) {
				return step.Names[i]
			}
		}
	}
	return ""
}

func screenSessionDate(date string, now time.Time) (time.Time, error) {
	raw := strings.TrimSpace(date)
	if raw == "" {
		day, _, err := market.SessionDate(now)
		return day, err
	}
	clean := strings.ReplaceAll(strings.ReplaceAll(raw, "-", ""), "/", "")
	if len(clean) != 8 {
		return time.Time{}, fmt.Errorf("日期要写 YYYY-MM-DD 或 YYYYMMDD：%s", raw)
	}
	at, err := time.ParseInLocation("20060102", clean, market.TradingLocation)
	if err != nil {
		return time.Time{}, fmt.Errorf("日期解析失败：%s", raw)
	}
	if at.After(now) {
		return time.Time{}, fmt.Errorf("日期 %s 晚于当前交易日", raw)
	}
	verdict := market.TradingDayAt(at)
	if !verdict.Known || !verdict.IsTrading {
		return time.Time{}, fmt.Errorf("%s：%s", raw, verdict.Reason)
	}
	return at, nil
}

func screenPrevSession(at time.Time) (time.Time, error) {
	day, _, err := market.PrevTradingDay(at)
	return day, err
}

// screenRecentSessions 以 session 为终点，返回最近 n 个交易日（升序）。
func screenRecentSessions(session time.Time, n int) ([]string, error) {
	dates := []string{session.Format("20060102")}
	day := session
	for len(dates) < n {
		prev, err := screenPrevSession(day)
		if err != nil {
			return dates, err
		}
		dates = append(dates, prev.Format("20060102"))
		day = prev
	}
	for i, j := 0, len(dates)-1; i < j; i, j = i+1, j-1 {
		dates[i], dates[j] = dates[j], dates[i]
	}
	return dates, nil
}

// sealHoldSeconds 首封到末封的持续交易秒数，跨午休时段不计；时间缺失返回 ok=false。
// 午休区间取 trading_calendar.go 的连续竞价两段之间的空档，不在本文件写钟点。
func sealHoldSeconds(first, last string) (int, bool) {
	a, ok1 := screenClockSeconds(first)
	b, ok2 := screenClockSeconds(last)
	if !ok1 || !ok2 || b < a {
		return 0, false
	}
	total := b - a
	if spans := market.TradingSessionSpans(); len(spans) >= 2 && spans[1][0] > spans[0][1] {
		overlap := minInt(b, spans[1][0]) - maxInt(a, spans[0][1])
		if overlap > 0 {
			total -= overlap
		}
	}
	return total, true
}

func screenClockSeconds(v string) (int, bool) {
	parts := strings.Split(strings.TrimSpace(v), ":")
	if len(parts) < 2 {
		return 0, false
	}
	h, err1 := strconv.Atoi(parts[0])
	m, err2 := strconv.Atoi(parts[1])
	s := 0
	if len(parts) >= 3 {
		var err3 error
		s, err3 = strconv.Atoi(parts[2])
		if err3 != nil {
			return 0, false
		}
	}
	if err1 != nil || err2 != nil || h < 0 || h > 23 || m < 0 || m > 59 || s < 0 || s > 59 {
		return 0, false
	}
	return h*3600 + m*60 + s, true
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// —— 显式过滤 ——

func screenFilterText(filters []ScreenFilter) string {
	if len(filters) == 0 {
		return ""
	}
	parts := make([]string, 0, len(filters))
	for _, f := range filters {
		parts = append(parts, f.Field+" "+f.Op+" "+screenValueText(f.Value))
	}
	return "条件：" + strings.Join(parts, " 且 ")
}

func screenValueText(v any) string {
	if arr, ok := v.([]any); ok {
		items := make([]string, 0, len(arr))
		for _, item := range arr {
			items = append(items, fmt.Sprint(item))
		}
		return "[" + strings.Join(items, ", ") + "]"
	}
	return fmt.Sprint(v)
}

// validateScreenFilter 在取数前把字段、运算符与取值形状校验完，避免空结果时漏报非法条件。
func validateScreenFilter(f ScreenFilter) string {
	field, ok := screenFieldByName(f.Field)
	if !ok {
		return "不能按这个字段过滤：" + f.Field + "；可用字段 " + screenFieldNames()
	}
	if !screenOpKnown(f.Op) {
		return "不支持的运算符：" + f.Op + "；可用 " + strings.Join(screenOps, " ")
	}
	switch field.Kind {
	case "number":
		if f.Op == "in" {
			if _, ok := asFloatList(f.Value); !ok {
				return "in 的取值要是数字数组：" + field.Name
			}
			return ""
		}
		if _, ok := asFloat(f.Value); !ok {
			return field.Name + " 的取值要是数字：" + fmt.Sprint(f.Value)
		}
	case "time":
		if _, ok := f.Value.(string); !ok {
			return field.Name + " 的取值要是 HH:MM:SS 文本"
		}
		if f.Op == "in" {
			return "时刻字段不支持运算符：in"
		}
	default:
		if f.Op != "==" && f.Op != "!=" && f.Op != "in" {
			return "文本字段只支持 == / != / in：" + f.Op
		}
		if f.Op == "in" {
			if _, ok := f.Value.([]any); !ok {
				return "in 的取值要是文本数组：" + field.Name
			}
		} else if _, ok := f.Value.(string); !ok {
			return field.Name + " 的取值要是文本"
		}
	}
	return ""
}

// applyScreenFilters 逐行应用条件；有非法值返回原因（整次 unavailable，不静默忽略）。
func applyScreenFilters(rows []ScreenRow, filters []ScreenFilter) ([]ScreenRow, string) {
	out := make([]ScreenRow, 0, len(rows))
	for _, row := range rows {
		hit := true
		why := map[string]any{}
		for _, f := range filters {
			field, _ := screenFieldByName(f.Field)
			ok, reason := screenMatch(row, field, f)
			if reason != "" {
				return nil, reason
			}
			if !ok {
				hit = false
				break
			}
			why[f.Field] = screenFieldValue(row, f.Field)
		}
		if hit {
			copied := row
			copied.Why = mergeWhy(row.Why, why)
			out = append(out, copied)
		}
	}
	return out, ""
}

func mergeWhy(a, b map[string]any) map[string]any {
	if len(b) == 0 {
		return a
	}
	out := map[string]any{}
	for k, v := range a {
		out[k] = v
	}
	for k, v := range b {
		out[k] = v
	}
	return out
}

// screenFieldValue 取一行里的字段值；指针字段解引用，取不到返回 nil（不写 0）。
func screenFieldValue(row ScreenRow, field string) any {
	switch field {
	case "price":
		return screenFieldFloat(row.Price)
	case "change_pct":
		return screenFieldFloat(row.ChangePct)
	case "amount":
		return screenFieldFloat(row.Amount)
	case "float_mv":
		return screenFieldFloat(row.FloatMV)
	case "turnover":
		return screenFieldFloat(row.Turnover)
	case "amplitude":
		return screenFieldFloat(row.Amplitude)
	case "suc_rate":
		return screenFieldFloat(row.SucRate)
	case "seal_fund":
		return screenFieldFloat(row.SealFund)
	case "limit_price":
		return screenFieldFloat(row.LimitPrice)
	case "board_count":
		return screenFieldInt(row.BoardCount)
	case "prev_board":
		return screenFieldInt(row.PrevBoard)
	case "days":
		return screenFieldInt(row.Days)
	case "boards":
		return screenFieldInt(row.Boards)
	case "seal_breaks":
		return screenFieldInt(row.SealBreaks)
	case "first_seal":
		return row.FirstSeal
	case "last_seal":
		return row.LastSeal
	case "industry":
		return row.Industry
	case "reason":
		return row.Reason
	case "board_type":
		return row.BoardType
	}
	return nil
}

func screenFieldFloat(v *float64) any {
	if v == nil {
		return nil
	}
	return *v
}

func screenFieldInt(v *int) any {
	if v == nil {
		return nil
	}
	return *v
}

func screenMatch(row ScreenRow, field ScreenField, f ScreenFilter) (bool, string) {
	value := screenFieldValue(row, field.Name)
	if value == nil {
		return false, ""
	}
	switch field.Kind {
	case "number":
		got, ok := asFloat(value)
		if !ok {
			return false, ""
		}
		if f.Op == "in" {
			want, ok := asFloatList(f.Value)
			if !ok {
				return false, "in 的取值要是数字数组：" + field.Name
			}
			for _, w := range want {
				if got == w {
					return true, ""
				}
			}
			return false, ""
		}
		want, ok := asFloat(f.Value)
		if !ok {
			return false, field.Name + " 的取值要是数字：" + fmt.Sprint(f.Value)
		}
		return compareFloat(got, want, f.Op), ""
	case "time":
		want, ok := f.Value.(string)
		if !ok {
			return false, field.Name + " 的取值要是 HH:MM:SS 文本"
		}
		gotText := value.(string)
		switch f.Op {
		case "==":
			return gotText == want, ""
		case "!=":
			return gotText != want, ""
		case ">":
			return gotText > want, ""
		case "<":
			return gotText < want, ""
		case ">=":
			return gotText >= want, ""
		case "<=":
			return gotText <= want, ""
		}
		return false, "时刻字段不支持运算符：" + f.Op
	default:
		gotText, _ := value.(string)
		if f.Op == "in" {
			list, ok := f.Value.([]any)
			if !ok {
				return false, "in 的取值要是文本数组：" + field.Name
			}
			for _, item := range list {
				if fmt.Sprint(item) == gotText {
					return true, ""
				}
			}
			return false, ""
		}
		want, ok := f.Value.(string)
		if !ok {
			return false, field.Name + " 的取值要是文本"
		}
		switch f.Op {
		case "==":
			return gotText == want, ""
		case "!=":
			return gotText != want, ""
		}
		return false, "文本字段只支持 == / != / in：" + f.Op
	}
}

func compareFloat(got, want float64, op string) bool {
	switch op {
	case ">=":
		return got >= want
	case "<=":
		return got <= want
	case ">":
		return got > want
	case "<":
		return got < want
	case "==":
		return got == want
	case "!=":
		return got != want
	}
	return false
}

func asFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	}
	return 0, false
}

func asFloatList(v any) ([]float64, bool) {
	arr, ok := v.([]any)
	if !ok {
		return nil, false
	}
	out := make([]float64, 0, len(arr))
	for _, item := range arr {
		f, ok := asFloat(item)
		if !ok {
			return nil, false
		}
		out = append(out, f)
	}
	return out, true
}

// —— 排序 ——

func sortScreenRows(rows []ScreenRow, less func(a, b ScreenRow) bool) {
	sort.SliceStable(rows, func(i, j int) bool {
		if less(rows[i], rows[j]) {
			return true
		}
		if less(rows[j], rows[i]) {
			return false
		}
		return rows[i].Code < rows[j].Code
	})
}

func screenYztSort(a, b ScreenRow) bool {
	ab, bb := intOrZero(a.PrevBoard), intOrZero(b.PrevBoard)
	if ab != bb {
		return ab > bb
	}
	return a.FirstSeal < b.FirstSeal
}

func screenLadderSort(a, b ScreenRow) bool {
	ab, bb := screenBoardRank(a), screenBoardRank(b)
	if ab != bb {
		return ab > bb
	}
	return a.FirstSeal < b.FirstSeal
}

// screenBoardRank 行里的连板高度：池子行用 board_count；天梯来的行只有 why.max_boards。
func screenBoardRank(r ScreenRow) int {
	if r.BoardCount != nil {
		return *r.BoardCount
	}
	switch v := r.Why["max_boards"].(type) {
	case int:
		return v
	case float64:
		return int(v)
	}
	return 0
}

func screenDateSort(a, b ScreenRow) bool {
	return screenLastHit(a.Why) > screenLastHit(b.Why)
}

func screenLastHit(why map[string]any) string {
	switch v := why["hit_dates"].(type) {
	case []string:
		if len(v) > 0 {
			return v[len(v)-1]
		}
	case []any:
		if len(v) > 0 {
			return fmt.Sprint(v[len(v)-1])
		}
	}
	return ""
}

func intOrZero(v *int) int {
	if v == nil {
		return 0
	}
	return *v
}

// —— 小工具 ——

const (
	statusOKName          = "ok"
	statusEmptyName       = "empty"
	statusPartialName     = "partial"
	statusUnavailableName = "unavailable"
)

func screenUnavailable(res ScreenResult, reason string) ScreenResult {
	res.Status = statusUnavailableName
	res.Reason = reason
	res.Rows = []ScreenRow{}
	res.Date, res.AsOf, res.Layer, res.Provider, res.FetchedAt = "", "", "", "", ""
	res.Inputs = nil
	return res
}

func screenPresetNames() string {
	names := make([]string, 0, len(screenPresets))
	for _, p := range screenPresets {
		names = append(names, p.Name)
	}
	return strings.Join(names, " / ")
}

func screenFieldNames() string {
	names := make([]string, 0, len(screenFields))
	for _, f := range screenFields {
		names = append(names, f.Name)
	}
	return strings.Join(names, " / ")
}

func (res *ScreenResult) addSnapshotInput(snap market.PoolSnapshot, pool string) {
	provider := snap.Provider
	switch {
	case (provider == pools.SourceTHSTDX || provider == pools.SourceTHSLive) && pool != "YZT":
		provider = pools.SourceTHS
	case pool != "ZT" && provider == market.ProviderBoth:
		provider = market.ProviderEastmoney
	}
	res.addInput(ScreenInput{Date: market.PoolDate(snap.Date), Layer: snap.Layer, Provider: provider, FetchedAt: snap.FetchedAt})
}

func (res *ScreenResult) addInput(in ScreenInput) {
	if in.Date == "" {
		return
	}
	if at, ok := contract.NormalizeAsOf(in.FetchedAt, "", ""); !ok || len(at) != len(contract.AsOfDateTimeLayout) {
		in.FetchedAt = ""
	} else {
		in.FetchedAt = at
	}
	if len(res.Inputs) == 0 {
		res.Layer, res.Provider, res.FetchedAt = in.Layer, in.Provider, in.FetchedAt
	} else {
		if res.Layer != in.Layer {
			res.Layer = ""
		}
		if res.Provider != in.Provider {
			res.Provider = ""
		}
		if res.FetchedAt != in.FetchedAt {
			res.FetchedAt = ""
		}
	}
	res.Inputs = append(res.Inputs, in)
	if in.Date > res.Date {
		res.Date, res.AsOf = in.Date, displayDate(in.Date)
	}
}

func screenLadderForSessions(session time.Time, dates []string) LadderHistory {
	if len(dates) == screenLadderDays && session.Format("20060102") == resolve.SystemClock().Now().In(market.TradingLocation).Format("20060102") {
		return GetLadderHistory(len(dates))
	}
	hist := LadderHistory{Errors: make(map[string]string)}
	for _, day := range dates {
		snap := poolScreenSnapshotForDate(day)
		if reason := snapshotPoolError(snap, "ZT"); reason != "" {
			hist.Errors[day] = reason
			continue
		}
		provider := snap.Provider
		switch provider {
		case pools.SourceTHSTDX, pools.SourceTHSLive:
			provider = pools.SourceTHS
		case market.ProviderBoth:
			provider = market.ProviderEastmoney
		}
		hist.Days = append(hist.Days, market.LadderDay{
			Date: day, Total: len(snap.ZT), Steps: market.PoolLadder(snap.ZT),
			Layer: snap.Layer, Provider: provider, FetchedAt: snap.FetchedAt,
		})
	}
	return hist
}

// displayDate 把 YYYYMMDD 写成 C01 的 YYYY-MM-DD；认不出就原样。
func displayDate(ymd string) string {
	if len(ymd) == 8 && !strings.Contains(ymd, "-") {
		return ymd[:4] + "-" + ymd[4:6] + "-" + ymd[6:8]
	}
	if len(ymd) >= 10 {
		return ymd[:10]
	}
	return ymd
}

// LadderHistory 近 N 个交易日的连板天梯，最新在前（面板里最新在左）。
type LadderHistory struct {
	Days      []market.LadderDay    `json:"days"`
	Summary   *market.LadderSummary `json:"summary,omitempty"`
	FetchedAt string                `json:"fetched_at"`
	Errors    map[string]string     `json:"errors,omitempty"`
}

// GetLadderHistory 已定稿日读定稿库，盘中今日与缺失日按解析器在线取。
func GetLadderHistory(days int) LadderHistory {
	if days <= 0 || days > 15 {
		days = 10
	}
	clock := resolve.SystemClock()
	got, errs := pools.LadderDays(context.Background(), days)
	hist := LadderHistory{
		Days:      got,
		Summary:   market.SummarizeLadderDays(got),
		FetchedAt: clock.Now().In(clock.Location).Format("15:04:05"),
		Errors:    errs,
	}
	if len(hist.Days) == 0 && len(hist.Errors) == 0 {
		hist.Errors = map[string]string{"ZT": "近 " + strconv.Itoa(days) + " 个交易日没有涨停数据"}
	}
	if len(hist.Errors) == 0 {
		hist.Errors = nil
	}
	return hist
}

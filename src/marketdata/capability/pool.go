package capability

import (
	"context"
	"strings"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/pools"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
)

// poolSnapshotFn 与桌面共用四池解析器和定稿库。
var poolSnapshotFn = pools.Snapshot

type PoolInput struct {
	Date   string `json:"date,omitempty" jsonschema:"Trading day YYYY-MM-DD or YYYYMMDD; defaults to the latest trading day"`
	View   string `json:"view,omitempty" jsonschema:"summary (counts only), full (raw members, default), structure (processed seal/first-seal/yzt-outcome/cross-day-transitions/top-themes), by_theme (grouped by theme), theme_series (daily theme and industry rotation), ladder (multi-day 10d ladder matrix), paths (batch QFQ objective 5/10/20/60d returns, drawdowns and 5d bar sequence), or screen (desktop cross-day pool presets)"`
	Pool   string `json:"pool,omitempty" jsonschema:"In full or paths view, restrict to zt, zb, dt or yzt"`
	Code   string `json:"code,omitempty" jsonschema:"In full view, restrict member details to this A-share code; counts and groups still describe the archive"`
	Days   int    `json:"days,omitempty" jsonschema:"Trading days for ladder or theme_series (default 10, range 1 to 15)"`
	Limit  int    `json:"limit,omitempty" jsonschema:"Max rows returned in paths view (default 30, max 80)"`
	Preset string `json:"preset,omitempty" jsonschema:"Preset name for screen view (leave empty to list available presets)"`
}

type poolCurrent struct {
	Date      string              `json:"date"`
	ZT        []market.PoolStock  `json:"zt"`
	ZB        []market.PoolStock  `json:"zb"`
	DT        []market.PoolStock  `json:"dt"`
	YZT       []market.PoolStock  `json:"yzt"`
	Counts    map[string]any      `json:"counts"`
	Ladder    []market.LadderStep `json:"ladder"`
	Promotion []poolPromotion     `json:"promotion"`
	Selection *poolSelection      `json:"selection,omitempty"`
}

type poolSelection struct {
	View          string                       `json:"view"`
	Pool          *string                      `json:"pool"`
	Code          *string                      `json:"code"`
	StatsScope    string                       `json:"stats_scope"`
	MemberDetails map[string]poolMemberDetails `json:"member_details"`
}

type poolMemberDetails struct {
	Status       string `json:"status"`
	ReturnedRows *int   `json:"returned_rows"`
}

type poolPromotion struct {
	PrevBoard int      `json:"prev_board"`
	Total     int      `json:"total"`
	Promoted  *int     `json:"promoted"`
	Rate      *float64 `json:"rate"`
	AvgChange float64  `json:"avg_change"`
	RedRate   float64  `json:"red_rate"`
}

func PoolSnapshot(ctx context.Context, in PoolInput) (packet Packet) {
	defer func() {
		if packet.Data == nil {
			return
		}
		evidence, _ := packet.Data.Evidence.(map[string]any)
		if evidence == nil {
			evidence = map[string]any{}
		}
		evidence["scope"] = "沪深非 ST，不含北交所"
		packet.Data.Evidence = evidence
	}()
	requested := strings.TrimSpace(in.Date)
	view := strings.ToLower(strings.TrimSpace(in.View))
	pool := strings.ToLower(strings.TrimSpace(in.Pool))
	rawCode := strings.TrimSpace(in.Code)
	code, validCode := contract.NormalizeCode(rawCode)
	day := normYMD10(market.PoolDate(normYMD10(requested)))
	p := Packet{
		Layer: "frozen", Projection: "pool_snapshot", Params: map[string]any{"date": text(requested)}, Status: "unavailable",
		Errors: map[string]string{}, Note: text("已定稿交易日读定稿库，其余按来源能力在线取；采集时点见 fetched_at。四池口径默认覆盖沪深非 ST（北交所 30cm 涨停以 stock_screener 或 board_members 为准）。"),
	}
	if requested != "" && day == "" {
		p.Errors["date"] = "交易日无效"
		return p
	}
	if view != "" {
		p.Params["view"] = view
	}
	if pool != "" {
		p.Params["pool"] = pool
	}
	if rawCode != "" {
		p.Params["code"] = rawCode
		if validCode {
			p.Params["code"] = code
		}
	}
	switch {
	case view != "" && view != "full" && view != "summary" && view != "structure" && view != "by_theme" && view != "theme_series" && view != "ladder" && view != "paths" && view != "screen":
		p.Errors["view"] = "view 须为 summary、full、structure、by_theme、theme_series、ladder、paths 或 screen"
	case pool != "" && pool != "zt" && pool != "zb" && pool != "dt" && pool != "yzt":
		p.Errors["pool"] = "pool 须为 zt、zb、dt 或 yzt"
	case rawCode != "" && !validCode:
		p.Errors["code"] = "证券代码无效"
	case view == "summary" && (pool != "" || code != ""):
		p.Errors["view"] = "pool 和 code 用于 full 或 paths 视图的成员明细"
	}
	if len(p.Errors) != 0 {
		p.Note = text("未取数，选择参数无效。")
		return p
	}
	if view == "ladder" {
		return poolLadderPacket(ctx, day, in.Days)
	}
	if view == "screen" {
		return poolScreenPacket(in.Preset)
	}
	if view == "theme_series" {
		return poolThemeSeriesPacket(ctx, p, day, in.Days)
	}
	snap := poolSnapshotFn(ctx, day)
	if day == "" {
		day = snap.Date
	}
	p.Params["date"] = normalizedTime(day, "")
	p.FetchedAt = normalizedTime(snap.FetchedAt, "")
	p.Provider = text(snap.Provider)
	if snap.Layer != "" {
		p.Layer = snap.Layer
	}
	for key, reason := range snap.Errors {
		if key == "date" {
			continue
		}
		p.Errors[key] = reason
	}
	switch snap.Status {
	case contract.StatusUnavailable:
		p.Errors["source"] = firstText(snap.Errors["date"], snap.Note, "四池来源均不可用")
		return p
	case contract.StatusEmpty:
		// 「确实没有」（非交易日 / 尚未开盘）：五态契约要求 empty 带 data，四池均为空数组。
		p.Status, p.Note = "empty", text(firstText(snap.Note, "该日没有四池数据（非交易日或尚未开盘）"))
		none := []market.PoolStock{}
		p.Data = &Result{CurrentState: poolCurrent{Date: *normalizedTime(day, ""), ZT: none, ZB: none, DT: none, YZT: none,
			Counts: map[string]any{}, Ladder: []market.LadderStep{}, Promotion: []poolPromotion{}},
			Evidence: map[string]any{}, Gaps: []string{}}
		return p
	}
	p.AsOf = normalizedTime(snap.Date, "")
	current := poolCurrent{Date: *p.AsOf, ZT: snap.ZT, ZB: snap.ZB, DT: snap.DT, YZT: snap.YZT}
	gaps := []string{}
	evidence := map[string]any{}
	for _, part := range []struct {
		key  string
		rows []market.PoolStock
	}{
		{"ZT", snap.ZT}, {"ZB", snap.ZB}, {"DT", snap.DT}, {"YZT", snap.YZT},
	} {
		status := "ok"
		var count *int
		if part.rows == nil {
			status = "unavailable"
			gaps = append(gaps, part.key+" 池归档不可用")
		} else {
			n := len(part.rows)
			count = &n
			if n == 0 {
				status = "empty"
			}
		}
		evidence[part.key] = map[string]any{
			"status": status, "provider": poolBaseProvider(snap.Provider, part.key), "as_of": p.AsOf, "fetched_at": p.FetchedAt, "rows": count,
		}
	}
	thsStatus := "not_archived"
	switch {
	case p.Errors["THS"] != "":
		thsStatus = "unavailable"
		gaps = append(gaps, "同花顺涨停原因归档不可用")
	case snap.Provider == market.ProviderBoth || snap.Provider == pools.SourceTHS ||
		snap.Provider == pools.SourceTHSTDX || snap.Provider == pools.SourceTHSLive || snap.Provider == pools.SourceQuotesLive:
		thsStatus = "ok"
	case len(snap.ZT) > 0:
		gaps = append(gaps, "归档未包含同花顺涨停原因")
	}
	thsEvidence := map[string]any{"status": thsStatus}
	if thsStatus == "ok" {
		thsEvidence["as_of"], thsEvidence["fetched_at"] = p.AsOf, p.FetchedAt
	}
	evidence["THS"] = thsEvidence
	current.Counts, current.Ladder, current.Promotion = poolDerived(snap, &gaps)
	p.Units = map[string]string{
		"price": contract.UnitYuan, "amount": contract.UnitYuan, "float_mv": contract.UnitYuan,
		"seal_fund": contract.UnitYuan, "limit_price": contract.UnitYuan,
		"seal_fund_wan": "万元", "amount_yi": "亿元",
		"seal_mv_ratio_pct": contract.UnitPercent, "seal_amount_ratio": contract.UnitTimes,
		"amt_ratio_1d": contract.UnitTimes, "vol_ratio_20d": contract.UnitTimes, "cys13_pct": contract.UnitPercent,
		"change_pct": contract.UnitPercent, "turnover": contract.UnitPercent, "amplitude": contract.UnitPercent, "suc_rate": contract.UnitPercent,
		"seal_rate": contract.UnitPercent, "break_rate": contract.UnitPercent, "y_rate": contract.UnitPercent,
		"y_avg_change": contract.UnitPercent, "y_red_rate": contract.UnitPercent, "rate": contract.UnitPercent,
		"avg_change": contract.UnitPercent, "red_rate": contract.UnitPercent, "days": contract.UnitDay, "seal_breaks": contract.UnitCall,
		"ladder[].boards": "连续涨停板数（板）", "zt[].boards": "区间内累计涨停次数（板）",
	}
	for _, field := range []string{"zt", "zb", "dt", "yzt", "lian_ban", "count", "total", "promoted", "rows"} {
		p.Units[field] = contract.UnitHouse
	}
	for _, field := range []string{"boards", "prev_board", "board_count", "max_board"} {
		p.Units[field] = contract.UnitCall
	}
	p.Status = "ok"
	switch {
	case snap.Status == contract.StatusStale:
		p.Status = "stale"
		var staleParts []string
		for _, iss := range snap.Issues {
			if d := strings.TrimSpace(iss.Detail); d != "" {
				staleParts = append(staleParts, d)
			}
		}
		if len(staleParts) > 0 {
			gaps = append(gaps, strings.Join(staleParts, "；"))
		} else if note := strings.TrimSpace(snap.Note); note != "" {
			gaps = append(gaps, note)
		}
	case len(p.Errors) > 0 || len(gaps) > 0 || snap.Status == contract.StatusPartial:
		p.Status = "partial"
	case len(snap.ZT)+len(snap.ZB)+len(snap.DT)+len(snap.YZT) == 0:
		p.Status = "empty"
	}
	switch view {
	case "structure":
		p.Data = poolStructureResult(ctx, snap, current, evidence, gaps)
		if p.Status == contract.StatusOK && len(p.Data.Gaps) > len(gaps) {
			p.Status = contract.StatusPartial
		}
		return p
	case "by_theme":
		p.Data = poolByThemeResult(snap, current, evidence, gaps)
		return p
	case "paths":
		p.Data = poolPathsResult(ctx, snap, pool, in.Limit, evidence, gaps)
		if p.Status == contract.StatusOK && len(p.Data.Gaps) > len(gaps) {
			p.Status = contract.StatusPartial
		}
		return p
	}
	if view == "summary" || pool != "" || code != "" {
		current.selectMembers(view, pool, code)
		p.Units["returned_rows"] = contract.UnitHouse
	}
	p.Data = &Result{CurrentState: current, Process: nil, Evidence: evidence, Gaps: gaps}
	return p
}

func (p *poolCurrent) selectMembers(view, pool, code string) {
	if view == "" {
		view = "full"
	}
	p.Selection = &poolSelection{
		View: view, Pool: text(pool), Code: text(code), StatsScope: "whole_archive",
		MemberDetails: map[string]poolMemberDetails{},
	}
	for _, part := range []struct {
		key  string
		rows *[]market.PoolStock
	}{
		{"zt", &p.ZT}, {"zb", &p.ZB}, {"dt", &p.DT}, {"yzt", &p.YZT},
	} {
		detail := poolMemberDetails{}
		switch {
		case view == "summary" || (pool != "" && pool != part.key):
			detail.Status = "not_requested"
			*part.rows = nil
		case *part.rows == nil:
			detail.Status = "unavailable"
		default:
			if code != "" {
				selected := []market.PoolStock{}
				for _, row := range *part.rows {
					if normalized, ok := contract.NormalizeCode(row.Code); ok && normalized == code {
						selected = append(selected, row)
					}
				}
				*part.rows = selected
			}
			n := len(*part.rows)
			detail.Status, detail.ReturnedRows = "ok", &n
			if n == 0 {
				detail.Status = "empty"
			}
		}
		p.Selection.MemberDetails[part.key] = detail
	}
	// The group statistics still describe the complete archive. Individual group members
	// can be requested through the full member details.
	delete(p.Counts, "max_names")
	for i := range p.Ladder {
		p.Ladder[i].Names, p.Ladder[i].Codes = nil, nil
	}
}

func poolDerived(snap market.PoolSnapshot, gaps *[]string) (map[string]any, []market.LadderStep, []poolPromotion) {
	c := snap.Counts
	counts := map[string]any{
		"zt": nil, "zb": nil, "dt": nil, "yzt": nil, "lian_ban": nil, "seal_rate": nil, "break_rate": nil,
		"max_board": nil, "max_names": nil, "y_rate": nil, "y_avg_change": nil, "y_red_rate": nil,
	}
	for _, part := range []struct {
		key   string
		rows  []market.PoolStock
		count int
	}{{"zt", snap.ZT, c.ZT}, {"zb", snap.ZB, c.ZB}, {"dt", snap.DT, c.DT}, {"yzt", snap.YZT, c.YZT}} {
		if part.rows != nil {
			counts[part.key] = part.count
		}
	}
	if snap.ZT != nil && snap.ZB != nil && c.ZT+c.ZB > 0 {
		counts["seal_rate"], counts["break_rate"] = c.SealRate, c.BreakRate
	}

	var ladder []market.LadderStep
	if snap.ZT != nil {
		boardComplete := true
		for _, row := range snap.ZT {
			if row.BoardCount == nil || *row.BoardCount <= 0 {
				boardComplete = false
				break
			}
		}
		ladder = snap.Ladder
		if ladder == nil && boardComplete {
			ladder = []market.LadderStep{}
		}
		if boardComplete {
			counts["lian_ban"], counts["max_board"] = c.LianBan, c.MaxBoard
			counts["max_names"] = c.MaxNames
			if c.MaxNames == nil {
				counts["max_names"] = []string{}
			}
		} else {
			*gaps = append(*gaps, "部分涨停股缺少连板数，天梯仅列已知成员")
		}
	}

	var promotion []poolPromotion
	if snap.YZT != nil {
		promotion = make([]poolPromotion, 0, len(snap.Promotion))
		incompleteGroups := map[int]bool{}
		hasChanges, missingChanges, missingPromotion, missingBoards := false, false, false, false
		for _, row := range snap.YZT {
			if row.ChangePct == nil {
				missingChanges = true
				continue
			}
			hasChanges = true
			missingBoard := row.PrevBoard == nil || *row.PrevBoard <= 0
			missingBoards = missingBoards || missingBoard
			if _, known := market.PoolStockPromotion(row); !known {
				missingPromotion = true
				if !missingBoard {
					incompleteGroups[*row.PrevBoard] = true
				}
			}
		}
		if hasChanges {
			counts["y_avg_change"], counts["y_red_rate"] = c.YAvgChange, c.YRedRate
			if !missingPromotion {
				counts["y_rate"] = c.YRate
			}
		}
		for _, row := range snap.Promotion {
			if row.PrevBoard <= 0 {
				continue
			}
			p := poolPromotion{PrevBoard: row.PrevBoard, Total: row.Total, AvgChange: row.AvgChange, RedRate: row.RedRate}
			if !incompleteGroups[row.PrevBoard] {
				p.Promoted, p.Rate = &row.Promoted, &row.Rate
			}
			promotion = append(promotion, p)
		}
		if missingChanges || missingPromotion || missingBoards {
			*gaps = append(*gaps, "部分昨涨停成员缺少涨幅、昨连板数或晋级证据，统计仅限有相应证据的成员")
			if len(promotion) == 0 {
				promotion = nil
			}
		}
	}
	return counts, ladder, promotion
}

// poolBaseProvider 返回名单及行情使用的来源，独立于补充原因字段。
func poolBaseProvider(provider, pool string) string {
	if (provider == pools.SourceTHSTDX || provider == pools.SourceTHSLive) && pool != "YZT" {
		return pools.SourceTHS
	}
	if provider == market.ProviderBoth || provider == "" {
		return market.ProviderEastmoney
	}
	return provider
}

func firstText(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

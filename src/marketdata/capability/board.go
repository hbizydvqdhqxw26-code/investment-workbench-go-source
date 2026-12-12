package capability

import (
	"context"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/board"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

type BoardRankInput struct {
	HistoryDB string   `json:"-"`
	View      string   `json:"view,omitempty" jsonschema:"rank (default) or flow_lines (desktop intraday capital flow leaders and laggards)"`
	Type      string   `json:"type,omitempty" jsonschema:"Board classification: industry (default) or concept"`
	Sort      string   `json:"sort,omitempty" jsonschema:"Sort by change (change percentage, default) or main (source-reported main net inflow)"`
	Asc       bool     `json:"asc,omitempty" jsonschema:"Use ascending order; defaults to descending"`
	Limit     int      `json:"limit,omitempty" jsonschema:"Maximum rows to return; default and maximum 100"`
	Query     string   `json:"query,omitempty" jsonschema:"Optional case-insensitive substring filter on board name or BK code across the full catalog"`
	Codes     []string `json:"codes,omitempty" jsonschema:"Optional Eastmoney BK codes to look up across the full catalog, e.g. BK0578, BK1184"`
}

type BoardMembersInput struct {
	HistoryDB string `json:"-"`
	Code      string `json:"code" jsonschema:"Eastmoney board code, for example BK0475; obtain codes from board_rank"`
	View      string `json:"view,omitempty" jsonschema:"full (default) for every fetched member with quote fields; summary for distribution and coverage, or context for compact desktop board context"`
}

func BoardRank(ctx context.Context, in BoardRankInput) Packet {
	if strings.TrimSpace(in.Query) != "" || len(in.Codes) > 0 {
		return readBoardRankFiltered(in, func(kind, sortBy string, asc bool) (market.BoardRankResult, bool) {
			return board.ReadRankCatalog(ctx, kind, sortBy, asc)
		})
	}
	return readBoardRank(in, func(kind, sortBy string, asc bool, limit int) market.BoardRankResult {
		return board.ReadRank(ctx, kind, sortBy, asc, limit)
	})
}

func readBoardRankFiltered(in BoardRankInput, fetch func(string, string, bool) (market.BoardRankResult, bool)) Packet {
	kind := strings.ToLower(strings.TrimSpace(in.Type))
	if kind == "" {
		kind = "industry"
	}
	view := strings.ToLower(strings.TrimSpace(in.View))
	sortBy := strings.ToLower(strings.TrimSpace(in.Sort))
	if sortBy == "" {
		sortBy = "change"
	}
	limit := in.Limit
	if limit == 0 || limit > market.BoardRankPageSize {
		limit = market.BoardRankPageSize
	}
	query := strings.TrimSpace(in.Query)
	queryLower := strings.ToLower(query)

	codeSet := map[string]bool{}
	normCodes := make([]string, 0, len(in.Codes))
	p := Packet{
		Layer: resolve.LayerLive, Projection: "board_rank", Status: contract.StatusUnavailable, Errors: map[string]string{},
		Params: map[string]any{"type": kind, "sort": sortBy, "asc": in.Asc, "limit": limit, "query": query},
		Note:   text("在全量板块目录上按名称/代码过滤并返回真实全量排名 rank。未命中或退化为首批 100 条时详见 evidence.scope 与 gaps。"),
	}
	switch {
	case view != "" && view != "rank":
		p.Errors["view"] = "query/codes 过滤仅支持 view=rank"
	case kind != "industry" && kind != "concept":
		p.Errors["type"] = "type 须为 industry 或 concept"
	case sortBy != "change" && sortBy != "main":
		p.Errors["sort"] = "sort 须为 change 或 main"
	case limit < 0:
		p.Errors["limit"] = "limit 须为正整数，省略时取 100"
	}
	for _, raw := range in.Codes {
		for _, part := range strings.Split(raw, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			code, valid := contract.NormalizeBoardCode(part)
			if !valid {
				p.Errors["codes"] = fmt.Sprintf("无效东财板块代码 %q（格式如 BK0578）", part)
				break
			}
			if !codeSet[code] {
				codeSet[code] = true
				normCodes = append(normCodes, code)
			}
		}
	}
	if len(normCodes) > 0 {
		p.Params["codes"] = normCodes
	}
	for param, detail := range p.Errors {
		p.Issues = append(p.Issues, contract.Issue{Code: "invalid_" + param, Severity: contract.SeverityError, Detail: detail})
	}
	if len(p.Issues) > 0 {
		return p
	}

	result, fullCatalog := fetch(kind, sortBy, in.Asc)
	p.Provider = text(result.Provider)
	p.FetchedAt = boardFetchTime(result.FetchedAt)
	if result.AsOfFromRows {
		p.AsOf = normalizedTime(result.AsOf, "")
	}
	if result.Layer == resolve.LayerFrozen {
		p.Layer = resolve.LayerFrozen
	}
	p.Issues, p.Tried = result.Issues, result.Tried
	if result.Error != "" {
		p.Errors["rank"] = result.Error
	}
	switch result.Status {
	case contract.StatusOK, contract.StatusEmpty, contract.StatusPartial, contract.StatusStale:
		p.Status = result.Status
	case contract.StatusUnavailable:
		return p
	default:
		p.Errors["status"] = "排行未返回有效解析状态"
		return p
	}

	matched := make([]market.BoardRankRow, 0, min(len(result.Rows), limit))
	for i, row := range result.Rows {
		row.Rank = i + 1
		if len(codeSet) > 0 && !codeSet[strings.ToUpper(strings.TrimSpace(row.Code))] {
			continue
		}
		if queryLower != "" && !strings.Contains(strings.ToLower(row.Name), queryLower) && !strings.Contains(strings.ToLower(row.Code), queryLower) {
			continue
		}
		if code, ok := contract.NormalizeCode(row.LeaderCode); ok {
			row.LeaderCode = code
		} else {
			row.LeaderCode = ""
		}
		matched = append(matched, row)
	}
	rows := matched
	if len(rows) > limit {
		rows = rows[:limit]
	}

	gaps := []string{}
	scope := "full_catalog_filtered"
	if !fullCatalog {
		scope = "ranked_first_page_filtered"
		gaps = append(gaps, fmt.Sprintf("全量资金目录暂不可用，本次仅在首批 %d 条排行中检索，未命中不代表该板块不存在。", len(result.Rows)))
		if p.Status == contract.StatusOK {
			p.Status = contract.StatusPartial
		}
	}
	if len(rows) == 0 && p.Status == contract.StatusOK {
		p.Status = contract.StatusEmpty
	}
	var total *int
	if result.Total > 0 || p.Status == contract.StatusOK || p.Status == contract.StatusEmpty {
		total = &result.Total
	}
	p.Units = map[string]string{
		"source_total": contract.UnitItem, "matched": contract.UnitItem, "returned": contract.UnitItem, "limit": contract.UnitItem,
		"change_pct": contract.UnitPercent, "main_pct": contract.UnitPercent, "leader_pct": contract.UnitPercent,
		"up_count": contract.UnitHouse, "down_count": contract.UnitHouse, "main_net": contract.UnitYuan,
		"super_large_net": contract.UnitYuan, "large_net": contract.UnitYuan, "medium_net": contract.UnitYuan, "small_net": contract.UnitYuan,
	}
	p.Data = &Result{
		CurrentState: map[string]any{"rows": rows},
		Evidence: map[string]any{
			"scope": scope, "full_catalog": fullCatalog, "searched_rows": len(result.Rows),
			"source_total": total, "matched": len(matched), "returned": len(rows), "limit": limit,
			"truncated": len(matched) > len(rows), "as_of_from_rows": p.AsOf != nil,
		},
		Gaps: gaps,
	}
	return p
}

func readBoardRank(in BoardRankInput, fetch func(string, string, bool, int) market.BoardRankResult) Packet {
	kind := strings.ToLower(strings.TrimSpace(in.Type))
	if kind == "" {
		kind = "industry"
	}
	view := strings.ToLower(strings.TrimSpace(in.View))
	if view == "flow_lines" {
		p := Packet{Layer: resolve.LayerLive, Projection: "board_rank", Status: contract.StatusUnavailable,
			Params: map[string]any{"type": kind, "view": view, "limit": in.Limit}, Errors: map[string]string{},
			Note: text("与桌面板块资金线同源，流入与流出分别排名。")}
		switch {
		case kind != "industry" && kind != "concept":
			p.Errors["type"] = "type 须为 industry 或 concept"
		case in.Limit < 0:
			p.Errors["limit"] = "limit 须为正整数"
		default:
			return applyDesktopBoardView(p, readFlowLinesView(in.HistoryDB, kind, in.Limit))
		}
		return p
	}
	sortBy := strings.ToLower(strings.TrimSpace(in.Sort))
	if sortBy == "" {
		sortBy = "change"
	}
	limit := in.Limit
	if limit == 0 || limit > market.BoardRankPageSize {
		limit = market.BoardRankPageSize
	}

	p := Packet{
		Layer: resolve.LayerLive, Projection: "board_rank", Status: contract.StatusUnavailable, Errors: map[string]string{},
		Params: map[string]any{"type": kind, "sort": sortBy, "asc": in.Asc, "limit": limit},
		Note:   text("最新板块排行首批。板块可能跨层级、成分有重叠。未出现在该批的板块仍可能存在。price 为板块指数点位，as_of 为来源所给排行行情时点。up_count 加 down_count 不能作为成分总数；查询成分分布请调用 board_members。"),
	}
	switch {
	case view != "" && view != "rank":
		p.Errors["view"] = "view 须为 rank 或 flow_lines"
	case kind != "industry" && kind != "concept":
		p.Errors["type"] = "type 须为 industry 或 concept"
	case sortBy != "change" && sortBy != "main":
		p.Errors["sort"] = "sort 须为 change 或 main"
	case limit < 0:
		p.Errors["limit"] = "limit 须为正整数，省略时取 100"
	}
	for param, detail := range p.Errors {
		p.Issues = append(p.Issues, contract.Issue{Code: "invalid_" + param, Severity: contract.SeverityError, Detail: detail})
	}
	if len(p.Issues) > 0 {
		return p
	}

	result := fetch(kind, sortBy, in.Asc, limit)
	p.Provider = text(result.Provider)
	p.FetchedAt = boardFetchTime(result.FetchedAt)
	if result.AsOfFromRows {
		p.AsOf = normalizedTime(result.AsOf, "")
	}
	if result.Layer == resolve.LayerFrozen {
		p.Layer = resolve.LayerFrozen
	}
	p.Issues, p.Tried = result.Issues, result.Tried
	if result.Error != "" {
		p.Errors["rank"] = result.Error
	}
	switch result.Status {
	case contract.StatusOK, contract.StatusEmpty, contract.StatusPartial, contract.StatusStale:
		p.Status = result.Status
	case contract.StatusUnavailable:
		return p
	default:
		p.Errors["status"] = "排行未返回有效解析状态"
		return p
	}

	n := len(result.Rows)
	gaps := []string{}
	if n != min(limit, result.Total) {
		gaps = append(gaps, "排行首批返回行数与源报总数不符。")
	}
	if n > 0 && p.AsOf == nil {
		gaps = append(gaps, "板块行情时点未知。")
	}
	if n > 0 && p.FetchedAt == nil {
		gaps = append(gaps, "采集时点未知。")
	}
	var total *int
	if result.Total > 0 || p.Status == contract.StatusOK || p.Status == contract.StatusEmpty {
		total = &result.Total
	}
	rows := make([]market.BoardRankRow, 0, n)
	for _, row := range result.Rows {
		if code, ok := contract.NormalizeCode(row.LeaderCode); ok {
			row.LeaderCode = code
		} else {
			row.LeaderCode = ""
		}
		rows = append(rows, row)
	}
	p.Units = map[string]string{
		"source_total": contract.UnitItem, "returned": contract.UnitItem, "limit": contract.UnitItem,
		"change_pct": contract.UnitPercent, "main_pct": contract.UnitPercent, "leader_pct": contract.UnitPercent,
		"up_count": contract.UnitHouse, "down_count": contract.UnitHouse, "main_net": contract.UnitYuan,
		"super_large_net": contract.UnitYuan, "large_net": contract.UnitYuan, "medium_net": contract.UnitYuan, "small_net": contract.UnitYuan,
	}
	p.Data = &Result{
		CurrentState: map[string]any{"rows": rows},
		Evidence: map[string]any{
			"scope": "ranked_first_page", "source_total": total, "returned": n, "limit": limit,
			"all_reported_rows_returned": (p.Status == contract.StatusOK || p.Status == contract.StatusEmpty) && n == result.Total,
			"as_of_from_rows":            p.AsOf != nil,
			"member_count_fields": map[string]string{
				"up_count":             "源报上涨成分数，缺字段表示未知",
				"down_count":           "源报下跌成分数，缺字段表示未知",
				"flat_count":           "未提供",
				"unknown_change_count": "未提供",
				"total_members":        "未提供；不可用涨跌家数合计推算",
			},
			"member_summary": map[string]any{
				"tool": "board_members", "code_from": "rows[].code",
				"args": map[string]string{"view": "summary"},
			},
		},
		Gaps: gaps,
	}
	return p
}

func BoardMembers(ctx context.Context, in BoardMembersInput) Packet {
	if strings.EqualFold(strings.TrimSpace(in.View), "context") && resolve.Offline(ctx) {
		return Packet{Layer: resolve.LayerLive, Projection: "board_members", Status: contract.StatusUnavailable,
			Params: map[string]any{"code": in.Code, "view": "context"}, Errors: map[string]string{"context": "桌面板块上下文需要在线读取"},
			Note: text("板块上下文需要在线读取行情、成分与锚点。")}
	}
	return readBoardMembersWithContext(ctx, in, func(code string) market.BKConstituentsFetch {
		return board.Constituents(ctx, code)
	})
}

func readBoardMembers(in BoardMembersInput, fetch func(string) market.BKConstituentsFetch) Packet {
	return readBoardMembersWithContext(context.Background(), in, fetch)
}

func readBoardMembersWithContext(ctx context.Context, in BoardMembersInput, fetch func(string) market.BKConstituentsFetch) Packet {
	code, valid := contract.NormalizeBoardCode(in.Code)
	view := strings.ToLower(strings.TrimSpace(in.View))
	if view == "" {
		view = "full"
	}
	p := Packet{
		Layer: "live", Projection: "board_members", Status: "unavailable", Errors: map[string]string{},
		Params: map[string]any{"code": code, "view": view},
		Note:   text("按东财板块代码读取最新成分及行情。汇总基于本次已取成员，涨跌平与中位数只使用有效涨幅。as_of 为源返回的最晚成分行情时点。"),
	}
	if resolve.Offline(ctx) {
		p.Layer = resolve.LayerFrozen
	}
	switch {
	case !valid:
		p.Errors["code"] = "需要东财板块代码，格式如 BK0475"
	case view != "full" && view != "summary" && view != "context":
		p.Errors["view"] = "view 须为 summary、full 或 context"
	}
	if len(p.Errors) > 0 {
		return p
	}

	if view == "context" {
		p.Note = text("与桌面板块上下文同源；成员先按涨停、再按涨幅排序，最多返回 15 只。")
		return applyDesktopBoardView(p, compactBoardContext(GetBoardContextWithOptions(ctx, code, "", in.HistoryDB, false)))
	}
	result := fetch(code)
	p.Provider = text(result.Provider)
	p.AsOf = normalizedTime(result.AsOf, "")
	p.FetchedAt = boardFetchTime(result.FetchedAt)
	maps.Copy(p.Errors, result.Errors)
	if result.State == market.BKConstituentsUnavailable {
		// An unavailable C06 packet has no data body. Keep any failed-page evidence in errors.
		for _, page := range result.FailedPages {
			key := fmt.Sprintf("page_%d", page)
			if p.Errors[key] == "" {
				p.Errors[key] = "成分股分页读取失败"
			}
		}
		if len(p.Errors) == 0 {
			p.Errors["members"] = "成分股来源不可用"
		}
		return p
	}

	switch result.State {
	case market.BKConstituentsOK, market.BKConstituentsEmpty, market.BKConstituentsPartial, contract.StatusStale:
		p.Status = result.State
	default:
		p.Errors["state"] = "成分股来源未返回有效抓取状态"
		return p
	}

	gaps := []string{}
	if day := result.Errors["membership_date"]; day != "" {
		gaps = append(gaps, "板块成员名单日期："+day)
	}
	if result.State == market.BKConstituentsPartial {
		gaps = append(gaps, "成分或行情未取齐，统计仅覆盖已取得的数据。")
	}
	if len(result.Rows) > 0 && p.AsOf == nil {
		p.Status = "partial"
		gaps = append(gaps, "成分股行情时点未知。")
	}
	if p.FetchedAt == nil {
		gaps = append(gaps, "采集时点未知。")
	}

	summary := memberDistribution{Fetched: len(result.Rows)}
	var rows []map[string]any
	if view == "full" {
		rows = make([]map[string]any, 0, summary.Fetched)
	}
	changes := make([]float64, 0, summary.Fetched)
	for _, member := range result.Rows {
		unknown := result.UnknownFields[member.Code]
		change := memberValue("change_pct", member.ChangePercent, unknown)
		if change == nil {
			summary.UnknownChange++
		} else {
			changes = append(changes, *change)
			switch {
			case *change > 0:
				summary.Up++
			case *change < 0:
				summary.Down++
			default:
				summary.Flat++
			}
		}
		if view == "full" {
			rows = append(rows, boardMemberRow(member, unknown, change))
		}
	}
	summary.KnownChange = len(changes)
	if summary.UnknownChange > 0 {
		gaps = append(gaps, "部分已取得成员的涨幅未知，未纳入涨跌平分布和中位数。")
	}
	if summary.KnownChange > 0 {
		slices.Sort(changes)
		n := len(changes)
		median := changes[n/2]
		if n%2 == 0 {
			median = changes[n/2-1]/2 + median/2
		}
		summary.MedianChangePct = &median
	}

	var total *int
	if result.Total > 0 || result.State == market.BKConstituentsEmpty {
		total = &result.Total
	}
	evidence := map[string]any{
		"scope": "fetched_members", "source_total": total, "fetch_state": result.State,
		"failed_pages": append([]int{}, result.FailedPages...), "rows_status": result.State,
	}
	if view == "summary" {
		evidence["rows_status"] = "not_requested"
		evidence["member_details"] = map[string]any{
			"tool": "board_members", "args": BoardMembersInput{Code: code, View: "full"},
		}
	}
	p.Units = map[string]string{
		"source_total": contract.UnitHouse, "fetched": contract.UnitHouse, "up": contract.UnitHouse, "down": contract.UnitHouse,
		"flat": contract.UnitHouse, "known_change": contract.UnitHouse, "unknown_change": contract.UnitHouse, "median_change_pct": contract.UnitPercent,
		"price": contract.UnitYuan, "change": contract.UnitYuan, "change_pct": contract.UnitPercent, "volume": contract.UnitLot,
		"amount": contract.UnitYuan, "turnover_rate": contract.UnitPercent, "volume_ratio": contract.UnitTimes,
		"float_mv": contract.UnitYuan, "total_mv": contract.UnitYuan, "pe": contract.UnitTimes, "pb": contract.UnitTimes,
		"main_net": contract.UnitYuan, "main_net_pct": contract.UnitPercent,
		"limit_price": contract.UnitYuan,
	}
	p.Data = &Result{
		CurrentState: map[string]any{"code": code, "summary": summary, "rows": rows},
		Evidence:     evidence,
		Gaps:         gaps,
	}
	return p
}

type memberDistribution struct {
	Fetched         int      `json:"fetched"`
	KnownChange     int      `json:"known_change"`
	UnknownChange   int      `json:"unknown_change"`
	Up              int      `json:"up"`
	Down            int      `json:"down"`
	Flat            int      `json:"flat"`
	MedianChangePct *float64 `json:"median_change_pct"`
}

func memberValue(field string, value float64, unknown []string) *float64 {
	if slices.Contains(unknown, field) || math.IsNaN(value) || math.IsInf(value, 0) {
		return nil
	}
	return &value
}

func boardMemberRow(member market.BKConstituentStock, unknown []string, change *float64) map[string]any {
	row := map[string]any{"code": nil, "name": member.Name, "change_pct": change}
	if code, ok := contract.NormalizeCode(member.Code); ok {
		row["code"] = code
	} else {
		row["source_code"] = member.Code
	}
	for field, value := range map[string]float64{
		"price": member.Price, "change": member.Change, "volume": member.Volume, "amount": member.DealAmount,
		"turnover_rate": member.TurnoverRate, "volume_ratio": member.VolumeRatio, "float_mv": member.FlowMarketCap,
		"total_mv": member.TotalMarketCap, "pe": member.PERatio, "pb": member.PBRatio,
		"main_net": member.MainNetInflow, "main_net_pct": member.MainNetInflowPct,
	} {
		row[field] = memberValue(field, value, unknown)
	}
	// 涨停价与涨停标记：口径在 market.LimitPriceFor（R-WB-357）。limit_price 为 0 表示昨收未知，不冒充价格。
	row["limit_up"] = member.LimitUp
	if slices.Contains(unknown, "limit_up") {
		row["limit_up"] = nil
	}
	if member.LimitPrice > 0 {
		row["limit_price"] = member.LimitPrice
	} else {
		row["limit_price"] = nil
	}
	return row
}

func applyDesktopBoardView(p Packet, view DesktopBoardView) Packet {
	p.Provider = text(view.Provider)
	p.AsOf = normalizedTime(view.AsOf, "")
	p.FetchedAt = boardFetchTime(view.FetchedAt)
	maps.Copy(p.Errors, view.Errors)
	if view.State == nil {
		return p
	}
	gaps := make([]string, 0, len(view.Errors))
	for _, key := range slices.Sorted(maps.Keys(view.Errors)) {
		gaps = append(gaps, key+"："+view.Errors[key])
	}
	p.Status = contract.StatusOK
	if len(gaps) > 0 {
		p.Status = contract.StatusPartial
	} else if view.Empty {
		p.Status = contract.StatusEmpty
	}
	p.Data = &Result{CurrentState: view.State, Gaps: gaps}
	return p
}

func boardFetchTime(raw string) *string {
	at := normalizedTime(raw, "")
	if at == nil || len(*at) != len(contract.AsOfDateTimeLayout) {
		return nil
	}
	return at
}

package capability

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/minute"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/quotes"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

const marketRankLimit = 100

type MarketRankInput struct {
	Field     string   `json:"field,omitempty" jsonschema:"Sort field. Defaults to change_pct; also price, speed, turnover, volume_ratio, amount, main_net, main_net_pct, volume, float_mv, total_mv"`
	Asc       bool     `json:"asc,omitempty" jsonschema:"Sort ascending; defaults to descending"`
	Limit     int      `json:"limit,omitempty" jsonschema:"Maximum returned rows, 1 to 100. Defaults to 100"`
	Boards    []string `json:"boards,omitempty" jsonschema:"Optional filters: 主板, 创业板, 科创板, 北交所"`
	ExcludeST bool     `json:"exclude_st,omitempty" jsonschema:"Exclude rows marked ST by the market snapshot"`
}

type MinuteSparksInput struct {
	Codes []string `json:"codes" jsonschema:"1 to 40 mainland stock, ETF, index, or native Tonghuashun .TI sector codes, e.g. sh600519, 510300.SH, sh000001, 881121.TI"`
}

func MarketRank(ctx context.Context, in MarketRankInput) (Packet, error) {
	return readMarketRank(ctx, in, func(req market.MarketRankRequest) market.MarketRankResult {
		if !resolve.Offline(ctx) && (req.Field == "main_net" || req.Field == "main_net_pct") {
			if rank, err := quotes.MainRank(ctx, req); err == nil {
				return rank
			}
			q, st := quotes.MainFlow(ctx)
			return market.RankFrom(q, st, req)
		}
		q, st := quotes.Get(ctx)
		return rankMarketQuotes(ctx, req, q, st, quotes.MainFlow)
	})
}

func rankMarketQuotes(ctx context.Context, req market.MarketRankRequest, q market.MarketQuotes, st market.QuotesState,
	mainFlow func(context.Context) (market.MarketQuotes, market.QuotesState)) market.MarketRankResult {
	res := market.RankFrom(q, st, req)
	if res.Matched != 0 || req.Field != "main_net" && req.Field != "main_net_pct" {
		return res
	}
	problem := fmt.Sprintf("默认快照 %s 没有可参与该榜单的 %s 记录", firstText(q.Provider, "（来源未知）"), req.Field)
	if resolve.Offline(ctx) {
		problem += "，离线模式未请求东财回退"
		if res.Error != "" {
			problem += "；" + res.Error
		}
		res.Error = problem
		return res
	}
	fallback, state := mainFlow(ctx)
	rank := market.RankFrom(fallback, state, req)
	if rank.Matched > 0 && q.AsOf != "" && (normYMD10(fallback.AsOf) < normYMD10(q.AsOf) ||
		!st.Stale && normYMD10(fallback.AsOf) != normYMD10(q.AsOf)) {
		res.Error = problem + "；东财回退日期与默认快照不一致"
		return res
	}
	if rank.Matched > 0 {
		return rank
	}
	res.Error = problem + "；东财回退：" + firstText(rank.Error, "同样没有符合字段与筛选条件的记录")
	return res
}

func readMarketRank(ctx context.Context, in MarketRankInput, fetch func(market.MarketRankRequest) market.MarketRankResult) (Packet, error) {
	field := strings.ToLower(strings.TrimSpace(in.Field))
	if field == "" {
		field = "change_pct"
	}
	limit := in.Limit
	if limit == 0 {
		limit = marketRankLimit
	}
	boards := make([]string, 0, 4)
	p := Packet{
		Layer: "live", Projection: "market_rank", Status: "unavailable", Errors: map[string]string{},
		Note: text("最新 A 股行情快照排行，实际来源见 provider。整体行情时点是源快照时点，单股行情时点另列。缺失字段保留为未知。主力字段沿用源定义。"),
	}
	if !market.IsMarketRankField(field) {
		p.Errors["field"] = "不支持该排序字段"
	}
	if limit < 1 || limit > marketRankLimit {
		p.Errors["limit"] = "limit 须为 1 至 100 的整数"
	}
	if len(in.Boards) > 4 {
		p.Errors["boards"] = "最多指定四个板别"
	} else {
		for _, board := range in.Boards {
			board = strings.TrimSpace(board)
			switch board {
			case "主板", "创业板", "科创板", "北交所":
				if !slices.Contains(boards, board) {
					boards = append(boards, board)
				}
			default:
				p.Errors["boards"] = "板别须为主板、创业板、科创板或北交所"
			}
		}
	}
	p.Params = map[string]any{"field": field, "asc": in.Asc, "limit": limit, "boards": boards, "exclude_st": in.ExcludeST}
	if len(p.Errors) > 0 {
		return p, nil
	}
	req := market.MarketRankRequest{Field: field, Asc: in.Asc, Limit: limit, Boards: boards, ExcludeST: in.ExcludeST}
	res, err := waitForMarketQuery(ctx, func() market.MarketRankResult { return fetch(req) })
	if err != nil {
		return Packet{}, err
	}
	return marketRankPacket(p, req, res), nil
}

func marketRankPacket(p Packet, req market.MarketRankRequest, res market.MarketRankResult) Packet {
	p.Provider = text(strings.TrimSpace(res.Provider))
	singlePage := res.Provider == "eastmoney-clist"
	if singlePage {
		p.Note = text("东财按请求板别与主力字段排序的单页榜单（ranked_first_page）；universe 是该筛选的源总数，quoted / matched 计本页实际读取与参与排序的证券。")
	}
	p.AsOf = normalizedTime(res.AsOf, "")
	p.FetchedAt = normalizedTime(res.FetchedAt, "")
	if res.Error != "" {
		p.Errors["snapshot"] = res.Error
	}
	if res.Quoted < 1 || res.Rows == nil {
		if len(p.Errors) == 0 {
			p.Errors["snapshot"] = "未取得可确认榜单覆盖的行情快照"
		}
		return p
	}
	if res.Field != req.Field || res.Asc != req.Asc {
		p.Errors["sort"] = "行情服务回包的排序字段或方向与请求不符"
		return p
	}
	if singlePage {
		if res.Quoted < min(marketRankLimit, res.Universe) {
			p.Errors["coverage"] = "单页排行返回行数少于源报总数上限"
		}
	} else if res.Quoted+max(res.EmptyCount, 0) < res.Universe {
		p.Errors["coverage"] = "行情快照只覆盖证券代码表的一部分"
	}
	if len(res.Rows) != min(req.Limit, res.Matched) || res.Matched > res.Quoted {
		p.Errors["rows"] = "榜单回包行数与所报覆盖不符"
	}
	if p.AsOf == nil {
		p.Errors["as_of"] = "源快照行情时点未知"
	}
	if p.FetchedAt == nil {
		p.Errors["fetched_at"] = "源快照取得时点未知"
	}
	rows := make([]map[string]any, 0, min(len(res.Rows), req.Limit))
	for _, row := range res.Rows[:min(len(res.Rows), req.Limit)] {
		code, ok := contract.NormalizeCode(row.Code)
		if !ok {
			p.Errors["row_code"] = "有排行记录没有有效证券代码"
			continue
		}
		rows = append(rows, map[string]any{
			"code": code, "name": row.Name, "price": row.Price, "pre_close": row.PreClose,
			"change_pct": row.ChangePct, "speed": row.Speed, "volume": row.Volume, "amount": row.Amount,
			"turnover": row.Turnover, "volume_ratio": row.VolumeRatio, "total_mv": row.TotalMV, "float_mv": row.FloatMV,
			"main_net": row.MainNet, "main_net_pct": row.MainNetPct, "industry": text(row.Industry),
			"board": text(row.Board), "is_st": row.IsST, "as_of": normalizedTime(row.AsOf, ""),
		})
	}
	if len(rows) == 0 && res.Matched > 0 {
		p.Errors["rows"] = "源报有匹配证券，未取得有效排行记录"
		return p
	}
	gaps := []string{}
	if res.Matched == 0 && res.Error != "" && (req.Field == "main_net" || req.Field == "main_net_pct") {
		gaps = append(gaps, res.Error)
	}
	if p.Provider == nil {
		gaps = append(gaps, "行情服务未随排行回包提供来源名。")
	}
	if res.EmptyCount > 0 {
		gaps = append(gaps, fmt.Sprintf("证券名单中有 %d 只来源明确返回无报价，已从本次排行排除。", res.EmptyCount))
	}
	switch {
	case res.Stale:
		p.Status = "stale"
		gaps = append(gaps, "本轮行情刷新失败，时间及记录沿用上一份共享快照。")
	case len(p.Errors) > 0:
		p.Status = "partial"
	case res.Matched == 0:
		p.Status = "empty"
	default:
		p.Status = "ok"
	}
	p.Units = map[string]string{
		"price": contract.UnitYuan, "pre_close": contract.UnitYuan, "amount": contract.UnitYuan,
		"total_mv": contract.UnitYuan, "float_mv": contract.UnitYuan, "main_net": contract.UnitYuan,
		"change_pct": contract.UnitPercent, "speed": contract.UnitPercent, "turnover": contract.UnitPercent,
		"main_net_pct": contract.UnitPercent, "volume": contract.UnitLot, "volume_ratio": contract.UnitTimes,
		"universe": contract.UnitItem, "quoted": contract.UnitItem, "matched": contract.UnitItem, "returned": contract.UnitItem,
	}
	truncated := res.Matched > req.Limit || (singlePage && res.Universe > len(rows))
	evidence := map[string]any{
		"universe": res.Universe, "quoted": res.Quoted, "matched": res.Matched,
		"returned": len(rows), "truncated": truncated,
	}
	if singlePage {
		evidence["scope"] = "ranked_first_page"
	}
	if res.EmptyCount > 0 {
		evidence["empty_count"] = res.EmptyCount
	}
	p.Data = &Result{
		CurrentState: map[string]any{"rows": rows},
		Evidence:     evidence,
		Gaps:         gaps,
	}
	return p
}

func MinuteSparks(ctx context.Context, in MinuteSparksInput) (Packet, error) {
	return readMinuteSparks(ctx, in, func(codes []string) market.MinuteSparks { return minute.Sparks(ctx, codes) })
}

func minuteSparkCode(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if board, ok := contract.ParseTHSBoardCode(raw); ok {
		return board, true
	}
	if len(raw) == 6 {
		return "", false
	}
	if digits, ok := strings.CutPrefix(raw, "0."); ok {
		// Eastmoney uses market 0 for both Shenzhen and Beijing.
		if code, _, valid := contract.ClassifyCode("sz" + digits); valid {
			return code, true
		}
		raw = "bj" + digits
	}
	code, _, ok := contract.ClassifyCode(raw)
	return code, ok
}

func readMinuteSparks(ctx context.Context, in MinuteSparksInput, fetch func([]string) market.MinuteSparks) (Packet, error) {
	codes := []string{}
	p := Packet{
		Layer: "live", Projection: "minute_sparks", Status: "unavailable", Errors: map[string]string{},
		Note: text("各标的保留实际来源、交易日和取数时点。points.time 为上海时间，pre_close 为所示交易日的昨收。休市期间可返回最近已确认的交易日。"),
	}
	if len(in.Codes) < 1 || len(in.Codes) > market.MinuteSparkLimit {
		p.Errors["codes"] = fmt.Sprintf("须传入 1 至 %d 个分时标的代码", market.MinuteSparkLimit)
	} else {
		for i, raw := range in.Codes {
			code, ok := minuteSparkCode(raw)
			if !ok {
				p.Errors[fmt.Sprintf("codes[%d]", i)] = "请输入带明确市场的证券代码或同花顺板块代码，例如 sh600519、sh510300、sh000001、881121.TI"
				continue
			}
			if !slices.Contains(codes, code) {
				codes = append(codes, code)
			}
		}
	}
	p.Params = map[string]any{"codes": codes}
	if len(p.Errors) > 0 {
		p.Note = text("参数未通过校验，未发起分时请求。")
		return p, nil
	}
	res, err := waitForMarketQuery(ctx, func() market.MinuteSparks { return fetch(codes) })
	if err != nil {
		return Packet{}, err
	}
	return minuteSparksPacket(p, codes, res), nil
}

func minuteSparksPacket(p Packet, codes []string, res market.MinuteSparks) Packet {
	p.FetchedAt = normalizedTime(res.FetchedAt, "")
	if !validDay(res.TradeDate) {
		p.Errors["trade_date"] = "分时服务未确认当前交易日"
	}
	items := make(map[string]market.MinuteSpark, len(res.Items))
	for _, item := range res.Items {
		if code, ok := minuteSparkCode(item.Code); ok {
			item.Code = code
			items[code] = item
		}
	}
	itemErrors := make(map[string]string, len(res.Errors))
	for raw, message := range res.Errors {
		if code, ok := minuteSparkCode(raw); ok {
			itemErrors[code] = message
		}
	}
	process := make([]market.MinuteSpark, 0, len(codes))
	var providers []string
	staleCount := 0
	for _, code := range codes {
		item, found := items[code]
		if message := itemErrors[code]; message != "" {
			p.Errors[code] = message
		}
		if !found {
			if p.Errors[code] == "" {
				p.Errors[code] = "分时服务未确认该标的数据"
			}
			continue
		}
		if (!item.Stale && item.Date != res.TradeDate) || !validDay(item.Date) || item.PreClose <= 0 {
			p.Errors[code] = "分时交易日或同日昨收无效"
			continue
		}
		var latest string
		for _, point := range item.Points {
			if point.Price == nil || *point.Price <= 0 {
				continue
			}
			at := normalizedTime(item.Date+" "+point.Time, "")
			if at != nil && *at > latest {
				latest = *at
			}
		}
		if latest == "" {
			p.Errors[code] = "分时服务没有可定位交易时点的有效价格"
			continue
		}
		if p.AsOf == nil || latest > *p.AsOf {
			p.AsOf = text(latest)
		}
		if item.Stale {
			staleCount++
		}
		if provider := strings.TrimSpace(item.Provider); provider != "" && !slices.Contains(providers, provider) {
			providers = append(providers, provider)
		}
		process = append(process, item)
	}
	if len(process) == 0 {
		p.Note = text("未取得可用分时记录，来源未知。")
		return p
	}
	p.Provider = text(strings.Join(providers, " + "))
	if p.Provider == nil {
		p.Note = text("可用分时记录未随回包提供来源名。points.time 为上海时间，pre_close 为所示交易日的昨收。")
	}
	if p.FetchedAt == nil {
		p.Errors["fetched_at"] = "分时批次取得时点未知"
	}
	switch {
	case staleCount == len(process) && res.Stale:
		p.Status = "stale"
		if res.RetryError != "" && p.Errors["stale"] == "" {
			p.Errors["stale"] = res.RetryError
		}
	case len(p.Errors) > 0 || staleCount > 0 || res.Stale:
		p.Status = "partial"
		if res.RetryError != "" && p.Errors["stale"] == "" && (staleCount > 0 || res.Stale) {
			p.Errors["stale"] = res.RetryError
		}
	default:
		p.Status = "ok"
	}
	p.Units = map[string]string{
		"price": "证券为元，指数为点", "pre_close": "证券为元，指数为点", "requested": contract.UnitItem, "returned": contract.UnitItem,
	}
	p.Data = &Result{
		CurrentState: map[string]any{"trade_date": res.TradeDate},
		Process:      process,
		Evidence:     map[string]any{"requested": len(codes), "returned": len(process)},
		Gaps:         []string{},
	}
	return p
}

func waitForMarketQuery[T any](ctx context.Context, fetch func() T) (T, error) {
	var zero T
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	// The desktop fetch can finish within its existing budget and refresh the shared cache.
	done := make(chan T, 1)
	go func() { done <- fetch() }()
	select {
	case <-ctx.Done():
		return zero, ctx.Err()
	case result := <-done:
		return result, ctx.Err()
	}
}

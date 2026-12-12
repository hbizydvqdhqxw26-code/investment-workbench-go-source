package capability

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/lhb"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/models"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

// lhbSeatsState adds a factual projection without changing the desktop DTO.
type lhbSeatsState struct {
	*models.LhbSeatDetailData
	SameDeptNet []lhbSameDeptNet `json:"same_dept_net,omitempty"`
}

type lhbSameDeptNet struct {
	OperateDeptName string  `json:"operateDeptName"`
	SeatType        string  `json:"seatType"`
	HotMoneyName    string  `json:"hotMoneyName"`
	Buy             float64 `json:"buy"`
	Sell            float64 `json:"sell"`
	Net             float64 `json:"net"`
}

func sameDepartmentNets(detail *models.LhbSeatDetailData) []lhbSameDeptNet {
	buys := make(map[string]models.LhbSeatItem, len(detail.BuySeats))
	for _, row := range detail.BuySeats {
		if name := strings.TrimSpace(row.OperateDeptName); name != "" {
			buys[name] = row
		}
	}
	var out []lhbSameDeptNet
	for _, sell := range detail.SellSeats {
		name := strings.TrimSpace(sell.OperateDeptName)
		if buy, ok := buys[name]; ok {
			// Each side supplies its own amount. Some providers repeat both
			// amounts on both rows; summing the rows would double count them.
			out = append(out, lhbSameDeptNet{name, firstText(buy.SeatType, sell.SeatType),
				firstText(buy.HotMoneyName, sell.HotMoneyName), buy.Buy, sell.Sell, buy.Buy - sell.Sell})
			delete(buys, name)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if math.Abs(out[i].Net) == math.Abs(out[j].Net) {
			return out[i].OperateDeptName < out[j].OperateDeptName
		}
		return math.Abs(out[i].Net) > math.Abs(out[j].Net)
	})
	return out
}

// LhbInput controls the unified dragon-tiger list (龙虎榜) projection shared by desktop & AI.
type LhbInput struct {
	Date  string `json:"date,omitempty" jsonschema:"Trading day YYYY-MM-DD; defaults to latest published LHB trading day"`
	View  string `json:"view,omitempty" jsonschema:"summary (default: aggregated institution & hot-money flows), cross (same-department cross-stock buy/sell summary for seat rotation tracking), rank (full day ranked LHB list), or seats (buy/sell top-5 seat details for one stock, requires code)"`
	Code  string `json:"code,omitempty" jsonschema:"A-share stock code required when view=seats"`
	Limit int    `json:"limit,omitempty" jsonschema:"Max rows returned in rank or cross view (default 50, max 100)"`
}

// 龙虎榜在线明细（datasets/lhb 的 Live*）；测试替换这三个变量模拟上游。
var (
	lhbLiveSeats   = lhb.LiveSeats
	lhbLiveRank    = lhb.LiveRank
	lhbLiveSummary = lhb.LiveSummary
)

// Lhb projects desktop-identical dragon-tiger list views (summary / cross / rank / seats) in a C06 Packet.
func Lhb(ctx context.Context, in LhbInput) (out Packet) {
	if err := ctx.Err(); err != nil {
		return Packet{
			Layer: "live", Projection: "lhb", Status: contract.StatusUnavailable,
			Errors: map[string]string{"context": err.Error()},
		}
	}
	view := strings.ToLower(strings.TrimSpace(in.View))
	if view == "" {
		view = "summary"
	}
	requestedDate := strings.TrimSpace(in.Date)
	day := ""
	if requestedDate != "" {
		parsed := market.PoolDate(requestedDate)
		if parsed == "" {
			return Packet{
				Layer: "live", Projection: "lhb", Params: map[string]any{"date": requestedDate, "view": view},
				Status: contract.StatusUnavailable, Errors: map[string]string{"date": "交易日无效（须 YYYY-MM-DD）"},
				Note: text("未查询龙虎榜，日期参数无效。"),
			}
		}
		day = normYMD10(parsed)
	}
	switch view {
	case "summary", "cross", "rank", "seats":
	default:
		return Packet{
			Layer: "live", Projection: "lhb", Params: map[string]any{"date": requestedDate, "view": view},
			Status: contract.StatusUnavailable, Errors: map[string]string{"view": "view 须为 summary、cross、rank 或 seats"},
			Note: text("未查询龙虎榜，视图参数无效。"),
		}
	}
	rawCode := strings.TrimSpace(in.Code)
	normCode := ""
	if view == "seats" {
		c, ok := contract.NormalizeCode(rawCode)
		if !ok {
			return Packet{
				Layer: "live", Projection: "lhb", Params: map[string]any{"date": requestedDate, "view": view, "code": rawCode},
				Status: "unavailable", Errors: map[string]string{"code": "seats 视图必须传入有效 A 股代码"},
				Note: text("未查询龙虎榜席位，代码参数无效。"),
			}
		}
		normCode = c
	}

	if resolve.Offline(ctx) {
		legacyDay := day
		defer func() {
			out.Layer = resolve.LayerFrozen
			if out.Status == contract.StatusUnavailable {
				local, env := lhb.Daily(ctx, legacyDay)
				if env.HasValue() && view != "cross" {
					out = localLHBPacket(in, view, normCode, local, env)
				}
			}
		}()
	}
	if day == "" {
		day = lhb.LatestPublishedDay(resolve.SystemClock().Now())
	}
	ctx = lhb.WithViewDate(ctx, day)
	switch view {
	case "seats":

		detail, err := lhbLiveSeats(ctx, normCode, day)
		if err != nil || len(detail.BuySeats)+len(detail.SellSeats) == 0 {
			rank, rankErr := lhbLiveRank(ctx, day)
			if rankErr == nil && len(rank) > 0 && !rankContainsCode(rank, normCode) {
				err = nil
				detail = &models.LhbSeatDetailData{StockCode: contract.BareCode(normCode), TradeDate: day, BuySeats: []models.LhbSeatItem{}, SellSeats: []models.LhbSeatItem{}}
			} else {
				err = errors.Join(err, rankErr, fmt.Errorf("没有足够的日榜与席位证据确认该证券未上榜"))
			}
		}
		if err != nil {
			return Packet{
				Layer: "live", Provider: text("东方财富龙虎榜席位(RPT_BILLBOARD_DAILYDETAILS)"), Projection: "lhb",
				Params: map[string]any{"date": text(day), "view": "seats", "code": normCode},
				AsOf:   normalizedTime(day, ""), Status: "unavailable",
				Errors: map[string]string{"lhb": "龙虎榜席位数据源未返回完整结果：" + err.Error()},
				Note:   text("未能确认该股票的龙虎榜席位明细，不可当作未上榜处理。"),
			}
		}
		if len(detail.BuySeats) == 0 && len(detail.SellSeats) == 0 {
			return Packet{
				Layer: "live", Provider: text("东方财富龙虎榜席位(RPT_BILLBOARD_DAILYDETAILS)"), Projection: "lhb",
				Params: map[string]any{"date": text(day), "view": "seats", "code": normCode},
				AsOf:   normalizedTime(day, ""), Status: "empty", Errors: map[string]string{},
				Note: text("按指定交易日完整日榜确认该证券未上榜。"),
				Data: &Result{CurrentState: detail, Gaps: []string{}},
			}
		}
		return Packet{
			Layer: "live", Provider: text("东方财富龙虎榜席位(RPT_BILLBOARD_DAILYDETAILS)"), Projection: "lhb",
			Params: map[string]any{"date": text(detail.TradeDate), "view": "seats", "code": normCode},
			AsOf:   normalizedTime(detail.TradeDate, ""), Status: "ok", Errors: map[string]string{},
			Note: text("与桌面端「龙虎榜-席位明细」同源，buySeats/sellSeats 保留原值。same_dept_net 仅合并两侧同名席位：买榜 buy 减卖榜 sell，金额单位元；3 日榜沿用来源披露的三日累计口径，不拆为单日，也不把两侧重复披露的金额相加。按净额绝对值降序。"),
			Data: &Result{CurrentState: lhbSeatsState{detail, sameDepartmentNets(detail)}, Gaps: []string{}},
		}

	case "rank":

		limit := in.Limit
		if limit <= 0 {
			limit = 50
		}
		if limit > 100 {
			limit = 100
		}
		all, err := lhbLiveRank(ctx, day)
		if err != nil {
			return Packet{
				Layer: "live", Provider: text("东方财富龙虎榜榜单"), Projection: "lhb",
				Params: map[string]any{"date": text(day), "view": "rank", "limit": limit},
				AsOf:   normalizedTime(day, ""), Status: "unavailable",
				Errors: map[string]string{"lhb": "龙虎榜日榜数据源未返回结果：" + err.Error()},
				Note:   text("未能确认当日龙虎榜榜单，不可当作无上榜记录处理。"),
			}
		}
		if len(all) == 0 {
			return Packet{
				Layer: "live", Provider: text("东方财富龙虎榜榜单"), Projection: "lhb",
				Params: map[string]any{"date": text(day), "view": "rank", "limit": limit},
				AsOf:   normalizedTime(day, ""), Status: "empty", Errors: map[string]string{},
				Note: text("该交易日无龙虎榜记录或尚未披露（通常交易日 17:00 后披露）。"),
				Data: &Result{CurrentState: map[string]any{"total": 0, "rows": []any{}}, Gaps: []string{}},
			}
		}
		total := len(all)
		shown := all
		truncated := false
		if len(shown) > limit {
			shown = shown[:limit]
			truncated = true
		}
		actualDate := day
		if actualDate == "" && len(shown) > 0 {
			actualDate = shown[0].TRADEDATE
		}
		return Packet{
			Layer: "live", Provider: text("东方财富龙虎榜榜单"), Projection: "lhb",
			Params: map[string]any{"date": text(actualDate), "view": "rank", "limit": limit},
			AsOf:   normalizedTime(actualDate, ""), Status: contract.StatusOK, Errors: map[string]string{},
			Note: text("与桌面端「龙虎榜」榜单同源的当日上榜明细。注意：若 EXPLANATION 触发连续三日涨幅/跌幅偏离等 3 日榜条件，ACCUM_AMOUNT 与 BILLBOARD_* 字段为对应 3 日累计口径。"),
			Data: &Result{
				CurrentState: map[string]any{
					"date":      actualDate,
					"total":     total,
					"returned":  len(shown),
					"truncated": truncated,
					"rows":      shown,
				},
				Gaps: []string{},
			},
		}

	case "cross":

		limit := in.Limit
		if limit <= 0 {
			limit = 50
		}
		if limit > 100 {
			limit = 100
		}
		sum, err := lhbLiveSummary(ctx, day)
		if err != nil {
			return Packet{
				Layer: "live", Provider: text("东方财富龙虎榜营业部跨股汇总"), Projection: "lhb",
				Params: map[string]any{"date": text(day), "view": "cross", "limit": limit},
				AsOf:   normalizedTime(day, ""), Status: contract.StatusUnavailable,
				Errors: map[string]string{"lhb": "龙虎榜汇总数据源未返回结果：" + err.Error()},
				Note:   text("未能确认当日龙虎榜营业部跨股买卖，不可当作无记录处理。"),
			}
		}
		all := sum.DeptCrossActivities
		twoWay := 0
		for _, item := range all {
			if item.IsTwoWay {
				twoWay++
			}
		}
		shown := all
		truncated := false
		if len(shown) > limit {
			shown = shown[:limit]
			truncated = true
		}
		status := contract.StatusOK
		if len(all) == 0 {
			status = contract.StatusEmpty
		}
		return Packet{
			Layer: "live", Provider: text("东方财富龙虎榜营业部跨股汇总"), Projection: "lhb",
			Params: map[string]any{"date": text(sum.Date), "view": "cross", "limit": limit},
			AsOf:   normalizedTime(sum.Date, ""), Status: status, Errors: map[string]string{},
			Units: map[string]string{
				"totalBuy": contract.UnitYuan, "totalSell": contract.UnitYuan, "net": contract.UnitYuan,
				"buy": contract.UnitYuan, "sell": contract.UnitYuan, "changeRate": contract.UnitPercent,
			},
			Note: text("按全部上榜股买五卖五席位聚合的同一营业部跨股动向（已剔除机构专用与南北向汇总通道，仅保留涉及 ≥2 只上榜股的席位；isTwoWay=true 表示既有净买股又有净卖股，按双向换仓优先、总成交额降序排列）。"),
			Data: &Result{
				CurrentState: map[string]any{
					"date":          sum.Date,
					"stock_count":   sum.StockCount,
					"total_depts":   len(all),
					"two_way_count": twoWay,
					"returned":      len(shown),
					"truncated":     truncated,
					"rows":          shown,
				},
				Gaps: []string{},
			},
		}

	default: // summary

		sum, err := lhbLiveSummary(ctx, day)
		if err != nil {
			return Packet{
				Layer: "live", Provider: text("东方财富龙虎榜游资/机构汇总"), Projection: "lhb",
				Params: map[string]any{"date": text(day), "view": "summary"},
				AsOf:   normalizedTime(day, ""), Status: contract.StatusUnavailable,
				Errors: map[string]string{"lhb": "龙虎榜汇总数据源未返回结果：" + err.Error()},
				Note:   text("未能确认当日龙虎榜机构/游资汇总，不可当作无记录处理。"),
			}
		}
		lean := *sum
		lean.DeptCrossActivities = nil
		if len(lean.HotMoneyActivities) == 0 && len(lean.InstitutionActions) == 0 {
			return Packet{
				Layer: "live", Provider: text("东方财富龙虎榜游资/机构汇总"), Projection: "lhb",
				Params: map[string]any{"date": text(day), "view": "summary"},
				AsOf:   normalizedTime(day, ""), Status: contract.StatusEmpty, Errors: map[string]string{},
				Note: text("该交易日暂无龙虎榜机构/游资汇总记录或尚未披露。"),
				Data: &Result{CurrentState: &lean, Gaps: []string{}},
			}
		}
		return Packet{
			Layer: "live", Provider: text("东方财富龙虎榜游资/机构汇总"), Projection: "lhb",
			Params: map[string]any{"date": text(lean.Date), "view": "summary"},
			AsOf:   normalizedTime(lean.Date, ""), Status: contract.StatusOK, Errors: map[string]string{},
			Note: text("与桌面端「龙虎榜-机构/游资动向」完全同源的加工汇总：直接给出机构净买/买卖家数、活跃游资及对应个股净额；跨股营业部换仓明细见 view=cross。"),
			Data: &Result{CurrentState: &lean, Gaps: []string{}},
		}
	}
}

func rankContainsCode(rows []models.LongTigerRankData, code string) bool {
	for _, row := range rows {
		if normalized, ok := contract.NormalizeCode(firstText(row.SECUCODE, row.SECURITYCODE)); ok && normalized == code {
			return true
		}
	}
	return false
}

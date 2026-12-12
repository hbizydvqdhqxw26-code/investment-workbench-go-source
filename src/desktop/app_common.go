package main

import (
	"context"
	"fmt"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/board"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	marketmodels "github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/models"
	"go-stock/backend/data"
	"go-stock/backend/models"
	"time"
)

// @Author spark
// @Date 2025/6/8 20:45
// @Desc
//--------------------------------------------------------------------------------

var tradingPhaseNow = time.Now

var ShanghaiTimezone = time.FixedZone("CST", 8*60*60)

func (a *App) LongTigerRank(date string) *[]marketmodels.LongTigerRankData {
	return data.NewMarketNewsApi().LongTiger(date)
}

// GetLhbSeatDetail 查询个股某交易日龙虎榜买5卖5席位明细（游资/机构买卖数据）
func (a *App) GetLhbSeatDetail(stockCode, date string) *marketmodels.LhbSeatDetailData {
	return data.NewLhbSeatApi().GetLhbSeatDetail(stockCode, date)
}

// GetLhbDailySummary 汇总某交易日龙虎榜游资/机构动向（当日游资买了啥卖了啥）
func (a *App) GetLhbDailySummary(date string) *marketmodels.LhbDailySummary {
	return data.NewLhbSeatApi().GetLhbDailySummary(date)
}

func (a *App) StockResearchReport(stockCode string) []any {
	return data.NewMarketNewsApi().StockResearchReport(stockCode, market.DefaultResearchDays)
}
func (a *App) StockNotice(stockCode string) []any {
	return data.NewMarketNewsApi().StockNotice(stockCode)
}

func (a *App) GetUplimitHot(date string, limit int) map[string]any {
	return data.NewMarketNewsApi().GetUplimitHot(date, limit)
}

func (a *App) IsTradingTime() bool {
	return data.InTradingWindow(time.Now())
}

// TradingPhase 当前 A 股交易阶段：closed / pre_open / continuous。
// 判定只走 data.TradingPhaseAt（唯一实现），这里不加钟点；时刻来源用工作台统一的 wbNow，测试可替换。
func (a *App) TradingPhase() string {
	return string(data.TradingPhaseAt(tradingPhaseNow()))
}

func (a *App) IsHKTradingTime() bool {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		loc = ShanghaiTimezone
	}
	return IsHKTradingTime(time.Now().In(loc))
}

func (a *App) IsUSTradingTime() bool {
	return IsUSTradingTime(time.Now())
}

func (a *App) GetDailyOperationPlanList(query models.DailyOperationPlanQuery) *models.DailyOperationPlanPageData {
	page, err := data.NewDailyOperationPlanApi().GetDailyOperationPlanList(&query)
	if err != nil {
		return &models.DailyOperationPlanPageData{}
	}
	return page
}

func (a *App) SaveDailyOperationPlan(plan models.DailyOperationPlan) string {
	return data.NewDailyOperationPlanApi().SaveDailyOperationPlan(plan)
}

// agentRunKeyKBQA 是知识库问答在会话取消注册表中的保留 key，
// 避免与悬浮助手的时间戳会话 ID 冲突。
const agentRunKeyKBQA = "__kbqa__"

func (a *App) GetStockChanges(changeTypes []int, pageIndex, pageSize int) *data.StockChangesResponse {
	return data.NewStockChangesApi().GetStockChanges(changeTypes, pageIndex, pageSize)
}

func (a *App) GetStockChangeHistory(query models.StockChangeHistoryQuery) *models.StockChangeHistoryPageData {
	result, err := data.NewStockChangeHistoryService().GetHistoryList(query)
	if err != nil {
		return &models.StockChangeHistoryPageData{}
	}
	return result
}

// GetBKFundFlowListByDate 获取板块指定日期的资金流向历史数据
func (a *App) GetBKFundFlowListByDate(code string, date string) ([]marketmodels.BKFundFlowPoint, error) {
	return data.NewBKFundFlowApi().GetBKFundFlowListByDate(code, date)
}

// GetBKFundFlowTopListByDate 获取指定日期的板块资金排名
func (a *App) GetBKFundFlowTopListByDate(date string, topN int) ([]marketmodels.BKFundFlow, error) {
	return data.NewBKFundFlowApi().GetBKFundFlowTopListByDate(date, topN)
}

// GetAllBKCodes 获取所有已记录的板块代码
func (a *App) GetAllBKCodes() []map[string]string {
	return data.NewBKFundFlowApi().GetAllBKCodes()
}

// GetConceptFundFlowListByDate 获取概念指定日期的资金流向历史数据
func (a *App) GetConceptFundFlowListByDate(code string, date string) ([]models.ConceptFundFlowPoint, error) {
	return data.NewConceptFundFlowApi().GetConceptFundFlowListByDate(code, date)
}

// GetConceptFundFlowTopListByDate 获取指定日期的概念资金排名
func (a *App) GetConceptFundFlowTopListByDate(date string, topN int) ([]marketmodels.ConceptFundFlow, error) {
	return data.NewConceptFundFlowApi().GetConceptFundFlowTopListByDate(date, topN)
}

// GetAllConceptCodes 获取所有概念代码
func (a *App) GetAllConceptCodes() []map[string]string {
	return data.NewConceptFundFlowApi().GetAllConceptCodes()
}

// GetBKConstituentsPacket 板块/概念的成分股数据包（C06 外壳：layer/provider/projection/params/
// as_of/fetched_at/status/errors/note/units/data），状态来自翻页抓取本身。
func (a *App) GetBKConstituentsPacket(bkCode string) map[string]any {
	return bkConstituentsPacket(board.Constituents(context.Background(), bkCode))
}

// bkUnitMultiple C04 词表里的「倍」：估值与量比这类纯倍数。
// wbUnits() 是工具包的键集合，没有倍数项，这里直接取词表值。
const bkUnitMultiple = "倍"

// bkConstituentsPacket 把一次成分股抓取结果包成 C06 外壳。
// unavailable 时 data 为 null（从未取到或本次失败且无上一份）；partial 保留已取行、errors 点名失败页。
func bkConstituentsPacket(fetch data.BKConstituentsFetch) map[string]any {
	units := wbUnits()
	var asOf any
	note := ""
	if fetch.AsOf == "" {
		note = "成分股行情源没给行情时间，as_of 留空（本次取数见 fetched_at）"
	} else {
		asOf = fetch.AsOf
	}
	var payload any
	switch fetch.State {
	case data.BKConstituentsUnavailable:
		note = "成分股抓取失败，未取到任何行：原因见 errors。" + note
	case data.BKConstituentsPartial:
		note = fmt.Sprintf("成分股取数不完整，已取 %d 行、源报 total=%d。原因见 errors。", len(fetch.Rows), fetch.Total) + note
	case data.BKConstituentsEmpty:
		note = "源确认该板块成分股为零（total=0）。" + note
	}
	if fetch.State != data.BKConstituentsUnavailable {
		rows := make([]map[string]any, 0, len(fetch.Rows))
		for _, s := range fetch.Rows {
			row := wbConstituentRow(s)
			for _, field := range fetch.UnknownFields[s.Code] {
				row[field] = nil
			}
			rows = append(rows, row)
		}
		payload = map[string]any{
			"source_total": fetch.Total,
			"fetched":      len(fetch.Rows),
			"failed_pages": fetch.FailedPages,
			"rows":         rows,
		}
	}
	var provider, fetchedAt any
	if fetch.FetchedAt != "" {
		fetchedAt = fetch.FetchedAt
	}
	if fetch.State != data.BKConstituentsUnavailable && fetch.Provider != "" {
		provider = fetch.Provider
	}
	return map[string]any{
		"layer":      "live",
		"provider":   provider,
		"projection": "constituents",
		"params":     map[string]any{"code": fetch.Code},
		"as_of":      asOf,
		"fetched_at": fetchedAt,
		"status":     fetch.State,
		"errors":     fetch.Errors,
		"note":       note,
		"units": map[string]string{
			// 键是行里的字段名（C04）；值取自 contracts/vectors/units.json 的词表。
			"price": units["price"], "change": units["change_amount"],
			"amount": units["amount"], "volume": units["volume"],
			"turnover_rate": units["pct"], "volume_ratio": bkUnitMultiple,
			"float_mv": units["amount"], "total_mv": units["amount"],
			"pe": bkUnitMultiple, "pb": bkUnitMultiple,
			"main_net": units["amount"], "main_net_pct": units["pct"],
		},
		"data": payload,
	}
}

func wbUnits() map[string]string {
	return map[string]string{
		"price":            "元",
		"change_amount":    "元",
		"amount":           "元",
		"volume":           "手",
		"orderbook_volume": "手",
		"pct":              "百分数（3.5 表示 3.5%）",
		"amp":              "百分数（振幅，(high-low)/前收×100）",
		"count":            "计数（家/次/天/个，本身无单位）",
	}
}

func wbConstituentRow(s market.BKConstituentStock) map[string]any {
	return map[string]any{
		"code": s.Code, "name": s.Name, "price": s.Price, "change_pct": s.ChangePercent,
		"change": s.Change, "volume": s.Volume, "amount": s.DealAmount, "turnover_rate": s.TurnoverRate,
		"volume_ratio": s.VolumeRatio, "float_mv": s.FlowMarketCap, "total_mv": s.TotalMarketCap,
		"pe": s.PERatio, "pb": s.PBRatio, "main_net": s.MainNetInflow, "main_net_pct": s.MainNetInflowPct,
	}
}

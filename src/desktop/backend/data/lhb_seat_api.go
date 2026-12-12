package data

import (
	"context"
	"fmt"
	"strings"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/lhb"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/models"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

// @Author spark
// @Date 2026/8/31 20:00
// @Desc 龙虎榜席位明细（游资/机构买卖数据）
// 数据来源：东方财富数据中心 datacenter-web.eastmoney.com
// 买入席位报表 RPT_BILLBOARD_DAILYDETAILSBUY（旧报表 RPT_BILLBOARD_TRADEDETAILSBUY 已下线）
// 卖出席位报表 RPT_BILLBOARD_DAILYDETAILSSELL
// -----------------------------------------------------------------------------------

type LhbSeatApi struct {
}

func NewLhbSeatApi() *LhbSeatApi {
	return &LhbSeatApi{}
}

// GetLhbSeatDetail 查询个股某交易日龙虎榜买5卖5席位明细（实现在 datasets/lhb.LiveSeats）。
// 桌面沿用旧行为：单侧请求失败时返回已取到的部分，不报错。
func (receiver LhbSeatApi) GetLhbSeatDetail(stockCode, date string) *models.LhbSeatDetailData {
	detail, _ := lhb.LiveSeats(context.Background(), stockCode, date)
	return detail
}

// GetLhbDailySummary 汇总某交易日龙虎榜游资/机构动向（实现在 datasets/lhb.LiveSummary）。
// 桌面沿用旧行为：榜单取不到时返回只有日期的空汇总。
func (receiver LhbSeatApi) GetLhbDailySummary(date string) *models.LhbDailySummary {
	summary, err := lhb.LiveSummary(context.Background(), date)
	if err != nil {
		if date == "" {
			date = lhb.LatestPublishedDay(resolve.SystemClock().Now())
		}
		return &models.LhbDailySummary{Date: date}
	}
	return summary
}

// GetLhbSeatDetailToMarkdown 渲染席位明细为 Markdown（AI 工具输出用）
func (receiver LhbSeatApi) GetLhbSeatDetailToMarkdown(stockCode, date string) string {
	detail := receiver.GetLhbSeatDetail(stockCode, date)
	if detail == nil {
		detail = &models.LhbSeatDetailData{StockCode: stockCode, TradeDate: date}
	}
	if len(detail.BuySeats) == 0 && len(detail.SellSeats) == 0 {
		// detail.TradeDate 为实际查询日期（含空日期回退），不能用 time.Now() 以免标错数据日期
		return fmt.Sprintf("## %s %s 龙虎榜席位明细\n\n当日未上榜或无席位明细数据（龙虎榜于交易日收盘后约17点发布）", stockCode, detail.TradeDate)
	}
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("## %s %s 龙虎榜席位明细\n\n", detail.StockCode, detail.TradeDate))
	if detail.Explanation != "" {
		sb.WriteString(fmt.Sprintf("- 上榜原因：%s\n", detail.Explanation))
	}
	if detail.ClosePrice > 0 {
		sb.WriteString(fmt.Sprintf("- 收盘价：%.2f（涨跌幅 %.2f%%）\n", detail.ClosePrice, detail.ChangeRate))
	}
	if detail.AccumAmount > 0 {
		sb.WriteString(fmt.Sprintf("- 市场总成交额：%.2f 亿\n", detail.AccumAmount/1e8))
	}
	seatLabel := func(s models.LhbSeatItem) string {
		if s.HotMoneyName == "" {
			return "-"
		}
		if s.Tier != "" {
			return fmt.Sprintf("%s（%s）", s.HotMoneyName, s.Tier)
		}
		return s.HotMoneyName
	}
	sb.WriteString(fmt.Sprintf("\n### 买入席位 TOP%d\n\n", len(detail.BuySeats)))
	sb.WriteString("| 席位 | 类型 | 游资标签 | 买入金额(万) | 买入占总成交比 |\n")
	sb.WriteString("| --- | --- | --- | --- | --- |\n")
	for _, seat := range detail.BuySeats {
		sb.WriteString(fmt.Sprintf("| %s | %s | %s | %.2f | %.2f%% |\n",
			seat.OperateDeptName, seat.SeatType, seatLabel(seat), seat.Buy/1e4, seat.BuyRatio*100))
	}
	sb.WriteString(fmt.Sprintf("\n### 卖出席位 TOP%d\n\n", len(detail.SellSeats)))
	sb.WriteString("| 席位 | 类型 | 游资标签 | 卖出金额(万) | 卖出占总成交比 |\n")
	sb.WriteString("| --- | --- | --- | --- | --- |\n")
	for _, seat := range detail.SellSeats {
		sb.WriteString(fmt.Sprintf("| %s | %s | %s | %.2f | %.2f%% |\n",
			seat.OperateDeptName, seat.SeatType, seatLabel(seat), seat.Sell/1e4, seat.SellRatio*100))
	}
	// 游资画像：去重汇总买卖两侧命中的游资及其风格/风险
	profiles := map[string]*models.LhbSeatItem{}
	for i := range detail.BuySeats {
		if detail.BuySeats[i].SeatType == "游资" {
			profiles[detail.BuySeats[i].HotMoneyName] = &detail.BuySeats[i]
		}
	}
	for i := range detail.SellSeats {
		if detail.SellSeats[i].SeatType == "游资" {
			if _, ok := profiles[detail.SellSeats[i].HotMoneyName]; !ok {
				profiles[detail.SellSeats[i].HotMoneyName] = &detail.SellSeats[i]
			}
		}
	}
	if len(profiles) > 0 {
		sb.WriteString("\n### 游资画像\n\n")
		for _, p := range profiles {
			sb.WriteString(fmt.Sprintf("- **%s**（%s｜风险：%s）：%s\n",
				p.HotMoneyName, p.Tier, p.RiskLevel, p.Style))
		}
	}
	return sb.String()
}

package data

import (
	"fmt"
	"strings"
	"testing"

	"go-stock/backend/testsupport"
)

func TestLhbSeatDetail(t *testing.T) {
	testsupport.RequireNetworkDB(t)

	api := NewLhbSeatApi()
	detail := api.GetLhbSeatDetail("600077", "2022-03-10")
	if detail == nil {
		t.Fatal("detail is nil")
	}
	if len(detail.BuySeats) == 0 {
		t.Fatal("买入席位为空")
	}
	if len(detail.SellSeats) == 0 {
		t.Fatal("卖出席位为空")
	}
	if detail.Explanation == "" {
		t.Fatal("上榜原因为空")
	}
	t.Logf("上榜原因: %s", detail.Explanation)
	t.Logf("买入席位数: %d, 卖出席位数: %d", len(detail.BuySeats), len(detail.SellSeats))
	for i, seat := range detail.BuySeats {
		t.Logf("买%d %s [%s] %s(%s) 买入%.2f万 占比%.2f%%", i+1, seat.OperateDeptName, seat.SeatType, seat.HotMoneyName, seat.Tier, seat.Buy/1e4, seat.BuyRatio*100)
	}
	for i, seat := range detail.SellSeats {
		t.Logf("卖%d %s [%s] %s(%s) 卖出%.2f万 占比%.2f%%", i+1, seat.OperateDeptName, seat.SeatType, seat.HotMoneyName, seat.Tier, seat.Sell/1e4, seat.SellRatio*100)
	}

	md := api.GetLhbSeatDetailToMarkdown("600077", "2022-03-10")
	if md == "" || len(md) < 100 {
		t.Fatalf("markdown 输出异常: %s", md)
	}
	t.Logf("markdown 预览:\n%s", md[:300])
}

// TestLhbDailySummary 验证当日游资/机构动向汇总（真实数据，2022-03-10 上榜约 40+ 只）
func TestLhbDailySummary(t *testing.T) {
	testsupport.RequireNetworkDB(t)

	api := NewLhbSeatApi()
	summary := api.GetLhbDailySummary("2022-03-10")
	if summary == nil {
		t.Fatal("summary is nil")
	}
	if summary.StockCount == 0 {
		t.Fatal("当日上榜个股为空")
	}
	t.Logf("日期=%s 上榜个股数=%d 游资活跃数=%d 机构个股数=%d",
		summary.Date, summary.StockCount, len(summary.HotMoneyActivities), len(summary.InstitutionActions))
	if len(summary.HotMoneyActivities) == 0 {
		t.Fatal("游资动向为空（2022-03-10 应有知名游资上榜）")
	}
	if len(summary.InstitutionActions) == 0 {
		t.Fatal("机构动向为空")
	}
	for i, act := range summary.HotMoneyActivities {
		if i >= 8 {
			break
		}
		stocks := make([]string, 0, len(act.Stocks))
		for _, s := range act.Stocks {
			stocks = append(stocks, fmt.Sprintf("%s(买%.0f万/卖%.0f万)", s.StockName, s.Buy/1e4, s.Sell/1e4))
		}
		t.Logf("游资#%d %s[%s] 合计买%.0f万/卖%.0f万: %s",
			i+1, act.HotMoneyName, act.Tier, act.TotalBuy/1e4, act.TotalSell/1e4, strings.Join(stocks, ", "))
	}
	for i, ia := range summary.InstitutionActions {
		if i >= 5 {
			break
		}
		t.Logf("机构#%d %s(%s) 买方%d席/卖方%d席 净额%.0f万",
			i+1, ia.StockName, ia.StockCode, ia.BuyCount, ia.SellCount, ia.Net/1e4)
	}
}

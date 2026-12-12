package lhb

import (
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/models"
)

func TestAggregateLhbDeptCross(t *testing.T) {
	rows := []lhbStockSeatsRow{
		{
			stock: lhbBillboardStock{StockCode: "002261", StockName: "拓维信息", ChangeRate: 10.0, ClosePrice: 27.91},
			buys: []models.LhbSeatItem{
				{OperateDeptName: "机构专用", SeatType: "机构", Buy: 2e8},
				{OperateDeptName: "开源证券西安西大街证券营业部", SeatType: "量化", HotMoneyName: "量化打板", Buy: 0.10e8},
			},
			sells: []models.LhbSeatItem{
				{OperateDeptName: "开源证券西安西大街证券营业部", SeatType: "量化", HotMoneyName: "量化打板", Sell: 0.91e8},
				{OperateDeptName: "仅单股营业部", SeatType: "营业部", Sell: 5e8},
			},
		},
		{
			stock: lhbBillboardStock{StockCode: "000831", StockName: "中国稀土", ChangeRate: 10.0, ClosePrice: 43.49},
			buys: []models.LhbSeatItem{
				{OperateDeptName: "开源证券西安西大街证券营业部", SeatType: "量化", HotMoneyName: "量化打板", Buy: 0.30e8},
				{OperateDeptName: "国泰海通成都天府大道营业部", SeatType: "游资", HotMoneyName: "成都系", Buy: 0.61e8},
				{OperateDeptName: "深股通专用", SeatType: "北向资金", Buy: 1.5e8},
			},
			sells: []models.LhbSeatItem{
				{OperateDeptName: "机构专用", SeatType: "机构", Sell: 1.2e8},
			},
		},
		{
			stock: lhbBillboardStock{StockCode: "000823", StockName: "超声电子", ChangeRate: 10.0, ClosePrice: 15.0},
			buys: []models.LhbSeatItem{
				{OperateDeptName: "开源证券西安西大街证券营业部", SeatType: "量化", HotMoneyName: "量化打板", Buy: 1.13e8},
				{OperateDeptName: "国泰海通成都天府大道营业部", SeatType: "游资", HotMoneyName: "成都系", Buy: 1.08e8},
			},
		},
	}

	got := aggregateLhbDeptCross(rows)
	if len(got) != 2 {
		t.Fatalf("expected 2 multi-stock non-omnibus departments, got %d: %+v", len(got), got)
	}
	// Two-way rotation desk must rank first even if total volume is close.
	first := got[0]
	if first.OperateDeptName != "开源证券西安西大街证券营业部" || !first.IsTwoWay || first.StockCount != 3 || first.BuyStockCount != 3 || first.SellStockCount != 1 {
		t.Fatalf("unexpected first cross dept: %+v", first)
	}
	// Same-side multi-stock desk ranks after two-way desks.
	second := got[1]
	if second.OperateDeptName != "国泰海通成都天府大道营业部" || second.IsTwoWay || second.StockCount != 2 || second.BuyStockCount != 2 || second.SellStockCount != 0 {
		t.Fatalf("unexpected second cross dept: %+v", second)
	}
}

func TestAggregateLhbDeptCrossPreservesOppositeAmountsAndDedupsDualList(t *testing.T) {
	// Single-sided appearances with disclosed opposite-side amounts + dual-list duplicate row.
	rows := []lhbStockSeatsRow{
		{
			stock: lhbBillboardStock{StockCode: "000001", StockName: "A股"},
			buys: []models.LhbSeatItem{
				// Only appears on buy top-5, but disclosed both buy=1000万 and sell=900万 -> net +100万.
				{OperateDeptName: "营业部甲", SeatType: "游资", Buy: 1000e4, Sell: 900e4},
				// Appears on both buy and sell lists with identical full amounts -> must not double count.
				{OperateDeptName: "营业部乙", SeatType: "游资", Buy: 1200e4, Sell: 700e4},
			},
			sells: []models.LhbSeatItem{
				{OperateDeptName: "营业部乙", SeatType: "游资", Buy: 1200e4, Sell: 700e4},
			},
		},
		{
			stock: lhbBillboardStock{StockCode: "000002", StockName: "B股"},
			sells: []models.LhbSeatItem{
				// Only appears on sell top-5, but disclosed both buy=800万 and sell=1000万 -> net -200万.
				{OperateDeptName: "营业部甲", SeatType: "游资", Buy: 800e4, Sell: 1000e4},
				{OperateDeptName: "营业部乙", SeatType: "游资", Buy: 300e4, Sell: 900e4},
			},
		},
	}

	got := aggregateLhbDeptCross(rows)
	if len(got) != 2 {
		t.Fatalf("expected 2 cross depts, got %d: %+v", len(got), got)
	}
	byName := map[string]models.LhbDeptCrossActivity{}
	for _, item := range got {
		byName[item.OperateDeptName] = item
	}

	a := byName["营业部甲"]
	if a.TotalBuy != 1800e4 || a.TotalSell != 1900e4 || a.Net != -100e4 || !a.IsTwoWay || a.BuyStockCount != 2 || a.SellStockCount != 2 {
		t.Fatalf("营业部甲 opposite-side amounts miscalculated: %+v", a)
	}

	b := byName["营业部乙"]
	if b.TotalBuy != 1500e4 || b.TotalSell != 1600e4 || b.Net != -100e4 || !b.IsTwoWay {
		t.Fatalf("营业部乙 dual-list deduplication failed: %+v", b)
	}
}

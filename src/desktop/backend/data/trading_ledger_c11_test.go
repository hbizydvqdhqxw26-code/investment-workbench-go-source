package data

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"go-stock/backend/db"

	"gorm.io/gorm"
)

// 本文件守 C11（交易账）：只读查询不回写、证券身份一处、未估值可辨、FIFO 与费用一份实现。
// 行情用固定值注入，不联网；库是临时文件，不碰用户数据。

func tradingLedgerTestDB(t *testing.T) {
	t.Helper()
	db.Init(filepath.Join(os.TempDir(), "trading_ledger_c11_test.db"))
	if db.Dao == nil {
		t.Fatal("临时库初始化失败")
	}
	if err := db.Dao.AutoMigrate(&TradingRecord{}); err != nil {
		t.Fatalf("建表失败: %v", err)
	}
	if err := db.Dao.Session(&gorm.Session{AllowGlobalUpdate: true}).Unscoped().Delete(&TradingRecord{}).Error; err != nil {
		t.Fatalf("清表失败: %v", err)
	}
}

// tradingLedgerQuotes 固定行情：quotes 给现价/昨收，closes 的键是「代码|交易日」。
type tradingLedgerQuotes struct {
	quotes    map[string]tradingMarketPrice
	closes    map[string]float64
	quoteHits int
	closeHits int
}

func withTradingLedgerQuotes(t *testing.T, q *tradingLedgerQuotes) {
	t.Helper()
	prevQuote, prevClose := tradingLedgerQuoteFn, tradingLedgerCloseFn
	tradingLedgerQuoteFn = func(_ StockDataApi, apiCode string) tradingMarketPrice {
		q.quoteHits++
		if p, ok := q.quotes[apiCode]; ok {
			return p
		}
		return tradingMarketPrice{}
	}
	tradingLedgerCloseFn = func(_ StockDataApi, apiCode string, tradingTime time.Time) (float64, bool) {
		q.closeHits++
		if p, ok := q.closes[apiCode+"|"+tradingTime.Format("2006-01-02")]; ok {
			return p, true
		}
		return 0, false
	}
	t.Cleanup(func() { tradingLedgerQuoteFn, tradingLedgerCloseFn = prevQuote, prevClose })
}

func tradingLedgerInsert(t *testing.T, r TradingRecord) TradingRecord {
	t.Helper()
	if err := db.Dao.Create(&r).Error; err != nil {
		t.Fatalf("写入交易记录失败: %v", err)
	}
	return r
}

func tradingLedgerListItem(t *testing.T, id uint) TradingRecordItem {
	t.Helper()
	page, err := NewStockDataApi().GetTradingRecordList(TradingRecordListQuery{Page: 1, PageSize: 100})
	if err != nil {
		t.Fatalf("列表查询失败: %v", err)
	}
	for _, item := range page.List {
		if item.ID == id {
			return item
		}
	}
	t.Fatalf("列表里没有记录 id=%d", id)
	return TradingRecordItem{}
}

func tradingLedgerStats(t *testing.T) *TradingRecordStatistics {
	t.Helper()
	stats, err := NewStockDataApi().GetTradingRecordStatistics()
	if err != nil {
		t.Fatalf("统计失败: %v", err)
	}
	return stats
}

// 反例二：同一证券三种写法是同一身份，能互相平仓；原始写法保留可查。
func TestTradingLedgerIdentitySameSecurity(t *testing.T) {
	for _, c := range []struct{ raw, market, want string }{
		{"000001", "", "sz000001"},
		{"300750", "", "sz300750"},
		{"920982", "", "bj920982"},
		{"000001.SZ", "", "sz000001"},
		{"sz000001", "", "sz000001"},
		{"600000 - 浦发银行", "", "sh600000"},
		{"00700", "港股", "hk00700"},
	} {
		if got, ok := tradingLedgerCode(c.raw, c.market); !ok || got != c.want {
			t.Fatalf("tradingLedgerCode(%q,%q) = %q,%v，期望 %q", c.raw, c.market, got, ok, c.want)
		}
	}

	tradingLedgerTestDB(t)
	withTradingLedgerQuotes(t, &tradingLedgerQuotes{
		quotes: map[string]tradingMarketPrice{"sz000001": {Price: 11, PreClose: 11, Ok: true}},
	})
	rows := []TradingRecord{
		{StockCode: "000001.SZ", StockName: "平安银行", Direction: "买入", Price: 10, Volume: 100,
			TradingTime: time.Date(2026, 1, 5, 10, 0, 0, 0, time.Local)},
		{StockCode: "sz000001", StockName: "平安银行", Direction: "卖出", Price: 11, Volume: 100,
			TradingTime: time.Date(2026, 1, 6, 10, 0, 0, 0, time.Local)},
	}
	for i := range rows {
		rows[i] = tradingLedgerInsert(t, rows[i])
	}
	sell := tradingLedgerListItem(t, rows[1].ID)
	if sell.ProfitAmount != 100 {
		t.Fatalf("卖出已实现盈亏 = %.2f，期望 100（1,100 收入 - 1,000 成本）", sell.ProfitAmount)
	}
	stats := tradingLedgerStats(t)
	if stats.StockCount != 0 {
		t.Fatalf("持股票数 = %d，期望 0（三种写法是同一证券，应已平仓）", stats.StockCount)
	}
	if stats.TotalSellAmount != 1100 {
		t.Fatalf("卖出收入 = %.2f，期望 1,100", stats.TotalSellAmount)
	}
	if stats.HoldingsAmount != 0 {
		t.Fatalf("剩余持仓成本 = %.2f，期望 0", stats.HoldingsAmount)
	}

	// 原始写法保留在 StockCode 上，可追溯
	page, err := NewStockDataApi().GetTradingRecordList(TradingRecordListQuery{Page: 1, PageSize: 100})
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, item := range page.List {
		seen[item.StockCode] = true
	}
	for _, raw := range []string{"000001.SZ", "sz000001"} {
		if !seen[raw] {
			t.Fatalf("原始写法 %q 被改写，列表里找不到", raw)
		}
	}
}

// 反例三：缺报价的持仓不按 0 计入市值，也不出现 −100%；补回报价恢复完整估值。
func TestTradingLedgerValuationStates(t *testing.T) {
	tradingLedgerTestDB(t)
	q := &tradingLedgerQuotes{quotes: map[string]tradingMarketPrice{}}
	withTradingLedgerQuotes(t, q)
	day := time.Date(2026, 1, 5, 10, 0, 0, 0, time.Local)
	tradingLedgerInsert(t, TradingRecord{StockCode: "000001", StockName: "平安银行", Direction: "买入", Price: 10, Volume: 100, TradingTime: day})
	tradingLedgerInsert(t, TradingRecord{StockCode: "600000", StockName: "浦发银行", Direction: "买入", Price: 8, Volume: 100, TradingTime: day})

	// 全缺
	stats := tradingLedgerStats(t)
	if stats.Valuation.State != TradingValuationUnavailable {
		t.Fatalf("全缺报价 state = %q，期望 unavailable", stats.Valuation.State)
	}
	if stats.Valuation.CurrentValueKnown || stats.Valuation.ProfitRateKnown || stats.Valuation.TotalProfitKnown {
		t.Fatalf("全缺报价仍标数值可用：%+v", stats.Valuation)
	}
	if stats.ProfitRate != 0 || stats.CurrentValue != 0 {
		t.Fatalf("全缺报价市值/收益率 = %.2f/%.2f，期望未知（0 且状态 unavailable），不是 −100%%", stats.CurrentValue, stats.ProfitRate)
	}
	if stats.Valuation.UnpricedCount != 2 || len(stats.Valuation.UnpricedCodes) != 2 {
		t.Fatalf("未估值范围 = %+v，期望两只都点名", stats.Valuation)
	}
	if stats.Valuation.UnvaluedHoldingsCost != 1800 {
		t.Fatalf("未估值成本 = %.2f，期望 1,800", stats.Valuation.UnvaluedHoldingsCost)
	}

	// 部分缺
	q.quotes["sz000001"] = tradingMarketPrice{Price: 11, PreClose: 10, Ok: true}
	stats = tradingLedgerStats(t)
	if stats.Valuation.State != TradingValuationPartial {
		t.Fatalf("部分缺 state = %q，期望 partial", stats.Valuation.State)
	}
	if stats.CurrentValue != 1100 || stats.Valuation.ValuedHoldingsCost != 1000 {
		t.Fatalf("已估值市值/成本 = %.2f/%.2f，期望 1,100/1,000", stats.CurrentValue, stats.Valuation.ValuedHoldingsCost)
	}
	if stats.Valuation.TotalProfitKnown || stats.Valuation.UnpricedCount != 1 || stats.Valuation.UnpricedCodes[0] != "600000" {
		t.Fatalf("部分缺的估值范围 = %+v，期望只点名 600000 且总盈亏不可用", stats.Valuation)
	}
	if stats.UnrealizedProfit != 100 {
		t.Fatalf("已估值未实现盈亏 = %.2f，期望 100", stats.UnrealizedProfit)
	}

	// 全部补齐
	q.quotes["sh600000"] = tradingMarketPrice{Price: 8, PreClose: 8, Ok: true}
	stats = tradingLedgerStats(t)
	if stats.Valuation.State != TradingValuationOK || !stats.Valuation.TotalProfitKnown || !stats.Valuation.ProfitRateKnown {
		t.Fatalf("补齐后 state = %+v，期望 ok 且数值可用", stats.Valuation)
	}
	if stats.CurrentValue != 1900 || stats.TotalProfit != 100 {
		t.Fatalf("补齐后市值/总盈亏 = %.2f/%.2f，期望 1,900/100", stats.CurrentValue, stats.TotalProfit)
	}

	// 有效的 0 仍按 0 保留：报价等于成本时盈亏就是 0，不是未知
	q.quotes["sz000001"] = tradingMarketPrice{Price: 10, PreClose: 10, Ok: true}
	stats = tradingLedgerStats(t)
	if stats.Valuation.State != TradingValuationOK || stats.Valuation.UnpricedCount != 0 {
		t.Fatalf("0 盈亏被当成缺报价：%+v", stats.Valuation)
	}
	if stats.UnrealizedProfit != 0 || !stats.Valuation.ProfitRateKnown || !stats.Valuation.TotalProfitKnown {
		t.Fatalf("有效 0 盈亏 = %.2f（rate known=%v），期望按 0 保留且可用", stats.UnrealizedProfit, stats.Valuation.ProfitRateKnown)
	}
}

// 反例四：明细与总账同一份 FIFO 与费用分摊；三组场景在部分卖出与清仓两个时点都能对上。
func TestTradingLedgerFeeReconcile(t *testing.T) {
	sumRows := func(t *testing.T) float64 {
		t.Helper()
		page, err := NewStockDataApi().GetTradingRecordList(TradingRecordListQuery{Page: 1, PageSize: 100})
		if err != nil {
			t.Fatalf("列表失败: %v", err)
		}
		total := 0.0
		for _, item := range page.List {
			total += item.ProfitAmount
		}
		return total
	}
	near := func(got, want float64) bool {
		d := got - want
		return d < 0.005 && d > -0.005
	}
	d := func(day int) time.Time { return time.Date(2026, 1, day, 10, 0, 0, 0, time.Local) }

	// 场景 A：10 元买 100、11 元全卖，买卖各 5 元
	tradingLedgerTestDB(t)
	withTradingLedgerQuotes(t, &tradingLedgerQuotes{quotes: map[string]tradingMarketPrice{}})
	tradingLedgerInsert(t, TradingRecord{StockCode: "600000", StockName: "浦发银行", Direction: "买入", Price: 10, Volume: 100, Fee: 5, TradingTime: d(5)})
	tradingLedgerInsert(t, TradingRecord{StockCode: "600000", StockName: "浦发银行", Direction: "卖出", Price: 11, Volume: 100, Fee: 5, TradingTime: d(6)})
	if got := sumRows(t); !near(got, 90) {
		t.Fatalf("场景A 明细合计 = %.2f，期望 90", got)
	}
	if stats := tradingLedgerStats(t); !near(stats.TotalProfit, 90) || !near(stats.TotalFee, 10) {
		t.Fatalf("场景A 总账 = %.2f（费用 %.2f），期望 90（费用 10）", stats.TotalProfit, stats.TotalFee)
	}

	// 场景 B：一次买入分两次卖出，逐时点对账
	tradingLedgerTestDB(t)
	// 同一估值时点：现价与交易日收盘都取 11 元，明细行与总账才可比
	q := &tradingLedgerQuotes{
		quotes: map[string]tradingMarketPrice{"sh600000": {Price: 11, PreClose: 10, Ok: true}},
		closes: map[string]float64{"sh600000|2026-01-05": 11},
	}
	withTradingLedgerQuotes(t, q)
	tradingLedgerInsert(t, TradingRecord{StockCode: "600000", StockName: "浦发银行", Direction: "买入", Price: 10, Volume: 100, Fee: 10, TradingTime: d(5)})
	tradingLedgerInsert(t, TradingRecord{StockCode: "600000", StockName: "浦发银行", Direction: "卖出", Price: 11, Volume: 40, Fee: 4, TradingTime: d(6)})
	// 部分卖出后：卖出已实现 440−400−4（已卖份额买入费）−4 = 32；剩余 60 股按现价 11：600−600−6 = −6？
	// 剩余 60 股成本 600，分摊买入费 6，市值 660 → 未实现 54。明细 = 32 + 54 = 86，总账同。
	if got, want := sumRows(t), 86.0; !near(got, want) {
		t.Fatalf("场景B 部分卖出明细合计 = %.2f，期望 %.2f", got, want)
	}
	if stats := tradingLedgerStats(t); !near(stats.TotalProfit, 86) {
		t.Fatalf("场景B 部分卖出总账 = %.2f，期望 86", stats.TotalProfit)
	}
	tradingLedgerInsert(t, TradingRecord{StockCode: "600000", StockName: "浦发银行", Direction: "卖出", Price: 12, Volume: 60, Fee: 6, TradingTime: d(7)})
	// 清仓：32 + (720−600−6−6)=108 → 140；累计费用 10+4+6=20
	if got := sumRows(t); !near(got, 140) {
		t.Fatalf("场景B 清仓明细合计 = %.2f，期望 140", got)
	}
	if stats := tradingLedgerStats(t); !near(stats.TotalProfit, 140) || !near(stats.TotalFee, 20) {
		t.Fatalf("场景B 清仓总账 = %.2f（费用 %.2f），期望 140（费用 20）", stats.TotalProfit, stats.TotalFee)
	}

	// 场景 C：两次买入跨批次卖出
	tradingLedgerTestDB(t)
	q = &tradingLedgerQuotes{
		quotes: map[string]tradingMarketPrice{"sh600000": {Price: 13, PreClose: 13, Ok: true}},
		closes: map[string]float64{"sh600000|2026-01-05": 13, "sh600000|2026-01-06": 13},
	}
	withTradingLedgerQuotes(t, q)
	tradingLedgerInsert(t, TradingRecord{StockCode: "600000", StockName: "浦发银行", Direction: "买入", Price: 10, Volume: 100, Fee: 10, TradingTime: d(5)})
	tradingLedgerInsert(t, TradingRecord{StockCode: "600000", StockName: "浦发银行", Direction: "买入", Price: 12, Volume: 100, Fee: 20, TradingTime: d(6)})
	tradingLedgerInsert(t, TradingRecord{StockCode: "600000", StockName: "浦发银行", Direction: "卖出", Price: 13, Volume: 150, Fee: 15, TradingTime: d(7)})
	// 卖出：1,000+600 成本、10+10 买入费、15 卖费 → 1,950−1,600−20−15 = 315
	// 剩余 50 股（第二笔）：成本 600、分摊费 10、市值 650 → 40
	if got := sumRows(t); !near(got, 355) {
		t.Fatalf("场景C 明细合计 = %.2f，期望 355", got)
	}
	stats := tradingLedgerStats(t)
	if !near(stats.TotalProfit, 355) || !near(stats.RealizedProfit, 315) || !near(stats.UnrealizedProfit, 40) {
		t.Fatalf("场景C 总账 = 总 %.2f / 已实现 %.2f / 未实现 %.2f，期望 355/315/40",
			stats.TotalProfit, stats.RealizedProfit, stats.UnrealizedProfit)
	}
	if !near(stats.TotalFee, 45) {
		t.Fatalf("场景C 累计费用 = %.2f，期望 45（10+20+15，各计一次）", stats.TotalFee)
	}
}

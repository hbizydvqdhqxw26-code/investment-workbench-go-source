//go:build live

package market

import (
	"context"
	"testing"
	"time"
)

// 联网验收（FR-06）：真实 trends2 分时里，指数与两市成交额都要能取到前一交易日同一时刻。
// trends2 主域偶发 EOF 时兜底域只回当日一根，用例重试三次，避免把源的瞬时抖动记成代码缺陷。
//
//	go test -tags live ./backend/market -run TestMarketTrendPrevSameTimeLive -count=1 -v
func TestMarketTrendPrevSameTimeLive(t *testing.T) {
	trend := fetchTrendWithRetry(t)
	if trend.Error != "" {
		t.Fatalf("大盘分时取数报错：%s", trend.Error)
	}
	if trend.Amount.PrevDate == "" || trend.Amount.PrevAtNow <= 0 || trend.Amount.LastTime == "" {
		t.Fatalf("两市成交额没有昨日同期：prev_date=%q prev_at_now=%v last_time=%q", trend.Amount.PrevDate, trend.Amount.PrevAtNow, trend.Amount.LastTime)
	}
	sh := findIndex(trend, "sh000001")
	if sh == nil {
		t.Fatal("大盘分时里没有上证指数")
	}
	if sh.PrevDate == "" || sh.PrevAtNow == nil || sh.PrevAtNowTime == "" {
		t.Fatalf("上证指数没有前一交易日同一时刻：prev_date=%q prev_at_now=%v at=%q", sh.PrevDate, sh.PrevAtNow, sh.PrevAtNowTime)
	}
	if sh.PrevChangePctAtNow == nil {
		t.Fatalf("上证指数没有前一交易日同一时刻涨幅（分时不足三日）：prev_date=%q", sh.PrevDate)
	}
	t.Logf("成交额 %s 同期 %v（昨日 %s %s），上证 %s 同期涨幅 %.2f%%（昨收基准 %s）",
		trend.Amount.TodayDate, trend.Amount.PrevAtNow, trend.Amount.PrevDate, trend.Amount.LastTime,
		sh.PrevAtNowTime, *sh.PrevChangePctAtNow, sh.PrevDate)
}

// fetchTrendWithRetry 最多取三次，拿到带前一交易日同一时刻涨幅的上证数据为止。
func fetchTrendWithRetry(t *testing.T) MarketTrend {
	t.Helper()
	var trend MarketTrend
	for attempt := 1; attempt <= 3; attempt++ {
		trend = liveTrend(t)
		sh := findIndex(trend, "sh000001")
		if trend.Error == "" && sh != nil && sh.PrevChangePctAtNow != nil {
			return trend
		}
		if attempt < 3 {
			t.Logf("第 %d 次取数未齐（error=%q），2 秒后重试", attempt, trend.Error)
			time.Sleep(2 * time.Second)
		}
	}
	return trend
}

func findIndex(trend MarketTrend, code string) *IndexTrend {
	for i := range trend.Indices {
		if trend.Indices[i].Code == code {
			return &trend.Indices[i]
		}
	}
	return nil
}

// liveTrend 用腾讯分时现取上证与深证综指，按大盘温度的算法组出一屏（只为联网验收）。
func liveTrend(t *testing.T) MarketTrend {
	t.Helper()
	ctx := context.Background()
	sh, err := FetchTencentMinutes(ctx, "sh000001", 3)
	if err != nil {
		return MarketTrend{Error: err.Error()}
	}
	sz, err := FetchTencentMinutes(ctx, "sz399106", 3)
	if err != nil {
		return MarketTrend{Error: err.Error()}
	}
	it, err := IndexTrendFrom(sh, TrendProviderTencent)
	if err != nil {
		return MarketTrend{Error: err.Error()}
	}
	out := MarketTrend{Indices: []IndexTrend{it}}
	out.Amount, err = TwoMarketAmountTrend(sh, sz, TrendProviderTencent)
	if err != nil {
		out.Error = err.Error()
	}
	return out
}

package data

import (
	"context"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market/egress"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"go-stock/backend/db"
	"go-stock/backend/models"
	"go-stock/backend/testsupport"
)

func TestFuturesPositionApi_GetFuturesPositionTrend(t *testing.T) {
	testsupport.RequireNetworkDB(t)

	api := NewFuturesPositionApi()
	main := api.GetMainContract("IF")
	if main == "" {
		t.Log("GetMainContract(IF) returned empty (network may be blocked), skip")
	}
	t.Logf("IF 主力合约: %s", main)

	resp := api.GetFuturesPositionTrend("沪深300", "", 10)
	if resp == nil || len(resp.Rows) == 0 {
		t.Fatalf("GetFuturesPositionTrend(IF) returned empty, resp=%v", resp)
	}
	t.Logf("品种=%s 合约=%s 源=%s 指数=%s 行数=%d", resp.Variety, resp.ContractCode, resp.Source, resp.IndexCode, len(resp.Rows))
	last := resp.Rows[len(resp.Rows)-1]
	t.Logf("最新: %+v", last)
	if last.NetPosition != last.LongPosition-last.ShortPosition {
		t.Fatalf("净持仓校验失败: %d != %d - %d", last.NetPosition, last.LongPosition, last.ShortPosition)
	}
}

func TestFuturesPositionApi_CffexRank(t *testing.T) {
	testsupport.RequireNetworkDB(t)

	api := NewFuturesPositionApi()
	ranks := api.GetFuturesMemberRank("IM", "")
	if len(ranks) == 0 {
		t.Fatal("GetFuturesMemberRank(IM) returned empty")
	}
	t.Logf("中金所 IM 会员明细 %d 行, 第一行: %+v", len(ranks), ranks[0])
}

func TestFetchEastMoneyTrendStripsCSI300SpotForNonIF(t *testing.T) {
	const sampleBody = `{"success":true,"result":{"data":[{"TRADE_DATE":"2026-11-30 00:00:00","SETTLE_PRICE":5800.2,"TOTAL_LONG_POSITION":10000,"LP_CHANGE_TOTAL":100,"TOTAL_SHORT_POSITION":11000,"SP_CHANGE_TOTAL":-50,"NET_POSITION":-1000,"CLOSE_PRICE":3950.5,"CLOSE_PRICE_CHANGE":0.8,"BASIS":12.3}]}}`
	t.Cleanup(market.UseSourceGetter(func(context.Context, string, string) ([]byte, error) {
		return []byte(sampleBody), nil
	}))
	api := NewFuturesPositionApi()
	ifResp := api.fetchEastMoneyTrend(futuresVarietyMeta{code: "IF", name: "沪深300", indexCode: "sh000300"}, "IF2612", 1)
	if ifResp == nil || len(ifResp.Rows) != 1 || ifResp.Rows[0].IndexClose != 3950.5 || ifResp.Rows[0].Basis != 12.3 {
		t.Fatalf("IF should retain CSI300 spot & basis, got %+v", ifResp)
	}
	for _, tc := range []futuresVarietyMeta{
		{code: "IH", name: "上证50", indexCode: "sh000016"},
		{code: "IC", name: "中证500", indexCode: "sh000905"},
		{code: "IM", name: "中证1000", indexCode: "sh000852"},
	} {
		resp := api.fetchEastMoneyTrend(tc, tc.code+"2612", 1)
		if resp == nil || len(resp.Rows) != 1 {
			t.Fatalf("%s returned empty: %+v", tc.code, resp)
		}
		row := resp.Rows[0]
		if row.IndexClose != 0 || row.IndexChange != 0 || row.Basis != 0 {
			t.Fatalf("%s leaked CSI300 spot/basis: %+v", tc.code, row)
		}
	}
}

func TestCffexW2OfficialChanges(t *testing.T) {
	// Two rank rows on main contract IF2612 (total vol 180) plus a smaller IF2701 row (vol 10).
	// Identical positions across 2 days ensure official rec[8]/rec[11] sums (5, -5) are used rather than adjacent-day diffs (0, 0).
	body := "a,b,c,d,e,f,g,h,i,j,k,l\na,b,c,d,e,f,g,h,i,j,k,l\n" +
		"20261130,IF2612,1,A,100,1,B,100,7,C,150,-9\n" +
		"20261130,IF2612,2,D,80,1,E,200,-2,F,300,4\n" +
		"20261130,IF2701,1,G,10,1,H,999,99,I,999,99\n"
	t.Cleanup(egress.UseTransport(marketTestTransport(func(req *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Request: req, Body: io.NopCloser(strings.NewReader(body))}, nil
	})))
	got := (&FuturesPositionApi{}).fetchCffexTrend(futuresVarietyMeta{code: "IF"}, "", 2)
	if got == nil || len(got.Rows) != 2 {
		t.Fatalf("%+v", got)
	}
	for _, r := range got.Rows {
		if r.LongChange != 5 || r.ShortChange != -5 || r.LongPosition != 300 || r.ShortPosition != 450 {
			t.Fatalf("%+v", r)
		}
	}
}

// 桌面 stock.db 由 gorm 建表；共用的 capability 写法写进去后，桌面模型照常读回。
func TestArchiveFuturesPositionsWritesDesktopTable(t *testing.T) {
	testsupport.TempDB(t)
	if err := db.Dao.AutoMigrate(&models.FuturesPositionDaily{}); err != nil {
		t.Fatal(err)
	}
	futuresMainContractCache.mu.Lock()
	futuresMainContractCache.m = map[string]mainContractCacheEntry{}
	futuresMainContractCache.mu.Unlock()
	t.Cleanup(market.UseSourceGetter(func(_ context.Context, endpoint, _ string) ([]byte, error) {
		if strings.Contains(endpoint, "RPT_FUTU_POSITIONCODE") {
			if strings.Contains(endpoint, "%22IF%22") {
				return []byte(`{"success":true,"result":{"data":[{"SECURITY_CODE":"IF2612"}]}}`), nil
			}
			return []byte(`{"success":true,"result":{"data":[]}}`), nil
		}
		return []byte(`{"success":true,"result":{"data":[{"TRADE_DATE":"2026-12-04 00:00:00","SETTLE_PRICE":3900,"TOTAL_LONG_POSITION":100,"TOTAL_SHORT_POSITION":120,"NET_POSITION":-20,"CLOSE_PRICE":3910,"BASIS":10}]}}`), nil
	}))
	res := NewFuturesPositionApi().ArchiveFuturesPositions()
	if res.Rows["IF"] != 1 || len(res.Errors) != 3 {
		t.Fatalf("IF 应归档 1 行，其余品种报未取到主力：%+v", res)
	}
	var rows []models.FuturesPositionDaily
	if err := db.Dao.Find(&rows).Error; err != nil || len(rows) != 1 {
		t.Fatalf("读回：%+v %v", rows, err)
	}
	r := rows[0]
	if r.Contract != "IF2612" || r.Variety != "IF" || !r.MainObserved || r.NetPosition == nil || *r.NetPosition != -20 ||
		r.Basis == nil || *r.Basis != 10 || r.FirstSeenAt.IsZero() || r.UpdatedAt.IsZero() {
		t.Fatalf("桌面模型读回不全：%+v", r)
	}
}

package lhb

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
)

// TestClassifyLhbSeat 席位类型识别（龙虎榜全称带"股份有限公司"，须归一化后匹配标准名录的简写席位）。
func TestClassifyLhbSeat(t *testing.T) {
	cases := []struct {
		dept string
		typ  string
		hm   string
	}{
		{"机构专用", "机构", ""},
		{"沪股通专用", "北向资金", ""},
		{"华鑫证券有限责任公司上海分公司", "游资", "炒股养家"}, // 名录中同时属于养家席位与量化席位，游资优先
		{"中国银河证券股份有限公司绍兴证券营业部", "游资", "赵老哥"},
		{"国泰君安证券股份有限公司上海江苏路证券营业部", "游资", "章盟主"},
		{"东方财富证券股份有限公司拉萨团结路第二证券营业部", "散户", "拉萨天团(散户集中营)"},
		{"华泰证券股份有限公司总部", "量化", "量化"},
		{"某不知名证券营业部", "营业部", ""},
	}
	for _, c := range cases {
		typ, hm := classifyLhbSeat(c.dept)
		if typ != c.typ || hm != c.hm {
			t.Errorf("classifyLhbSeat(%s) = (%s,%s), want (%s,%s)", c.dept, typ, hm, c.typ, c.hm)
		}
	}

	// 游资画像字段（tier/style/riskLevel）
	if entry := lookupHotMoneySeat("国泰君安证券股份有限公司上海江苏路证券营业部"); entry == nil || entry.tier == "" || entry.style == "" {
		t.Errorf("lookupHotMoneySeat 画像字段缺失: %+v", entry)
	}

}

// TestNormalizeRemoteSeatURL 验证 GitHub blob 链接自动转 raw
func TestNormalizeRemoteSeatURL(t *testing.T) {
	cases := []struct{ in, want string }{
		{"https://gh-proxy.com/https://github.com/example-org/seats-repo/blob/dev/data/hot_money_seats.json",
			"https://gh-proxy.com/https://raw.githubusercontent.com/example-org/seats-repo/dev/data/hot_money_seats.json"},
		{"https://github.com/a/b/blob/main/c.json",
			"https://raw.githubusercontent.com/a/b/main/c.json"},
		{"https://gh-proxy.com/https://raw.githubusercontent.com/a/b/main/c.json",
			"https://gh-proxy.com/https://raw.githubusercontent.com/a/b/main/c.json"}, // 已是 raw 不变
		{"https://example.com/seats.json", "https://example.com/seats.json"}, // 非 GitHub 不变
		{"", ""},
	}
	for _, c := range cases {
		if got := normalizeRemoteSeatURL(c.in); got != c.want {
			t.Errorf("normalizeRemoteSeatURL(%s) = %s, want %s", c.in, got, c.want)
		}
	}
}

// TestHotMoneySeatsSeversLegacyGoStockRemoteURL 验证内置种子已清空旧 go-stock 远端地址，且兼容跳过老磁盘残留地址。
func TestHotMoneySeatsSeversLegacyGoStockRemoteURL(t *testing.T) {
	seed := builtinHotMoneySeatsSeed()
	if seed.RemoteURL != "" {
		t.Fatalf("内置游资名录种子不得自带旧远端 URL，实际 %q", seed.RemoteURL)
	}
	legacyURL := "https://gh-proxy.com/https://github.com/ArvinLovegood/go-stock/blob/dev/data/hot_money_seats.json"
	if !isLegacyGoStockSeatURL(legacyURL) {
		t.Fatalf("应识别旧 go-stock 地址：%s", legacyURL)
	}
	if isLegacyGoStockSeatURL("https://example.com/custom-seats.json") {
		t.Fatal("不应拦截用户自有远程名录 URL")
	}
	if err := RefreshHotMoneySeats(context.Background(), legacyURL); err == nil {
		t.Fatal("RefreshHotMoneySeats 必须拒绝旧 go-stock 地址，不得发起网络请求")
	}
}

// TestHotMoneySeatsExternalFile 验证外置 JSON 名录（新标准格式）加载与匹配
func TestHotMoneySeatsExternalFile(t *testing.T) {
	idx := loadHotMoneySeatIndex()
	if len(idx) == 0 {
		t.Fatal("游资名录索引为空")
	}
	// 测试不配置名录文件，用内置种子（同为新标准格式）
	if entry := lookupHotMoneySeat("中国银河证券股份有限公司绍兴证券营业部"); entry == nil || entry.category != "游资" || entry.name != "赵老哥" {
		t.Errorf("lookupHotMoneySeat(银河绍兴) = %+v, want 游资 赵老哥", entry)
	}
	t.Logf("当前生效游资名录索引条目数: %d", len(idx))
}

// TestLiveRankDecodesOnlyResultData 回包缺 result.data 是失败，空数组才是「当日无记录」。
func TestLiveRankDecodesOnlyResultData(t *testing.T) {
	rows, err := decodeRank([]byte(`{"result":{"data":[{"SECUCODE":"600519.SH","SECURITY_CODE":"600519","BILLBOARD_NET_AMT":123.5,"EXPLANATION":"日涨幅偏离值达7%"}]}}`))
	if err != nil || len(rows) != 1 || rows[0].SECUCODE != "600519.SH" || rows[0].BILLBOARDNETAMT != 123.5 || rows[0].EXPLANATION != "日涨幅偏离值达7%" {
		t.Fatalf("rows=%+v err=%v", rows, err)
	}
	for _, raw := range []string{`{"result":{"data":null}}`, `{"result":null,"success":false}`, `{}`, `[]`} {
		if rows, err := decodeRank([]byte(raw)); err == nil || rows != nil {
			t.Errorf("%s accepted: %+v", raw, rows)
		}
	}
	if rows, err := decodeRank([]byte(`{"result":{"data":[]}}`)); err != nil || rows == nil || len(rows) != 0 {
		t.Fatalf("empty day: %+v / %v", rows, err)
	}
}

// TestLiveSeatsReportsFailedSide 任一方向请求失败要报错：席位表不全时不能当作「未上榜」。
func TestLiveSeatsReportsFailedSide(t *testing.T) {
	t.Cleanup(market.UseSourceGetter(func(_ context.Context, endpoint, _ string) ([]byte, error) {
		if strings.Contains(endpoint, "RPT_BILLBOARD_DAILYDETAILSSELL") {
			return nil, errors.New("connection reset")
		}
		return []byte(`{"result":{"data":[{"OPERATEDEPT_NAME":"机构专用","BUY":1000000,"SELL":0,"NET":1000000,"EXPLANATION":"日涨幅偏离值达7%","CLOSE_PRICE":10.5}]}}`), nil
	}))
	detail, err := LiveSeats(context.Background(), "sh600077", "2026-12-03")
	if err == nil || detail == nil || len(detail.BuySeats) != 1 || detail.BuySeats[0].SeatType != "机构" ||
		detail.StockCode != "600077" || detail.Explanation != "日涨幅偏离值达7%" {
		t.Fatalf("detail=%+v err=%v", detail, err)
	}
}

// TestLiveSummaryFailsWhenBillboardUnavailable 榜单取不到不能汇总成「当日无人上榜」。
func TestLiveSummaryFailsWhenBillboardUnavailable(t *testing.T) {
	t.Cleanup(market.UseSourceGetter(func(context.Context, string, string) ([]byte, error) {
		return nil, errors.New("HTTP 502")
	}))
	if summary, err := LiveSummary(context.Background(), "2026-12-02"); err == nil || summary != nil {
		t.Fatalf("summary=%+v err=%v", summary, err)
	}
}

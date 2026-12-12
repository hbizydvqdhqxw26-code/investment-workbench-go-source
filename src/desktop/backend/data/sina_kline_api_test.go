package data

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/logger"
	"go-stock/backend/testsupport"
)

func TestSinaKLineApi_GetDayKLine(t *testing.T) {
	testsupport.RequireNetworkDB(t)

	config := GetSettingConfig()
	api := NewSinaKLineApi(config)
	kLines := api.GetKLineData("600519.SH", "101", 10)
	if kLines == nil {
		t.Fatal("K 线源未返回数据")
	}
	logger.SugaredLogger.Infof("Sina 日K: 获取到 %d 条数据", len(*kLines))
	if len(*kLines) == 0 {
		t.Error("Sina 日K数据为空")
		return
	}
	first := (*kLines)[0]
	logger.SugaredLogger.Infof("Sina 日K首条: day=%s open=%s close=%s high=%s low=%s vol=%s",
		first.Day, first.Open, first.Close, first.High, first.Low, first.Volume)
	last := (*kLines)[len(*kLines)-1]
	logger.SugaredLogger.Infof("Sina 日K末条: day=%s open=%s close=%s high=%s low=%s vol=%s",
		last.Day, last.Open, last.Close, last.High, last.Low, last.Volume)

	todayStr := time.Now().Format("2006-01-02")
	if len(last.Day) >= 10 && last.Day[:10] == todayStr {
		t.Logf("✅ 末条数据是今天(%s)的实时K线", todayStr)
	} else {
		t.Logf("⚠️ 末条数据日期=%s, 今天=%s (可能非交易时段)", last.Day[:10], todayStr)
	}
}

func TestSinaKLineApi_TodayKLineAllPeriods(t *testing.T) {
	testsupport.RequireNetworkDB(t)

	config := GetSettingConfig()
	api := NewSinaKLineApi(config)
	periods := []struct {
		klt   string
		label string
	}{
		{"101", "日线"}, {"102", "周线"},
	}
	for _, p := range periods {
		t.Run(p.label, func(t *testing.T) {
			data := api.GetKLineData("600519.SH", p.klt, 10)
			if data == nil || len(*data) == 0 {
				t.Errorf("[%s] 无数据", p.label)
				return
			}
			last := (*data)[len(*data)-1]
			t.Logf("[%s] klt=%s 末条: day=%s close=%s vol=%s",
				p.label, p.klt, last.Day, last.Close, last.Volume)
			todayStr := time.Now().Format("2006-01-02")
			if len(last.Day) >= 10 && last.Day[:10] == todayStr {
				fmt.Printf("  ✅ %s 包含今日数据\n", p.label)
			}
		})
	}
}

func TestSinaKLineApi_Get5MinKLine(t *testing.T) {
	testsupport.RequireNetworkDB(t)

	config := GetSettingConfig()
	api := NewSinaKLineApi(config)
	kLines := api.GetKLineData("000001.SZ", "5", 10)
	if kLines == nil {
		t.Fatal("K 线源未返回数据")
	}
	logger.SugaredLogger.Infof("Sina 5分钟K: 获取到 %d 条数据", len(*kLines))
	if len(*kLines) == 0 {
		t.Error("Sina 5分钟K数据为空")
	}
}

func TestTencentKLineApi_GetDayKLine(t *testing.T) {
	testsupport.RequireNetworkDB(t)

	config := GetSettingConfig()
	api := NewTencentKLineApi(config)
	kLines := api.GetKLineData("600519.SH", "101", 10)
	if kLines == nil {
		t.Fatal("K 线源未返回数据")
	}
	logger.SugaredLogger.Infof("Tencent 日K: 获取到 %d 条数据", len(*kLines))
	if len(*kLines) == 0 {
		t.Error("Tencent 日K数据为空")
		return
	}
	first := (*kLines)[0]
	logger.SugaredLogger.Infof("Tencent 日K首条: day=%s open=%s close=%s high=%s low=%s vol=%s",
		first.Day, first.Open, first.Close, first.High, first.Low, first.Volume)
}

func TestTencentKLineApi_GetWeekKLine(t *testing.T) {
	testsupport.RequireNetworkDB(t)

	config := GetSettingConfig()
	api := NewTencentKLineApi(config)
	kLines := api.GetKLineData("600519.SH", "102", 10)
	if kLines == nil {
		t.Fatal("K 线源未返回数据")
	}
	logger.SugaredLogger.Infof("Tencent 周K: 获取到 %d 条数据", len(*kLines))
	if len(*kLines) == 0 {
		t.Error("Tencent 周K数据为空")
	}
}

func TestFetchKLineWithFallback(t *testing.T) {
	testsupport.RequireNetworkDB(t)

	result := FetchKLineWithFallback("600519.SH", "贵州茅台", "101", 10, "")
	if result == nil || result.Data == nil {
		t.Fatal("K 线回退链均未返回数据")
	}
	logger.SugaredLogger.Infof("Fallback 日K: source=%s, 数据条数=%d", result.Source, len(*result.Data))
	if len(*result.Data) == 0 {
		t.Error("Fallback 日K数据为空")
	}
	if result.Source == "" {
		t.Error("Fallback 未识别数据源")
	}
}

func TestKLineFallbackRetainsOnlyConfirmedEmpty(t *testing.T) {
	failed := func() *KLineSourceResult { return &KLineSourceResult{Source: "eastmoney"} }
	unavailable := func() *KLineSourceResult { return nil }
	empty := func() *KLineSourceResult {
		return &KLineSourceResult{Source: "sina", Data: &[]KLineData{}}
	}
	full := func() *KLineSourceResult {
		return &KLineSourceResult{Source: "tencent", Data: &[]KLineData{{Day: "2026-11-13"}}}
	}
	for _, test := range []struct {
		sources []func() *KLineSourceResult
		want    string
	}{
		{[]func() *KLineSourceResult{failed, unavailable}, "null"},
		{[]func() *KLineSourceResult{failed, empty, unavailable}, `{"data":[],"source":"sina"}`},
	} {
		got, err := json.Marshal(fetchKLineSources(test.sources))
		if err != nil || string(got) != test.want {
			t.Fatalf("reply = %s, err=%v, want %s", got, err, test.want)
		}
	}
	got := fetchKLineSources([]func() *KLineSourceResult{empty, failed, full})
	if got == nil || got.Source != "tencent" || len(*got.Data) != 1 {
		t.Fatalf("later full source did not replace empty reply: %+v", got)
	}
}

func TestSinaAndTencentKLineDistinguishEmptyAndFailure(t *testing.T) {
	for _, test := range []struct {
		body     string
		answered bool
	}{
		{`null`, false}, {`callback_xyz(null);`, false}, {`callback_xyz([]);`, true},
	} {
		api := &SinaKLineApi{client: marketTestClient(200, "application/javascript", test.body)}
		if got := api.GetKLineData("600519.SH", "101", 1); (got != nil) != test.answered || got != nil && len(*got) != 0 {
			t.Errorf("sina %s: %v", test.body, got)
		}
	}
	for _, test := range []struct {
		body     string
		answered bool
	}{
		{`{"code":0,"data":null}`, false},
		{`{"code":0,"data":{"sh600519":{}}}`, false},
		{`{"code":0,"data":{"sh000001":{"qfqday":[]}}}`, false},
		{`{"code":0,"data":{"sh600519":{"qfqday":[]}}}`, true},
	} {
		api := &TencentKLineApi{client: marketTestClient(200, "application/json", test.body)}
		if got := api.GetKLineData("600519.SH", "101", 1); (got != nil) != test.answered || got != nil && len(*got) != 0 {
			t.Errorf("tencent %s: %v", test.body, got)
		}
	}
}

func TestSinaDailyKLinePreservesSharesAndOptionalAmount(t *testing.T) {
	now := time.Date(2026, 11, 13, 15, 1, 0, 0, time.FixedZone("CST", 8*60*60))
	for _, amount := range []string{"", "0", "12500.25"} {
		fields := make([]string, 32)
		fields[1], fields[2], fields[3], fields[4], fields[5] = "10", "10", "10", "11", "9"
		fields[8], fields[9], fields[30] = "1250", amount, "2026-11-13"
		body := `var hq_str_sh600519="` + strings.Join(fields, ",") + `";`
		api := &SinaKLineApi{client: marketTestClient(200, "application/javascript", body)}
		rows := api.convertToKLineData([]SinaKLineItem{{Day: "2026-11-12", Volume: "1250"}}, "101")
		rows = api.appendTodayKLine(rows, "600519.SH", "101", now)
		if len(rows) != 2 {
			t.Fatalf("amount %q: got %d rows, want historical and current", amount, len(rows))
		}
		if rows[0].Volume != "1250" || rows[1].Volume != "1250" || rows[0].Amount != "" || rows[1].Amount != amount {
			t.Fatalf("amount %q: historical volume/amount %q/%q, current %q/%q", amount,
				rows[0].Volume, rows[0].Amount, rows[1].Volume, rows[1].Amount)
		}
	}
}

func TestTencentKLineReportsActualAdjustment(t *testing.T) {
	for _, test := range []struct {
		code, body, adjustment, close string
	}{
		{
			"sh600519",
			`{"code":0,"data":{"sh600519":{"qfqday":[["2026-11-13","1435.26","1435.26","1440","1400","41780"]],"day":[["2026-11-12","1440","1440","1450","1430","41000"]]}}}`,
			"qfq", "1435.26",
		},
		{
			"bj920489",
			`{"code":0,"data":{"bj920489":{"day":[["2026-11-13","9.80","9.88","10","9.70","21574"]]}}}`,
			"none", "9.88",
		},
	} {
		api := &TencentKLineApi{client: marketTestClient(200, "application/json", test.body)}
		got := api.getKLineResult(test.code, "101", 2)
		if got == nil || got.Source != "tencent" || got.Adjustment != test.adjustment || got.Data == nil || len(*got.Data) != 1 || (*got.Data)[0].Close != test.close {
			t.Fatalf("%s: got %+v, want one %s bar closing at %s", test.code, got, test.adjustment, test.close)
		}
	}
}

func TestTencentKLineDividendMetadataAndSTARVolume(t *testing.T) {
	// fqkline/get 的分红第七列是对象；数量沿用 market 腾讯日线单位样本。
	// 此为协议回归载荷，实网完整抓包受宿主网络限制，见 W1_BLOCKED.md。
	for _, tc := range []struct{ code, volume, want string }{
		{"sh688981", "60681953.000", "606819.53"},
		{"sh689009", "5329091.000", "53290.91"},
		{"sz000001", "1675812", "1675812"},
	} {
		for _, period := range []struct{ key, klt string }{{"day", "101"}, {"week", "102"}, {"month", "103"}} {
			for _, branch := range []string{period.key, "qfq" + period.key} {
				body := fmt.Sprintf(`{"code":0,"data":{"%s":{"%s":[["2026-11-30","10","11","12","9","%s",{"nd":"2026","fh":"10派1元"}],["2026-12-01","11","12","13","10","%s","999"]]}}}`, tc.code, branch, tc.volume, tc.volume)
				api := &TencentKLineApi{client: marketTestClient(200, "application/json", body)}
				got := api.getKLineResult(tc.code, period.klt, 2)
				if got == nil || got.Data == nil || len(*got.Data) != 2 {
					t.Fatalf("%s %s rejected dividend object: %+v", tc.code, branch, got)
				}
				for _, bar := range *got.Data {
					if bar.Volume != tc.want || bar.VolumeUnit != "hands" || bar.Amount != "" {
						t.Fatalf("%s %s: %+v", tc.code, branch, bar)
					}
				}
				if (*got.Data)[1].ChangePercent != "9.09" || (*got.Data)[1].Amplitude != "27.27" {
					t.Fatalf("price derivation changed: %+v", (*got.Data)[1])
				}
			}
		}
	}
}

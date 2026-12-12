package market

import (
	"testing"

	"github.com/tidwall/gjson"
)

// 小分时只认最新一日，价格无效记 null；缺昨收或没有有效价格不出图。
func TestSparkKeepsLatestDayAndNullPrices(t *testing.T) {
	v := func(x float64) *float64 { return &x }
	series := MinuteSeries{Code: "sz000001", PreClose: 12.40, Rows: []MinuteRow{
		{Date: "2026-11-16", Time: "15:00", Price: 12.40, Volume: v(9)},
		{Date: "2026-11-17", Time: "09:30", Price: 12.50, Volume: v(100)},
		{Date: "2026-11-17", Time: "09:31", Price: 0, Volume: v(0)},
	}}
	spark, err := SparkFrom(series, TrendProviderEastmoney)
	if err != nil || spark.Date != "2026-11-17" || len(spark.Points) != 2 || spark.Points[1].Price != nil || *spark.Points[0].Volume != 100 {
		t.Fatalf("spark=%+v err=%v", spark, err)
	}
	if _, err := SparkFrom(MinuteSeries{Code: "sh600519", Rows: series.Rows}, TrendProviderEastmoney); err == nil {
		t.Fatal("缺昨收不能出小分时")
	}
	if _, err := SparkFrom(MinuteSeries{Code: "sh600519", PreClose: 12.4, Rows: []MinuteRow{{Date: "2026-11-17", Time: "09:30"}}}, TrendProviderEastmoney); err == nil {
		t.Fatal("没有有效价格不能出小分时")
	}
}

func TestMinuteSecid(t *testing.T) {
	for code, want := range map[string]string{"sh600519": "1.600519", "sz000001": "0.000001", "bj830799": "0.830799", "sz399106": "0.399106"} {
		if got, ok := MinuteSecid(code); !ok || got != want {
			t.Fatalf("%s -> %s %v", code, got, ok)
		}
	}
	for _, bad := range []string{"", "600519", "hk00700"} {
		if _, ok := MinuteSecid(bad); ok {
			t.Fatalf("%q should be rejected", bad)
		}
	}
}

// 腾讯累计手数按相邻两分钟相减；累计倒退的那一分钟量留空，不补 0。
func TestTencentMinutesDifferenceCumulativeVolume(t *testing.T) {
	stock := gjson.Parse(`{"data":[{"date":"20261116","data":["0930 3.93 187 73491.00","0931 3.94 5069 2001422.00","0932 3.98 5069 2001422.00"]}],"qt":{"sz000521":{"4":"3.92","30":"20261116150000"}}}`)
	s, err := parseTencentMinutes(stock, "sz000521", 1)
	if err != nil || s.PreClose != 3.92 {
		t.Fatalf("series=%+v err=%v", s, err)
	}
	spark, err := SparkFrom(s, TrendProviderTencent)
	if err != nil || len(spark.Points) != 3 {
		t.Fatalf("spark=%+v err=%v", spark, err)
	}
	for i, want := range []float64{187, 4882, 0} {
		if spark.Points[i].Volume == nil || *spark.Points[i].Volume != want {
			t.Fatalf("point %d volume=%v want=%v", i, spark.Points[i].Volume, want)
		}
	}
	decreasing := gjson.Parse(`{"data":[{"date":"20261116","data":["0930 3.93 187","0931 3.94 100"]}],"qt":{"sz000521":{"4":"3.92","30":"20261116150000"}}}`)
	if s, err := parseTencentMinutes(decreasing, "sz000521", 1); err != nil || s.Rows[1].Volume != nil {
		t.Fatalf("累计量倒退那一分钟应留空：%+v err=%v", s.Rows, err)
	}
}

func TestTencentMinutesKeepPricesAfterBadPointWithoutInventingMinuteDeltas(t *testing.T) {
	raw := gjson.Parse(`{"data":[{"date":"20261116","data":[
		"0930 3.93 100 400","0930 3.93 100 400","bad row",
		"0932 3.98 300 1190","0933 4.00 350 1390","0934 4.01","0935 4.02 450 1791","0936 4.03 500 1993"
	]}]}`)
	s, err := parseTencentMinutes(raw, "sz000521", 1)
	if err != nil || len(s.Rows) != 6 || s.Rows[2].Time != "09:33" || s.Rows[3].Price != 4.01 ||
		s.Rows[5].Time != "09:36" {
		t.Fatalf("一个异常分钟之后的合法价格应继续保留：%+v err=%v", s.Rows, err)
	}
	for _, i := range []int{1, 3, 4} {
		if r := s.Rows[i]; r.Volume != nil || r.Amount != nil {
			t.Fatalf("缺口跨分钟累计不得冒充当前分钟增量：%+v", r)
		}
	}
	for i, want := range map[int]float64{2: 200, 5: 202} {
		if r := s.Rows[i]; r.Volume == nil || *r.Volume != 50 || r.Amount == nil || *r.Amount != want {
			t.Fatalf("再次具备相邻累计值后应恢复增量：row=%+v want=%v", r, want)
		}
	}
}

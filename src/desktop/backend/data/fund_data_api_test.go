package data

import (
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market/egress"
	"go-stock/backend/db"
	"go-stock/backend/testsupport"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestCrawlFundBasic(t *testing.T) {
	testsupport.RequireNetworkDB(t)

	db.Dao.AutoMigrate(&FundBasic{})
	api := NewFundApi()

	//api.CrawlFundBasic("510630")
	//api.CrawlFundBasic("159688")
	//
	api.AllFund()
}

func TestCrawlFundNetUnitValue(t *testing.T) {
	testsupport.RequireNetworkDB(t)

	api := NewFundApi()
	api.CrawlFundNetUnitValue("016533")
}

// Provider-shaped regression fixtures; live provenance is not asserted.
func TestFundW2ProviderParsing(t *testing.T) {
	body := `var fS_name = "sample"; var syl_1n="12.3"; var syl_6y="6.2"; var syl_3y="3.1"; var syl_1y="1.2"; var Data_fluctuationScale={"categories":["2026-09-30"],"series":[{"y":10.25}]}; var Data_netWorthTrend=[{"x":1764518400000,"y":1.02,"equityReturn":0.45}];`
	t.Cleanup(egress.UseTransport(marketTestTransport(func(req *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Request: req, Body: io.NopCloser(strings.NewReader(body))}, nil
	})))
	api := &FundApi{config: &SettingConfig{Settings: &Settings{CrawlTimeOut: 1}}}
	basic, err := api.crawlFundBasicViaPingZhongData("000001")
	if err != nil || basic.NetGrowth12 == nil || *basic.NetGrowth12 != 12.3 || *basic.NetGrowth6 != 6.2 || *basic.NetGrowth3 != 3.1 || *basic.NetGrowth1 != 1.2 || !strings.HasPrefix(basic.Scale, "10.25") {
		t.Fatalf("basic=%+v err=%v", basic, err)
	}
	kl := (&FundKLineApi{fundApi: api}).fetchOffExchangeFromPingZhongData("000001", "101", 10)
	if kl.Data == nil || len(*kl.Data) != 1 || (*kl.Data)[0].Close != "1.0200" || (*kl.Data)[0].ChangePercent != "0.45" {
		t.Fatalf("kline=%+v", kl)
	}
	for _, kind := range []string{"kf", "fb"} {
		record := "000001,Fund,FUND,2026-11-30,1.02,2.04,1,2,3,4,5,6,7,8,9,10,2000-01-01,1,88,1.50%,0.15%"
		if kind == "fb" {
			record = "000001,Fund,FUND,2026-11-30,1.02,2.04,2,3,4,5,6,7,8,9,10,2000-01-01"
		}
		body = `var rankData = {datas:["` + record + `"],allRecords:1,allPages:1};`
		got, err := api.GetFundRanking(kind, "all", "zzf", "desc", 1, 10)
		if err != nil || len(got.Items) != 1 {
			t.Fatalf("ranking=%+v %v", got, err)
		}
		item := got.Items[0]
		if *item.WeekGrowth != 2 || *item.SinceInception != 10 || item.EstablishDate != "2000-01-01" {
			t.Fatalf("shift: %+v", item)
		}
		if kind == "fb" && item.DailyGrowth != nil {
			t.Fatal("fabricated daily return")
		}
		if kind == "kf" && (item.Scale != nil || *item.PurchaseRate != 1.5 || *item.DiscountRate != 0.15) {
			t.Fatalf("tail: %+v", item)
		}
	}
}
func TestFundW2AuthoritativeRates(t *testing.T) {
	nav, prev, rate := 1.0, 2.0, 0.25
	f := &FollowedFund{NetUnitValue: &nav, NetUnitValuePrev: &prev, NetEstimatedUnit: &nav, NetEstimatedRate: &rate, NetActualRate: &rate, NetUnitValueDate: "2026-11-30", NetEstimatedTime: "2026-11-30 15:00"}
	computeFundRates(f)
	if *f.NetEstimatedRate != 0.25 || *f.NetActualRate != 0.25 {
		t.Fatalf("dividend return overwritten: %+v", f)
	}
}

func TestFundW2USPreviousClose(t *testing.T) {
	fields := make([]string, 28)
	fields[0] = "Apple"
	fields[1] = "110"
	fields[26] = "100"
	fields[27] = "999"
	got := map[string]quoteData{}
	(&FundApi{}).parseSinaUSQuotes(`var hq_str_gb_aapl="`+strings.Join(fields, ",")+`";`, got)
	if got["aapl"].changeRate != 10 {
		t.Fatalf("%+v", got)
	}
}

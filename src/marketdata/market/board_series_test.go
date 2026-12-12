package market

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"testing"
)

func TestBoardMinuteKUsesLatestSessionAndItsOwnPreClose(t *testing.T) {
	mixed := []byte(`{"data":{"preKPrice":4000,"klines":["2026-11-12 15:00,4500,4516.31","2026-11-13 09:31,4498.82,4495.78","2026-11-13 09:32,4494.65,4505.17"]}}`)
	trend, err := parseBoardTrend(mixed)
	if err != nil || trend.Date != "2026-11-13" || trend.PreClose != 4516.31 || len(trend.Points) != 2 ||
		trend.Points[0].Time != "09:31" || *trend.Points[0].Price != 4495.78 {
		t.Fatalf("unexpected trend %+v, %v", trend, err)
	}
	if _, err := parseBoardTrend([]byte(strings.Replace(string(mixed), "15:00", "14:59", 1))); err == nil {
		t.Fatal("accepted a prior session with no confirmed closing minute")
	}
}

func TestBoardRemoteServiceRoutes(t *testing.T) {
	oldSource := sourceJSONGet
	t.Cleanup(func() { sourceJSONGet = oldSource })
	sourceJSONGet = func(_ context.Context, endpoint, _ string) ([]byte, error) {
		u, err := url.Parse(endpoint)
		if err != nil {
			return nil, err
		}
		if u.Query().Get("secid") == "90.BK7712" {
			switch u.Query().Get("klt") {
			case "1":
				return []byte(`{"data":{"preKPrice":101,"klines":["2026-11-13 09:31,101,102"]}}`), nil
			case "101":
				return []byte(`{"data":{"klines":["2026-11-13,101,102,103,100,20,1234567,3.0,0.99"]}}`), nil
			}
		}
		if u.Query().Get("secids") == "90.BK7712" {
			return []byte(`{"data":{"diff":[{"f12":"BK7712","f13":90,"f14":"样例","f2":102,"f6":1234567}]}}`), nil
		}
		return nil, fmt.Errorf("unexpected source %s", endpoint)
	}
	quote, err := GetBoardQuote(" bk7712 ")
	if err != nil || quote.Amount == nil || *quote.Amount != 1234567 {
		t.Fatalf("quote %+v, %v", quote, err)
	}
	trend, err := GetBoardTrend("BK7712")
	if err != nil || len(trend.Points) != 1 || trend.PreClose != 101 {
		t.Fatalf("trend %+v, %v", trend, err)
	}
	daily, err := GetBoardDaily("BK7712", 36)
	if err != nil || len(daily) != 1 || daily[0].ChangePct != "0.99" || daily[0].Amount != "1234567" {
		t.Fatalf("daily %+v, %v", daily, err)
	}
}

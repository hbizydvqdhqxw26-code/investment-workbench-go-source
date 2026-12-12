package capability

import (
	"context"
	"fmt"
	"net/url"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
	"github.com/tidwall/gjson"
)

func TestM3dLhbColdStartAndOffline(t *testing.T) {
	const day = "2026-12-04"
	t.Cleanup(resolve.FreezeSystemNow(testkit.At("2026-12-06 20:00").Now()))
	_, _, store := offlineReviewDB(t)
	t.Cleanup(sources.Use(store))
	var calls atomic.Int32
	t.Cleanup(market.UseSourceGetter(func(_ context.Context, endpoint, _ string) ([]byte, error) {
		calls.Add(1)
		u, err := url.Parse(endpoint)
		if err != nil {
			return nil, err
		}
		q := u.Query()
		report, filter := q.Get("reportName"), q.Get("filter")
		if u.Hostname() != "datacenter-web.eastmoney.com" || !strings.Contains(filter, day) {
			return nil, fmt.Errorf("unexpected LHB request %s", endpoint)
		}
		var rows string
		switch report {
		case "RPT_DAILYBILLBOARD_DETAILSNEW":
			rows = `{"SECURITY_CODE":"600001","SECUCODE":"600001.SH","SECURITY_NAME_ABBR":"甲","TRADE_DATE":"2026-12-04 00:00:00","CLOSE_PRICE":10},{"SECURITY_CODE":"000001","SECUCODE":"000001.SZ","SECURITY_NAME_ABBR":"乙","TRADE_DATE":"2026-12-04 00:00:00","CLOSE_PRICE":20}`
		case "RPT_BILLBOARD_DAILYDETAILSBUY", "RPT_BILLBOARD_DAILYDETAILSSELL":
			switch {
			case strings.Contains(filter, "600001"):
				rows = `{"OPERATEDEPT_NAME":"样本证券营业部","BUY":100,"SELL":30,"NET":70}`
			case strings.Contains(filter, "000001"):
				rows = `{"OPERATEDEPT_NAME":"样本证券营业部","BUY":10,"SELL":50,"NET":-40}`
			}
		default:
			return nil, fmt.Errorf("unexpected report %s", report)
		}
		return []byte(`{"success":true,"result":{"pages":1,"data":[` + rows + `]}}`), nil
	}))
	inputs := []LhbInput{
		{Date: day, View: "summary"}, {Date: day, View: "cross"}, {Date: day, View: "rank"},
		{Date: day, View: "seats", Code: "sh600001"}, {Date: day, View: "seats", Code: "sh600519"},
	}
	online := make([]Packet, len(inputs))
	for i, in := range inputs {
		online[i] = Lhb(t.Context(), in)
		if online[i].Status == contract.StatusUnavailable || online[i].Data == nil {
			t.Fatalf("online %s/%s: status=%s errors=%v", in.View, in.Code, online[i].Status, online[i].Errors)
		}
	}
	if online[4].Status != contract.StatusEmpty {
		t.Fatalf("unlisted stock must be confirmed empty: %+v", online[4])
	}
	for i, in := range inputs {
		before := calls.Load()
		offline := Lhb(resolve.WithOffline(t.Context()), in)
		if calls.Load() != before || offline.Layer != resolve.LayerFrozen || offline.Status != online[i].Status ||
			!reflect.DeepEqual(offline.Data, online[i].Data) {
			t.Errorf("offline %s/%s mismatch: status %s vs %s, outbound=%d; %v", in.View, in.Code, offline.Status, online[i].Status, calls.Load()-before, offline.Errors)
		}
	}
	raw, err := online[1].JSON()
	if err != nil {
		t.Fatal(err)
	}
	row := gjson.GetBytes(raw, "data.current_state.rows.0")
	if row.Get("totalBuy").Float() != 110 || row.Get("totalSell").Float() != 80 || row.Get("net").Float() != 30 {
		t.Fatalf("same-department sides counted more than once: %s", row)
	}
}

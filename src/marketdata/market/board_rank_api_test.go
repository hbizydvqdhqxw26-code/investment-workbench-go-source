package market

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestBoardRankClistReadsOnePage(t *testing.T) {
	calls := 0
	get := func(_ context.Context, raw, referer string) ([]byte, error) {
		calls++
		u, err := url.Parse(raw)
		if err != nil {
			return nil, err
		}
		q := u.Query()
		if u.Hostname() != "push2.eastmoney.com" || u.Path != "/api/qt/clist/get" ||
			q.Get("pz") != "2" || q.Get("fs") != "m:90+t:3" || q.Get("fid") != "f62" ||
			q.Get("po") != "0" || !strings.Contains(q.Get("fields"), "f184") || referer != omRef {
			t.Errorf("unexpected ranking route: %s referer=%s", u, referer)
		}
		return []byte(`{"rc":0,"data":{"total":496,"diff":[
           {"f12":"BK1000","f14":"甲","f3":"-","f62":0,"f184":0,"f124":"2026-11-13 15:00:00"},
           {"f12":"BK1001","f14":"乙","f3":1,"f62":5}]}}`), nil
	}
	got, err := FetchBoardRankPage(t.Context(), get, "concept", "main", true, 2)
	if err != nil || calls != 1 || got.Total != 496 || len(got.Rows) != 2 {
		t.Fatalf("got=%+v calls=%d err=%v", got, calls, err)
	}
	first, second := got.Rows[0], got.Rows[1]
	if first.AsOf != "2026-11-13 15:00:00" || first.ChangePct != nil || first.MainNet == nil ||
		*first.MainNet != 0 || first.MainPct == nil || *first.MainPct != 0 || second.AsOf != "" {
		t.Fatalf("invalid date/missing/zero projection: %+v", got.Rows)
	}
}

func TestBoardFundPageUsesBKAndNormalizesUnits(t *testing.T) {
	get := func(_ context.Context, raw, referer string) ([]byte, error) {
		u, err := url.Parse(raw)
		if err != nil {
			return nil, err
		}
		if u.Hostname() != "data.eastmoney.com" || u.Path != "/dataapi/bkzj/getbkzj" ||
			u.Query().Get("code") != "m:90+t:2" ||
			u.Query().Get("key") != "f2,f3,f62,f66,f72,f78,f84,f104,f105,f124,f128,f136,f140,f152,f184" ||
			referer != "https://data.eastmoney.com/" {
			t.Errorf("unexpected funds route: %s referer=%s", u, referer)
		}
		// BK1620's reported f18=73828 is replayed as an f2 test input to
		// exercise the same price rule. Other board figures here are synthetic.
		return []byte(`{"rc":0,"data":{"total":3,"diff":[
           {"f12":"BK1620","f14":"钴","f2":73828,"f152":2,"f3":125,"f62":0,"f66":1200000,"f72":-1200000,
            "f78":23456,"f84":-23456,"f104":31,"f105":14,"f124":1795587607,"f128":"领涨股","f136":-123,"f140":"000001","f184":-703},
           {"f12":"BK1620","f14":"重复","f3":400,"f62":8},
           {"f12":"BK0473","f14":"精度三位","f2":"12345","f152":"3","f3":-99,"f62":12999999},
           {"f12":"BK0475","f14":"银行","f2":"-","f3":"-","f62":"NaN","f66":false,"f72":null,"f78":"bad","f84":"-",
            "f104":"-","f105":2.5,"f124":"-","f128":"-","f136":"-","f140":null,"f184":"-"},
           {"f12":"600001","f14":"无关分类","f3":500}]}}`), nil
	}
	got, err := FetchBoardFundPage(t.Context(), get, "industry")
	if err != nil || got.Total != 3 || len(got.Rows) != 3 {
		t.Fatalf("got=%+v err=%v", got, err)
	}
	number := func(n float64) *float64 { return &n }
	up, down := 31, 14
	want := []BoardFundRow{
		{Code: "BK1620", Name: "钴", Price: number(738.28), ChangePct: number(1.25), MainNet: number(0),
			MainPct: number(-7.03), SuperLargeNet: number(1200000), LargeNet: number(-1200000),
			MediumNet: number(23456), SmallNet: number(-23456), UpCount: &up, DownCount: &down,
			Leader: "领涨股", LeaderCode: "000001", LeaderPct: number(-1.23), AsOf: "2026-11-25 14:20:07"},
		{Code: "BK0473", Name: "精度三位", Price: number(12.345), ChangePct: number(-0.99), MainNet: number(12999999)},
		{Code: "BK0475", Name: "银行"},
	}
	for i, row := range got.Rows {
		if !reflect.DeepEqual(row, want[i]) {
			t.Errorf("row %s differs from expected: %+v vs %+v", row.Code, row, want[i])
		}
	}
}

func TestGetbkzjPricePrecisionDefaultsToTwo(t *testing.T) {
	for _, digits := range []any{nil, "-", "abc", -1, 1.5, 309} {
		if got := getbkzjPriceDivisor(digits); got != 100 {
			t.Errorf("f152=%v divisor=%v, want 100", digits, got)
		}
	}
	if got := getbkzjPriceDivisor(0); got != 1 {
		t.Errorf("f152=0 divisor=%v, want 1", got)
	}
}

func TestBoardRankLive(t *testing.T) {
	if os.Getenv("GO_STOCK_TEST_NETWORK") != "1" || testing.Short() {
		t.Skip("live market test disabled")
	}
	for _, tt := range []struct {
		kind, order string
		asc         bool
	}{
		{"industry", "main", false}, {"concept", "main", false}, {"industry", "change", true},
	} {
		t.Run(fmt.Sprintf("%s/%s/%t", tt.kind, tt.order, tt.asc), func(t *testing.T) {
			got, err := FetchBoardRankPage(t.Context(), SourceJSONGet, tt.kind, tt.order, tt.asc, 20)
			if err != nil || len(got.Rows) != 20 || got.Total < len(got.Rows) {
				t.Fatalf("total=%d rows=%d error=%v", got.Total, len(got.Rows), err)
			}
			t.Logf("total=%d as_of=%q first=%s", got.Total, got.AsOf, got.Rows[0].Code)
		})
	}
}

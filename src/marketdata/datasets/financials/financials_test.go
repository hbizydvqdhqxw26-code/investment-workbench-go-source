package financials

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
)

// 2026-11-24 M1 brief: RPT_LICO_FN_CPD, yuan and percentage points.
const financialRow = `{"SECURITY_CODE":"000001","SECURITY_NAME_ABBR":"平安银行","REPORTDATE":"2026-09-30 00:00:00","NOTICE_DATE":"2026-10-24 00:00:00","QDATE":"2026Q3","PUBLISHNAME":"银行Ⅱ","BASIC_EPS":1.94,"DEDUCT_BASIC_EPS":1.94,"BPS":24.5646,"WEIGHTAVG_ROE":8.07,"TOTAL_OPERATE_INCOME":103100000000,"YSTZ":2.4158,"YSHZ":-8.0843,"PARENT_NETPROFIT":39186000000,"SJLTZ":2.2,"SJLHZ":20.7375,"XSMLL":null,"MGJYXJJE":14.5945}`

func TestFinancialRowsPhase0SECUCODE(t *testing.T) {
	canonical := regexp.MustCompile(`^(sh|sz|bj)\d{6}$`)
	for _, tc := range []struct {
		file string
		want string
	}{
		{"secucode_financials_sample.json", "sz000001"},
		{"secucode_financials_desc_sample.json", "bj920992"},
	} {
		t.Run(tc.file, func(t *testing.T) {
			body, err := os.ReadFile("testdata/" + tc.file)
			if err != nil {
				t.Fatal(err)
			}
			rows, _, err := financialRows(body)
			if err != nil || len(rows) == 0 {
				t.Fatalf("rows=%d err=%v", len(rows), err)
			}
			for _, row := range rows {
				if !canonical.MatchString(row.Code) {
					t.Errorf("unexpected stock code %q", row.Code)
				}
			}
			if !slices.ContainsFunc(rows, func(row Row) bool { return row.Code == tc.want }) {
				t.Errorf("missing stock code %q", tc.want)
			}
		})
	}
}

func TestFinancialRowsPreferSECUCODE(t *testing.T) {
	body := []byte(`{"result":{"pages":1,"data":[
		{"SECUCODE":"600519.SH","SECURITY_CODE":"000001"},
		{"SECUCODE":"000001.SZ","SECURITY_CODE":"600519"},
		{"SECUCODE":"920992.BJ","SECURITY_CODE":"000488"},
		{"SECUCODE":"000001.SH","SECURITY_CODE":"000001"},
		{"SECUCODE":"invalid","SECURITY_CODE":"000488"}
	]}}`)
	rows, _, err := financialRows(body)
	var codes []string
	for _, row := range rows {
		codes = append(codes, row.Code)
	}
	want := []string{"sh600519", "sz000001", "bj920992"}
	if err != nil || !slices.Equal(codes, want) {
		t.Fatalf("codes=%v want=%v err=%v", codes, want, err)
	}
}

func TestEastmoneyOfflineMissWithOnlyOldURLCached(t *testing.T) {
	const day = "2026-11-23"
	const oldURL = "https://datacenter-web.eastmoney.com/api/data/v1/get?columns=SECURITY_CODE%2CSECURITY_NAME_ABBR%2CREPORTDATE%2CNOTICE_DATE%2CQDATE%2CPUBLISHNAME%2CBASIC_EPS%2CDEDUCT_BASIC_EPS%2CBPS%2CWEIGHTAVG_ROE%2CTOTAL_OPERATE_INCOME%2CYSTZ%2CYSHZ%2CPARENT_NETPROFIT%2CSJLTZ%2CSJLHZ%2CXSMLL%2CMGJYXJJE&filter=%28ISNEW%3D%221%22%29&pageNumber=1&pageSize=500&reportName=RPT_LICO_FN_CPD&sortColumns=SECURITY_CODE&sortTypes=1"
	r, _ := fixture(t, nil)
	ctx := t.Context()
	rawCache := sources.Cache()
	rawCache.Now = r.Clock.Now
	if err := rawCache.Keep(ctx, SourceEastmoney, day, oldURL, []byte(`{"result":{"pages":1,"count":1,"data":[`+financialRow+`]}}`)); err != nil {
		t.Fatal(err)
	}
	p := eastmoneyProvider{clock: r.Clock, get: func(context.Context, string, string) ([]byte, error) {
		t.Fatal("offline fetch called the transport")
		return nil, nil
	}}
	req := resolve.Request{Key: resolve.Key{Date: day}, Settlement: resolve.Settled, LatestSession: true}
	if _, _, err := p.Fetch(resolve.WithOffline(ctx), req); !errors.Is(err, resolve.ErrNotCached) {
		t.Fatalf("got %v, want ErrNotCached with only the old URL cached", err)
	}
}

func fixture(t *testing.T, get Getter) (*resolve.Resolver[MarketSnapshot], *testkit.Clock) {
	t.Helper()
	clock := testkit.At("2026-11-23 16:00")
	t.Cleanup(sources.Use(resolve.NewMemStore()))
	r := NewResolver(testkit.ResolveClock(clock, testkit.Calendar{}), get, 0)
	r.Breaker = resolve.NewBreaker()
	t.Cleanup(Use(r))
	t.Cleanup(r.Backfill.Wait)
	return r, clock
}

func TestLatestSerialPaginationAndStored(t *testing.T) {
	var active atomic.Int32
	calls := 0
	get := func(_ context.Context, endpoint, referer string) ([]byte, error) {
		if active.Add(1) != 1 {
			t.Error("concurrent Eastmoney requests")
		}
		defer active.Add(-1)
		calls++
		u, _ := url.Parse(endpoint)
		page, _ := strconv.Atoi(u.Query().Get("pageNumber"))
		if page != calls || referer != "https://data.eastmoney.com/bbsj/" || u.Query().Get("filter") != `(ISNEW="1")` {
			return nil, fmt.Errorf("unexpected request %s", endpoint)
		}
		if !slices.Contains(strings.Split(u.Query().Get("columns"), ","), "SECUCODE") {
			return nil, errors.New("Eastmoney request is missing SECUCODE")
		}
		var rows []string
		for i := (page - 1) * 500; i < min(page*500, 11528); i++ {
			rows = append(rows, strings.Replace(financialRow, "000001", fmt.Sprintf("%06d", 600000+i%5764), 1))
		}
		return []byte(`{"result":{"pages":24,"count":11528,"data":[` + strings.Join(rows, ",") + `]}}`), nil
	}
	r, clock := fixture(t, get)
	snap, env := Latest(context.Background())
	if env.Status != contract.StatusOK || len(snap.Rows) != 5764 || calls != 24 || snap.AsOf != "2026-11-23" {
		t.Fatalf("rows=%d calls=%d env=%+v", len(snap.Rows), calls, env.Status)
	}
	row := snap.Rows[0]
	if row.ReportDate != "2026-09-30" || row.NoticeDate != "2026-10-24" || row.Quarter != "2026Q3" || row.Industry != "银行Ⅱ" || *row.Revenue != 103100000000 || *row.NetProfit != 39186000000 || *row.EPS != 1.94 || *row.DeductEPS != 1.94 || *row.BPS != 24.5646 || *row.ROE != 8.07 || *row.RevenueYoY != 2.4158 || *row.RevenueQoQ != -8.0843 || *row.ProfitYoY != 2.2 || *row.ProfitQoQ != 20.7375 || *row.OpCashPerShare != 14.5945 || row.GrossMargin != nil {
		t.Fatalf("row=%+v", row)
	}
	clock.Set("2026-11-24 16:00")
	t.Cleanup(Use(NewResolver(r.Clock, get, 0)))
	stored, ok := LatestStored(context.Background())
	if !ok || stored.AsOf != "2026-11-23" || len(stored.Rows) != 5764 || calls != 24 {
		t.Fatalf("stored rows=%d ok=%v calls=%d", len(stored.Rows), ok, calls)
	}
	clock.Set("2026-12-09 16:00")
	if _, ok := LatestStored(context.Background()); ok || calls != 24 {
		t.Fatal("returned snapshot outside ten trading days or called network")
	}
}

func TestLatestReportWinsAndPartialIsNotFinalized(t *testing.T) {
	calls := 0
	fixture(t, func(_ context.Context, endpoint, _ string) ([]byte, error) {
		calls++
		u, _ := url.Parse(endpoint)
		row := financialRow
		if u.Query().Get("pageNumber") == "1" {
			row = strings.ReplaceAll(row, "2026-09-30", "2026-06-30")
		}
		return []byte(`{"result":{"pages":2,"data":[` + row + `,` + strings.Replace(financialRow, "000001", "510300", 1) + `]}}`), nil
	})
	snap, env := Latest(context.Background())
	if env.Status != contract.StatusPartial || len(snap.Rows) != 1 || snap.Rows[0].ReportDate != "2026-09-30" || calls != 2 {
		t.Fatalf("snap=%+v env=%+v", snap, env)
	}
	if _, ok := LatestStored(context.Background()); ok || calls != 2 {
		t.Fatal("partial snapshot returned as finalized or network called")
	}
}

func TestStoredRejectsInvalidAndUnfinalizedRecords(t *testing.T) {
	r, _ := fixture(t, func(context.Context, string, string) ([]byte, error) {
		t.Error("offline network")
		return nil, errors.New("offline")
	})
	for _, tc := range []struct {
		day       string
		n         int
		finalized bool
	}{{"2026-11-23", 3000, false}, {"2026-11-20", 1, true}, {"2026-11-19", 3000, true}} {
		rows := make([]Row, tc.n)
		revenue := 100.0
		for i := range rows {
			rows[i] = Row{Code: fmt.Sprintf("sh%06d", 600000+i), Revenue: &revenue}
		}
		payload, _ := json.Marshal(MarketSnapshot{AsOf: tc.day, Rows: rows})
		err := r.Store.Put(context.Background(), resolve.Record{Key: resolve.Key{Dataset: DatasetID, Date: tc.day}, Payload: payload, Status: contract.StatusOK, Basis: Basis, Finalized: tc.finalized})
		if err != nil {
			t.Fatal(err)
		}
	}
	snap, ok := LatestStored(context.Background())
	if !ok || snap.AsOf != "2026-11-19" {
		t.Fatalf("stored=%s ok=%v", snap.AsOf, ok)
	}
}

func TestCapabilityLimitsAndMalformedResponses(t *testing.T) {
	for _, req := range []resolve.Request{{Age: 1}, {Age: -1}, {Key: resolve.Key{Subject: "sz000001"}}} {
		if _, ok := (eastmoneyProvider{}).Supports(req); ok {
			t.Fatalf("supported %+v", req)
		}
	}
	for _, body := range []string{`null`, `{}`, `{"result":{"data":null}}`, `{"success":false,"result":{"data":[]}}`} {
		if _, _, err := financialRows([]byte(body)); err == nil {
			t.Fatalf("accepted %s", body)
		}
	}
	rows, _, err := financialRows([]byte(`{"result":{"data":[` + strings.ReplaceAll(financialRow, `1.94`, `"-"`) + `]}}`))
	if err != nil || rows[0].EPS != nil || rows[0].DeductEPS != nil {
		t.Fatalf("missing metrics rows=%+v err=%v", rows, err)
	}
}

func TestPaginationCapCancellationAndPageFailure(t *testing.T) {
	calls := 0
	r, _ := fixture(t, func(context.Context, string, string) ([]byte, error) {
		calls++
		return []byte(`{"result":{"pages":61,"data":[` + financialRow + `]}}`), nil
	})
	req := resolve.Request{Key: resolve.Key{Date: "2026-11-23"}, Settlement: resolve.Live}
	p := r.Providers[0]
	if _, _, err := p.Fetch(context.Background(), req); err == nil || calls != 1 {
		t.Fatalf("cap calls=%d err=%v", calls, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := p.Fetch(ctx, req); !errors.Is(err, context.Canceled) || calls != 1 {
		t.Fatalf("cancel calls=%d err=%v", calls, err)
	}
	calls = 0
	ctx, cancel = context.WithCancel(context.Background())
	defer cancel()
	p = eastmoneyProvider{clock: r.Clock, get: func(context.Context, string, string) ([]byte, error) {
		calls++
		cancel()
		return []byte(`{"result":{"pages":2,"data":[` + financialRow + `]}}`), nil
	}}
	if _, _, err := p.Fetch(ctx, req); !errors.Is(err, context.Canceled) || calls != 1 {
		t.Fatalf("mid-pagination cancel calls=%d err=%v", calls, err)
	}
	calls = 0
	p = eastmoneyProvider{clock: r.Clock, get: func(context.Context, string, string) ([]byte, error) {
		calls++
		if calls == 2 {
			return nil, errors.New("page failed")
		}
		return []byte(`{"result":{"pages":2,"data":[` + financialRow + `]}}`), nil
	}}
	if _, _, err := p.Fetch(context.Background(), req); err == nil || calls != 2 {
		t.Fatalf("failed page calls=%d err=%v", calls, err)
	}
}

func TestFinancialsLatestSessionBeforeOpen(t *testing.T) {
	calls := 0
	_, clock := fixture(t, func(context.Context, string, string) ([]byte, error) {
		calls++
		return []byte("{\"result\":{\"pages\":1,\"count\":1,\"data\":[" + financialRow + "]}}"), nil
	})
	clock.Set("2026-11-24 00:05")
	snap, env := Latest(t.Context())
	if calls != 1 || snap.AsOf != "2026-11-23" || env.Status != contract.StatusPartial ||
		len(snap.Rows) != 1 || snap.Rows[0].ROE == nil || *snap.Rows[0].ROE != 8.07 {
		t.Fatalf("latest session data: calls=%d, snap=%+v, status=%s", calls, snap, env.Status)
	}
}

func TestFinancialsRejectsChangedPageCount(t *testing.T) {
	calls := 0
	r, _ := fixture(t, func(context.Context, string, string) ([]byte, error) {
		calls++
		return []byte(fmt.Sprintf("{\"result\":{\"pages\":%d,\"data\":[%s]}}", calls+1, financialRow)), nil
	})
	_, _, err := r.Providers[0].Fetch(t.Context(), resolve.Request{Key: resolve.Key{Date: "2026-11-23"}, Settlement: resolve.Live})
	if err == nil || calls != 2 {
		t.Fatalf("pagination changed: calls=%d, err=%v", calls, err)
	}
}

func TestFinancialsRefreshesInconsistentResumedPagination(t *testing.T) {
	calls := 0
	r, _ := fixture(t, func(_ context.Context, endpoint, _ string) ([]byte, error) {
		calls++
		u, _ := url.Parse(endpoint)
		page := u.Query().Get("pageNumber")
		switch calls {
		case 1:
			return []byte("{\"result\":{\"pages\":2,\"data\":[" + financialRow + "]}}"), nil
		case 2:
			return nil, errors.New("page 2 interrupted")
		default:
			if calls == 3 && page != "2" || calls == 4 && page != "1" {
				return nil, fmt.Errorf("unexpected request %d: page %s", calls, page)
			}
			return []byte("{\"result\":{\"pages\":1,\"count\":1,\"data\":[" + financialRow + "]}}"), nil
		}
	})
	req := resolve.Request{Key: resolve.Key{Date: "2026-11-23"}, Settlement: resolve.Settled}
	p := r.Providers[0]
	if _, _, err := p.Fetch(t.Context(), req); err == nil {
		t.Fatal("incomplete initial pagination succeeded")
	}
	snap, _, err := p.Fetch(t.Context(), req)
	if err != nil || len(snap.Rows) != 1 || calls != 4 {
		t.Fatalf("could not recover paginated archive: calls=%d rows=%d err=%v", calls, len(snap.Rows), err)
	}
}

func TestW3RejectEmptyFinancialShell(t *testing.T) {
	req := resolve.Request{Key: resolve.Key{Date: "2026-11-23"}}
	v := MarketSnapshot{AsOf: req.Key.Date, Rows: make([]Row, 3000)}
	if Spec().Validate(req, v).Complete {
		t.Fatal("empty shell finalized")
	}
	zero := 0.0
	for i := range v.Rows {
		v.Rows[i] = Row{Code: fmt.Sprintf("sh%06d", 600000+i), Revenue: &zero}
	}
	if !Spec().Validate(req, v).Complete {
		t.Fatal("reported zero revenue is a value")
	}
	v.Rows[0].Code = ""
	if Spec().Validate(req, v).Complete {
		t.Fatal("2999 valid rows finalized")
	}
}

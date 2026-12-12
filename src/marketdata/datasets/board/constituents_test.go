package board_test

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/board"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
)

func TestConstituentsSharesInflightAndMemoAcrossReaders(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		withFreshBreaker(t)
		clock := testkit.ResolveClock(testkit.At(tradeDay+" 10:30"), testkit.Calendar{})
		calls := 0
		const total = 523
		var rows []string
		for i := range total {
			rows = append(rows, fmt.Sprintf(`{"f12":"%06d","f13":1,"f14":"电子成分","f2":1200,"f18":1100,"f3":100,"f4":100,"f5":100,"f6":1200,"f8":100,"f9":500,"f10":100,"f20":1000,"f21":1000,"f23":100,"f62":0,"f184":0,"f124":%q,"f152":2}`,
				600000+i, tradeDay+" 10:30:00"))
		}
		payload := []byte(fmt.Sprintf(`{"rc":0,"data":{"total":%d,"diff":[%s]}}`, total, strings.Join(rows, ",")))
		get := func(ctx context.Context, endpoint, _ string) ([]byte, error) {
			u, err := url.Parse(endpoint)
			if err != nil {
				return nil, err
			}
			calls++
			if u.Hostname() != "data.eastmoney.com" || u.Path != fundsPath || u.Query().Get("code") != "b:BK1201" {
				t.Errorf("unexpected request %s", u)
				return nil, errors.New("unexpected constituent route")
			}
			time.Sleep(300 * time.Millisecond)
			return payload, ctx.Err()
		}
		t.Cleanup(market.UseSourceGetter(get))
		events := make(chan resolve.CommitEvent, 1)
		t.Cleanup(resolve.SetOnCommit(func(event resolve.CommitEvent) { events <- event }))
		ds := board.New(clock, resolve.NewMemStore(), get)
		var wg sync.WaitGroup
		for _, code := range []string{"BK1201", " bk1201 ", "BK1201"} {
			wg.Go(func() {
				out := ds.Constituents(t.Context(), code)
				if out.State != contract.StatusOK || out.Code != "BK1201" || len(out.Rows) != total || out.Total != total ||
					out.Rows[0].Code != "600000" || out.Rows[0].Price != 12 || len(out.UnknownFields) != 0 ||
					out.Provider != "东财板块成分(getbkzj)" || out.AsOf != tradeDay+" 10:30:00" {
					t.Errorf("members state=%s provider=%s total=%d rows=%d unknown=%v errors=%v",
						out.State, out.Provider, out.Total, len(out.Rows), out.UnknownFields, out.Errors)
				}
			})
		}
		wg.Wait()
		synctest.Wait()
		if len(events) != 1 {
			t.Fatalf("commits = %d", len(events))
		}
		if event := <-events; event.Dataset != "board.constituents" || event.Subject != "BK1201" {
			t.Fatalf("commit = %+v", event)
		}
		start := time.Now()
		if out := ds.Constituents(t.Context(), "BK1201"); out.State != contract.StatusOK || calls != 1 || !time.Now().Equal(start) {
			t.Fatalf("memo state=%s, source calls=%d", out.State, calls)
		}
	})
}

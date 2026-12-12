package concepts

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
)

func TestConceptsAggregateAndDeduplicate(t *testing.T) {
	defer sources.Use(resolve.NewMemStore())()
	page1 := []byte(`{"success":true,"result":{"pages":1,"count":5,"data":[
		{"SECURITY_CODE":"600519","BOARD_NAME":"白酒","NEW_BOARD_CODE":"BK0896"},
		{"SECURITY_CODE":"600519","BOARD_NAME":"超级品牌","NEW_BOARD_CODE":"BK0811"},
		{"SECURITY_CODE":"600519","BOARD_NAME":"白酒","NEW_BOARD_CODE":"BK0896"},
		{"SECURITY_CODE":"300750","BOARD_NAME":"固态电池","NEW_BOARD_CODE":"BK0968"},
		{"SECURITY_CODE":"300750","BOARD_NAME":"储能概念","NEW_BOARD_CODE":"BK0989"}
	]}}`)

	clk := testkit.ResolveClock(testkit.At("2026-11-24 15:30"), testkit.Calendar{})
	r := NewResolver(clk, func(ctx context.Context, endpoint, referer string) ([]byte, error) {
		return page1, nil
	}, 0)
	defer Use(r)()

	snap, env := Latest(context.Background())
	// B3 regression: 2 stocks < 3000 must stay StatusPartial and Complete=false!
	if env.Status != contract.StatusPartial || snap.Complete || len(snap.Rows) != 2 {
		t.Fatalf("expected partial (Complete=false, 2 < 3000) with 2 rows, got status=%s complete=%v rows=%d", env.Status, snap.Complete, len(snap.Rows))
	}
	byCode := map[string][]string{}
	for _, row := range snap.Rows {
		byCode[row.Code] = row.Concepts
	}
	if len(byCode["sh600519"]) != 2 || byCode["sh600519"][0] != "白酒" || byCode["sh600519"][1] != "超级品牌" {
		t.Fatalf("unexpected 600519 concepts: %v", byCode["sh600519"])
	}
	if len(byCode["sz300750"]) != 2 || byCode["sz300750"][0] != "固态电池" {
		t.Fatalf("unexpected 300750 concepts: %v", byCode["sz300750"])
	}

	// B4 regression: missing result.count / result.pages must fail!
	rBad := NewResolver(clk, func(ctx context.Context, endpoint, referer string) ([]byte, error) {
		if strings.Contains(endpoint, "pageNumber=1") {
			return []byte(`{"success":true,"result":{"data":[{"SECURITY_CODE":"600519","BOARD_NAME":"白酒","NEW_BOARD_CODE":"BK0896"}]}}`), nil
		}
		return nil, nil
	}, 0)
	defer Use(rBad)()
	_, envBad := AsOf(context.Background(), "2026-11-24")
	if envBad.Status == contract.StatusOK || envBad.Status == contract.StatusPartial {
		t.Fatalf("B4 regression: missing count/pages must fail, got status=%s", envBad.Status)
	}
}

func TestConceptsLatestSessionOnWeekend(t *testing.T) {
	defer sources.Use(resolve.NewMemStore())()
	clk := testkit.ResolveClock(testkit.At("2026-11-22 08:30"), testkit.Calendar{})
	r := NewResolver(clk, func(_ context.Context, endpoint, _ string) ([]byte, error) {
		u, err := url.Parse(endpoint)
		if err != nil {
			return nil, err
		}
		page, _ := strconv.Atoi(u.Query().Get("pageNumber"))
		rows := make([]string, 0, 5000)
		for i := (page - 1) * 5000; i < min(page*5000, 42383); i++ {
			rows = append(rows, fmt.Sprintf("{\"SECURITY_CODE\":\"%06d\",\"BOARD_NAME\":\"题材%d\",\"NEW_BOARD_CODE\":\"BK%04d\"}", 600000+i%5000, page, page))
		}
		return []byte("{\"success\":true,\"result\":{\"pages\":9,\"count\":42383,\"data\":[" + strings.Join(rows, ",") + "]}}"), nil
	}, 0)
	snap := r.Resolve(t.Context(), resolve.Key{Date: "2026-11-20"})
	rows := snap.Value.Rows
	if snap.Status != contract.StatusOK || len(rows) != 5000 || len(rows[0].Concepts) != 9 || len(rows[4999].Concepts) != 8 {
		t.Fatalf("latest weekend concept coverage: status=%s rows=%d issues=%+v", snap.Status, len(rows), snap.Issues)
	}
}

package hotrank

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
)

func TestHotRankParsesLiveFormatAndCaches(t *testing.T) {
	defer sources.Use(resolve.NewMemStore())()
	// 完整 100 连续名次采样（2026-11-24 实测 ths_hot_list）
	var items []string
	for i := 1; i <= 100; i++ {
		code := fmt.Sprintf("00%04d", 2000+i)
		items = append(items, fmt.Sprintf(`{"market":33,"code":"%s","rate":"%d.0","rise_and_fall":10.01,"name":"热股%d","hot_rank_chg":%d,"tag":{"concept_tag":["AI算力","光模块"],"popularity_tag":"持续上榜"},"order":%d}`, code, 900000-i*1000, i, i%3, i))
	}
	payload := []byte(`{"status_code":0,"data":{"stock_list":[` + strings.Join(items, ",") + `]}}`)
	calls := 0
	clk := testkit.ResolveClock(testkit.At("2026-11-24 14:30"), testkit.Calendar{})
	r := NewResolver(clk, func(ctx context.Context, endpoint, referer string) ([]byte, error) {
		calls++
		return payload, nil
	}, 0)
	defer Use(r)()

	snap, env := Get(context.Background())
	if env.Status != contract.StatusOK || len(snap.Rows) != 100 || snap.MaxRank != 100 {
		t.Fatalf("unexpected hotrank result: status=%s rows=%d maxRank=%d", env.Status, len(snap.Rows), snap.MaxRank)
	}
	if snap.Rows[0].Code != "sz002001" || snap.Rows[0].Rank != 1 || len(snap.Rows[0].Concepts) != 2 {
		t.Fatalf("unexpected first row: %+v", snap.Rows[0])
	}
	if calls != 1 {
		t.Fatalf("expected 1 fetch call, got %d", calls)
	}
	cached, ok := SettledOn(context.Background(), "2026-11-24")
	if !ok || len(cached.Rows) != 100 {
		t.Fatalf("expected offline cached hotrank, ok=%v len=%d", ok, len(cached.Rows))
	}
}

func TestHotRankContiguousPrefixAndPreOpenPreview(t *testing.T) {
	defer sources.Use(resolve.NewMemStore())()

	// 1. Gapped / truncated hotrank: ranks 1..15 + rank 50 => contiguous MaxRank MUST be 15, NOT 100!
	var items []string
	for i := 1; i <= 15; i++ {
		items = append(items, fmt.Sprintf(`{"code":"00%04d","name":"热股%d","order":%d,"rate":"100"}`, 2000+i, i, i))
	}
	items = append(items, `{"code":"600519","name":"贵州茅台","order":50,"rate":"50"}`)
	gappedPayload := []byte(`{"status_code":0,"data":{"stock_list":[` + strings.Join(items, ",") + `]}}`)

	clkLive := testkit.ResolveClock(testkit.At("2026-11-24 14:30"), testkit.Calendar{})
	rLive := NewResolver(clkLive, func(ctx context.Context, endpoint, referer string) ([]byte, error) {
		return gappedPayload, nil
	}, 0)
	defer Use(rLive)()

	snap, env := AsOf(context.Background(), "2026-11-24")
	if env.Status != contract.StatusPartial || snap.MaxRank != 15 {
		t.Fatalf("expected StatusPartial with contiguous MaxRank=15, got status=%s maxRank=%d", env.Status, snap.MaxRank)
	}

	// 2. Pre-open reads the latest session as a preview without writing a historical record.
	preOpenCalls := 0
	clkPreOpen := testkit.ResolveClock(testkit.At("2026-11-25 08:30"), testkit.Calendar{})
	rPreOpen := NewResolver(clkPreOpen, func(ctx context.Context, endpoint, referer string) ([]byte, error) {
		preOpenCalls++
		return gappedPayload, nil
	}, 0)
	defer Use(rPreOpen)()

	pre, envPre := AsOf(context.Background(), "2026-11-24")
	if preOpenCalls != 1 || envPre.Status != contract.StatusPartial || pre.MaxRank != 15 {
		t.Fatalf("pre-open preview: calls=%d status=%s maxRank=%d", preOpenCalls, envPre.Status, pre.MaxRank)
	}
	if _, found := SettledOn(t.Context(), "2026-11-24"); found {
		t.Fatal("pre-open rolling rank was archived as the previous close")
	}

	// 3. B2 regression: duplicate stock at rank 1 & 2 (or invalid non-A-share code at rank 2) MUST truncate MaxRank at 1!
	dupRankPayload := []byte(`{"status_code":0,"data":{"stock_list":[
		{"code":"600519","name":"贵州茅台","order":1,"rate":"100"},
		{"code":"600519","name":"贵州茅台","order":2,"rate":"90"},
		{"code":"300750","name":"宁德时代","order":3,"rate":"80"}
	]}}`)
	rows, maxRank, err := parseTHSHotList(dupRankPayload)
	if err != nil || len(rows) != 2 || maxRank != 1 {
		t.Fatalf("B2 regression: duplicate code at rank 2 must truncate contiguous MaxRank at 1, got rows=%d maxRank=%d err=%v", len(rows), maxRank, err)
	}
}

func TestW3HotrankCoverage(t *testing.T) {
	req := resolve.Request{Key: resolve.Key{Date: "2026-11-23"}}
	v := Snapshot{Date: req.Key.Date, Rows: make([]Row, TopLimit), MaxRank: TopLimit}
	if !Spec().Validate(req, v).Complete {
		t.Fatal("full ranking rejected")
	}
	v.Rows = v.Rows[:1]
	if Spec().Validate(req, v).Complete {
		t.Fatal("one row finalized")
	}
}

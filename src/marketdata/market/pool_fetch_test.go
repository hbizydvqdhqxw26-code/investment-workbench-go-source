package market

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

// 香港归档与桌面端共用 FetchPoolsForDate：同花顺涨停原因必须随四池一起落档（此前香港端传 nil 丢字段）。
func TestFetchPoolsForDateCarriesTHSFields(t *testing.T) {
	now := time.Date(2026, 11, 20, 16, 0, 0, 0, TradingLocation)
	get := func(_ context.Context, endpoint, _ string) ([]byte, error) {
		switch {
		case strings.Contains(endpoint, "push2ex"):
			return []byte(`{"rc":0,"data":{"tc":1,"qdate":20261120,"pool":[{"c":"600001","n":"甲","lbc":2}]}}`), nil
		case strings.Contains(endpoint, "limit_up_pool"):
			return []byte(`{"status_code":0,"data":{"date":"20261120","page":{"total":1},"info":[{"code":"600001","reason_type":"算力","limit_up_type":"换手板"}]}}`), nil
		}
		return nil, fmt.Errorf("unexpected %s", endpoint)
	}
	snap, err := FetchPoolsForDate(context.Background(), get, "20261120", now)
	if err != nil || snap.Provider != ProviderBoth || snap.ZT[0].Reason != "算力" || snap.ZT[0].BoardType != "换手板" || len(snap.Errors) != 0 {
		t.Fatalf("snap=%+v err=%v", snap, err)
	}
}

func TestFetchPoolsForDateRejectsFallbackQDate(t *testing.T) {
	now := time.Date(2026, 11, 20, 16, 0, 0, 0, TradingLocation)
	get := func(_ context.Context, endpoint, _ string) ([]byte, error) {
		if strings.Contains(endpoint, "push2ex") {
			return []byte(`{"rc":0,"data":{"tc":0,"qdate":20261119,"pool":[]}}`), nil
		}
		return nil, errors.New("ths down")
	}
	snap, err := FetchPoolsForDate(context.Background(), get, "20261120", now)
	if err == nil || !strings.Contains(snap.Errors["ZT"], "更早交易日") {
		t.Fatalf("older qdate accepted: snap=%+v err=%v", snap, err)
	}
}

// 回归：同花顺涨停原因增补必须与东财四池并行拉取，而不是等四池串行节流结束后才发起，避免预算被吃光触发 context deadline exceeded。
func TestFetchPoolsForDateRunsTHSInParallelWithEastmoney(t *testing.T) {
	now := time.Date(2026, 11, 20, 10, 30, 0, 0, TradingLocation)
	get := func(ctx context.Context, endpoint, _ string) ([]byte, error) {
		select {
		case <-time.After(60 * time.Millisecond):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		switch {
		case strings.Contains(endpoint, "push2ex"):
			return []byte(`{"rc":0,"data":{"tc":1,"qdate":20261120,"pool":[{"c":"600001","n":"甲","lbc":2}]}}`), nil
		case strings.Contains(endpoint, "limit_up_pool"):
			return []byte(`{"status_code":0,"data":{"date":"20261120","page":{"total":1},"info":[{"code":"600001","reason_type":"算力租赁","limit_up_type":"换手板"}]}}`), nil
		}
		return nil, fmt.Errorf("unexpected %s", endpoint)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 105*time.Millisecond)
	defer cancel()
	snap, err := FetchPoolsForDate(ctx, get, "20261120", now)
	if err != nil || snap.Provider != ProviderBoth || snap.Errors["THS"] != "" || snap.ZT[0].Reason != "算力租赁" {
		t.Fatalf("expected parallel THS enrichment within tight budget, got provider=%s errors=%v zt=%+v err=%v", snap.Provider, snap.Errors, snap.ZT, err)
	}
}

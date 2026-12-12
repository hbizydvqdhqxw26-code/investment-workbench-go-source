//go:build live

package market

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"
)

func TestTencentMarketQuoteChunkLive(t *testing.T) {
	rows, err := readTencentMarketQuoteChunk(context.Background(), []string{"sz000001", "sh600519"})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("expected two live quotes, got %+v", rows)
	}
	for _, row := range rows {
		if row.Price == nil || *row.Price <= 0 || row.PreClose == nil || *row.PreClose <= 0 || row.ChangePct == nil {
			t.Fatalf("invalid live quote: %+v", row)
		}
	}
}

func TestTencentMarketQuoteChunk80Live(t *testing.T) {
	path := os.Getenv("GO_STOCK_TEST_UNIVERSE")
	if path == "" {
		t.Skip("GO_STOCK_TEST_UNIVERSE not set")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var universe []UniverseSecurity
	if err := json.Unmarshal(raw, &universe); err != nil {
		t.Fatal(err)
	}
	codes := make([]string, 0, 80)
	for _, row := range universe {
		codes = append(codes, row.Market+row.Code)
		if len(codes) == 80 {
			break
		}
	}
	rows, err := readTencentMarketQuoteChunk(context.Background(), codes)
	t.Logf("requested=%d rows=%d err=%v", len(codes), len(rows), err)
	if err != nil || len(rows) != 80 {
		t.Fatalf("80-symbol batch failed: rows=%d err=%v", len(rows), err)
	}
}

func TestTencentMarketSnapshotLive(t *testing.T) {
	path := os.Getenv("GO_STOCK_TEST_UNIVERSE")
	if path == "" {
		t.Skip("GO_STOCK_TEST_UNIVERSE not set")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var securities []UniverseSecurity
	if err := json.Unmarshal(raw, &securities); err != nil {
		t.Fatal(err)
	}
	universe, err := buildMarketUniverse(securities, "live test")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	rows, asOf, warning, err := fetchTencentMarketQuotesCtx(ctx, universe)
	t.Logf("rows=%d asOf=%q warning=%q err=%v", len(rows), asOf, warning, err)
	if err != nil || len(rows) == 0 {
		t.Fatalf("full snapshot failed: rows=%d err=%v", len(rows), err)
	}
}

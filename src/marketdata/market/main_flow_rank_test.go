package market

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"testing"
)

func TestMainFlowRankPageFiltersAndSourceUnits(t *testing.T) {
	for _, tc := range []struct {
		field, board, filter string
		asc                  bool
	}{{"main_net", "主板", "m:0+t:6,m:1+t:2", false}, {"main_net_pct", "北交所", "m:0+t:81+s:2048", true}, {"main_net", "创业板", "m:0+t:80", true}, {"main_net_pct", "科创板", "m:1+t:23", false}} {
		t.Run(tc.board, func(t *testing.T) {
			code, exchange := "600601", 1
			switch tc.board {
			case "北交所":
				code, exchange = "920799", 0
			case "创业板":
				code, exchange = "300604", 0
			case "科创板":
				code = "688845"
			}
			raw, _ := json.Marshal(map[string]any{"rc": 0, "data": map[string]any{"total": 1, "diff": []map[string]any{{"f12": code, "f13": exchange, "f14": "样本", "f2": 34.69, "f18": 31.12, "f15": 37, "f16": 31.12, "f17": 31.12, "f5": 150958, "f6": 515368755.45, "f62": 46780624.0, "f184": 9.08, "f124": 1796194813}}}})
			calls := 0
			rank, err := FetchMainFlowRank(t.Context(), func(_ context.Context, endpoint, _ string) ([]byte, error) {
				calls++
				u, _ := url.Parse(endpoint)
				q := u.Query()
				po := "1"
				if tc.asc {
					po = "0"
				}
				fid := "f62"
				if tc.field == "main_net_pct" {
					fid = "f184"
				}
				if q.Get("fs") != tc.filter || q.Get("fid") != fid || q.Get("po") != po || q.Get("pn") != "1" || q.Get("pz") != "100" {
					t.Errorf("request=%s", endpoint)
				}
				return raw, nil
			}, MarketRankRequest{Field: tc.field, Boards: []string{tc.board}, Asc: tc.asc, Limit: 1})
			if err != nil || calls != 1 || len(rank.Rows) != 1 {
				t.Fatalf("rank=%+v err=%v calls=%d", rank, err, calls)
			}
			row := rank.Rows[0]
			if row.Board != tc.board || row.MainNet == nil || *row.MainNet != 46780624 || row.MainNetPct == nil || *row.MainNetPct != 9.08 || row.Volume == nil || *row.Volume != 150958 || row.Amount == nil || *row.Amount != 515368755.45 {
				t.Fatalf("units=%+v", row)
			}
			if tc.board == "北交所" && row.Code != "bj920799" {
				t.Fatalf("code=%s", row.Code)
			}
		})
	}
}

func TestMainFlowRankRejectsInsufficientFilteredPage(t *testing.T) {
	rows := []map[string]any{}
	for i := range 100 {
		rows = append(rows, map[string]any{"f12": fmt.Sprintf("600%03d", i), "f13": 1, "f14": "ST样本", "f2": 11, "f18": 10, "f62": 100 - i, "f124": 1796194813})
	}
	raw, _ := json.Marshal(map[string]any{"rc": 0, "data": map[string]any{"total": 5000, "diff": rows}})
	calls := 0
	_, err := FetchMainFlowRank(t.Context(), func(context.Context, string, string) ([]byte, error) { calls++; return raw, nil }, MarketRankRequest{Field: "main_net", Limit: 20, ExcludeST: true})
	if err == nil || calls != 1 {
		t.Fatalf("insufficient ST filter accepted or paginated: err=%v calls=%d", err, calls)
	}
}

func TestMainFlowRankHostFallbackAndCancellation(t *testing.T) {
	calls := 0
	_, err := FetchMainFlowRank(t.Context(), func(_ context.Context, endpoint, _ string) ([]byte, error) {
		calls++
		return nil, errors.New("host down")
	}, MarketRankRequest{Field: "main_net", Limit: 20})
	if err == nil || calls != len(eastmoneyQuoteHosts) {
		t.Fatalf("host fallback calls=%d err=%v", calls, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	calls = 0
	_, err = FetchMainFlowRank(ctx, func(context.Context, string, string) ([]byte, error) { calls++; return nil, nil }, MarketRankRequest{Field: "main_net", Limit: 20})
	if !errors.Is(err, context.Canceled) || calls != 0 {
		t.Fatalf("cancelled request fetched: %v calls=%d", err, calls)
	}
}

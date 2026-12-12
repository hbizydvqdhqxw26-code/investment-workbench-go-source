package capability

import (
	"slices"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

const boardFixtureTime = "2026-11-13 15:00:00"
const boardFixtureCode = "BK0475"

func TestBoardRankKeepsLimitAndCoverage(t *testing.T) {
	rows := make([]market.BoardRankRow, 100)
	zero := float64(0)
	up, down := 40, 0
	rows[0] = market.BoardRankRow{Code: boardFixtureCode, LeaderCode: "000530", MainNet: &zero, UpCount: &up, DownCount: &down}
	p := readBoardRank(BoardRankInput{Type: " Concept ", Sort: "MAIN", Asc: true, Limit: 300}, func(kind, order string, asc bool, limit int) market.BoardRankResult {
		if kind != "concept" || order != "main" || !asc || limit != 100 {
			t.Fatalf("unexpected upstream parameters: %s %s %t %d", kind, order, asc, limit)
		}
		return market.BoardRankResult{
			Status: contract.StatusOK, Provider: "eastmoney", Total: 496, Rows: rows, AsOf: boardFixtureTime,
			AsOfFromRows: true, FetchedAt: boardFixtureTime,
		}
	})
	evidence := p.Data.Evidence.(map[string]any)
	got := p.Data.CurrentState.(map[string]any)["rows"].([]market.BoardRankRow)
	if p.Status != "ok" || p.Params["limit"] != 100 || evidence["limit"] != 100 ||
		evidence["returned"] != 100 || *evidence["source_total"].(*int) != 496 ||
		evidence["all_reported_rows_returned"] != false || evidence["scope"] != "ranked_first_page" ||
		*p.AsOf != boardFixtureTime || *p.FetchedAt != boardFixtureTime ||
		got[0].LeaderCode != "sz000530" || got[0].MainNet == nil || *got[0].MainNet != 0 || got[0].ChangePct != nil {
		t.Fatalf("rank lost scope, times, or source values: %+v / %+v", p, evidence)
	}
	fields := evidence["member_count_fields"].(map[string]string)
	next := evidence["member_summary"].(map[string]any)
	if fields["total_members"] != "未提供；不可用涨跌家数合计推算" ||
		fields["flat_count"] != "未提供" || fields["unknown_change_count"] != "未提供" ||
		next["tool"] != "board_members" || next["code_from"] != "rows[].code" ||
		*got[0].UpCount != 40 || *got[0].DownCount != 0 || got[1].DownCount != nil {
		t.Fatalf("rank mixed member and board denominators or lost zero and unknown: %+v / %+v", fields, got[:2])
	}
	if _, err := p.JSON(); err != nil {
		t.Fatal(err)
	}
	if p := readBoardRank(BoardRankInput{Type: "all"}, nil); p.Errors["type"] == "" {
		t.Fatalf("unexpected acceptance of unknown board type: %+v", p)
	}
}

func TestBoardRankDistinguishesEmptyFailureAndPartialRows(t *testing.T) {
	for _, tc := range []struct {
		name, status string
		result       market.BoardRankResult
	}{
		{"empty", "empty", market.BoardRankResult{Status: contract.StatusEmpty, Provider: "eastmoney", Rows: []market.BoardRankRow{}}},
		{"missing_response", "unavailable", market.BoardRankResult{}},
		{"missing_rows", "unavailable", market.BoardRankResult{Status: contract.StatusUnavailable, Total: 2}},
		{"upstream_error", "unavailable", market.BoardRankResult{Status: contract.StatusUnavailable, Error: "timeout"}},
		{"short_page", "partial", market.BoardRankResult{Status: contract.StatusPartial, Total: 2, Rows: []market.BoardRankRow{{Code: boardFixtureCode}}, AsOfFromRows: true, AsOf: boardFixtureTime}},
		{"roster_fallback", "partial", market.BoardRankResult{Status: contract.StatusPartial, Total: 1, Rows: []market.BoardRankRow{{Code: boardFixtureCode}}, AsOf: boardFixtureTime}},
		{"stale", "stale", market.BoardRankResult{Status: contract.StatusStale, Total: 1, Rows: []market.BoardRankRow{{Code: boardFixtureCode}}, AsOfFromRows: true, AsOf: boardFixtureTime}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := readBoardRank(BoardRankInput{}, func(string, string, bool, int) market.BoardRankResult { return tc.result })
			if p.Status != tc.status || (p.Data == nil) != (p.Status == "unavailable") {
				t.Fatalf("rank = %+v", p)
			}
			if !tc.result.AsOfFromRows && p.AsOf != nil {
				t.Fatalf("non-quote time reported as market as_of: %+v", p)
			}
			if _, err := p.JSON(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestBoardRankSchemaAcceptsStructuredDiagnostics(t *testing.T) {
	raw := []byte(`{"layer":"live","provider":null,"projection":"board_rank","params":{},"as_of":null,"fetched_at":null,"status":"unavailable","errors":{},"note":"unavailable","issues":[{"code":"providers_failed","severity":"error"}],"tried":[{"provider":"eastmoney-push2","outcome":"skipped:breaker","ms":0}],"data":null}`)
	if err := contract.ValidatePacket(raw); err != nil {
		t.Fatal(err)
	}
}

func TestBoardRankKeepsResolverLayerAndDiagnostics(t *testing.T) {
	blocked := contract.Attempt{Provider: "eastmoney-push2", Outcome: "skipped:breaker"}
	partial := contract.Issue{Code: "funds_only", Severity: contract.SeverityWarn, Detail: "仅资金名单"}
	result := market.BoardRankResult{
		Status: contract.StatusPartial, Layer: resolve.LayerLive, Provider: "eastmoney-board-funds", Total: 1,
		Rows: []market.BoardRankRow{{Code: boardFixtureCode}}, Issues: []contract.Issue{partial}, Tried: []contract.Attempt{blocked},
	}
	read := func() Packet {
		return readBoardRank(BoardRankInput{}, func(string, string, bool, int) market.BoardRankResult { return result })
	}
	p := read()
	if p.Status != contract.StatusPartial || p.Layer != resolve.LayerLive || p.Data == nil ||
		!slices.Equal(p.Issues, result.Issues) || !slices.Equal(p.Tried, result.Tried) {
		t.Fatalf("partial resolver diagnostics = %+v", p)
	}
	if _, err := p.JSON(); err != nil {
		t.Fatal(err)
	}
	result.Status, result.Layer, result.Issues, result.Tried = contract.StatusOK, resolve.LayerFrozen, nil, nil
	result.FetchedAt, result.AsOf, result.AsOfFromRows = boardFixtureTime, boardFixtureTime, true
	p = read()
	if p.Status != contract.StatusOK || p.Layer != resolve.LayerFrozen || p.AsOf == nil || *p.AsOf != boardFixtureTime {
		t.Fatalf("frozen resolver projection = %+v", p)
	}
	if _, err := p.JSON(); err != nil {
		t.Fatal(err)
	}
}

func TestBoardMembersSummaryAndRowsPreserveObservedDenominators(t *testing.T) {
	fetch := func(code string) market.BKConstituentsFetch {
		if code != boardFixtureCode {
			t.Fatalf("upstream code = %q", code)
		}
		return market.BKConstituentsFetch{
			State: market.BKConstituentsPartial, Provider: "eastmoney", AsOf: boardFixtureTime, FetchedAt: boardFixtureTime,
			Total: 120, FailedPages: []int{2}, Errors: map[string]string{"page_2": "timeout"},
			Rows: []market.BKConstituentStock{
				{Code: "000530", ChangePercent: 2, PERatio: 12}, {Code: "600001", ChangePercent: -4},
				{Code: "600002"}, {Code: "600003"}, {Code: "600004", ChangePercent: 8},
			},
			UnknownFields: map[string][]string{"600003": {"change_pct", "amount"}},
		}
	}
	for _, view := range []string{"", "summary"} {
		p := readBoardMembers(BoardMembersInput{Code: " bk0475 ", View: view}, fetch)
		current := p.Data.CurrentState.(map[string]any)
		evidence := p.Data.Evidence.(map[string]any)
		summary := current["summary"].(memberDistribution)
		rows := current["rows"].([]map[string]any)
		if p.Status != "partial" || p.Errors["page_2"] != "timeout" || p.Params["code"] != boardFixtureCode ||
			!slices.Equal(evidence["failed_pages"].([]int), []int{2}) || *evidence["source_total"].(*int) != 120 ||
			summary.Fetched != 5 || summary.KnownChange != 4 || summary.UnknownChange != 1 || summary.Up != 2 ||
			summary.Down != 1 || summary.Flat != 1 || summary.MedianChangePct == nil || *summary.MedianChangePct != 1 {
			t.Fatalf("board distribution = %+v / %+v / %+v", p, evidence, summary)
		}
		switch view {
		case "":
			if len(rows) != 5 || rows[0]["code"] != "sz000530" || *rows[0]["pe"].(*float64) != 12 ||
				*rows[2]["change_pct"].(*float64) != 0 || rows[3]["change_pct"].(*float64) != nil ||
				rows[3]["amount"].(*float64) != nil {
				t.Fatalf("board detail rows = %+v", rows)
			}
		case "summary":
			if rows != nil || evidence["rows_status"] != "not_requested" {
				t.Fatalf("board summary returned member details: %+v / %+v", rows, evidence)
			}
			details := evidence["member_details"].(map[string]any)
			if details["tool"] != "board_members" || details["args"] != (BoardMembersInput{Code: boardFixtureCode, View: "full"}) {
				t.Fatalf("board summary lacks its companion detail query: %+v", details)
			}
		}
		if _, err := p.JSON(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestBoardMembersRetainsEmptyFailureAndUnknownQuoteTime(t *testing.T) {
	read := func(result market.BKConstituentsFetch) Packet {
		return readBoardMembers(BoardMembersInput{Code: boardFixtureCode}, func(string) market.BKConstituentsFetch { return result })
	}
	p := read(market.BKConstituentsFetch{State: market.BKConstituentsEmpty})
	summary := p.Data.CurrentState.(map[string]any)["summary"].(memberDistribution)
	if p.Status != "empty" || summary.KnownChange != 0 || summary.MedianChangePct != nil ||
		*p.Data.Evidence.(map[string]any)["source_total"].(*int) != 0 {
		t.Fatalf("empty source = %+v", p)
	}
	p = read(market.BKConstituentsFetch{State: market.BKConstituentsUnavailable, FailedPages: []int{1}})
	if p.Status != "unavailable" || p.Data != nil || p.Errors["page_1"] == "" {
		t.Fatalf("failed first page = %+v", p)
	}
	p = read(market.BKConstituentsFetch{
		State: market.BKConstituentsOK, Total: 1, Rows: []market.BKConstituentStock{{Code: "000530"}}, FetchedAt: boardFixtureTime,
	})
	if p.Status != "partial" || p.AsOf != nil || *p.FetchedAt != boardFixtureTime ||
		p.Data.Evidence.(map[string]any)["fetch_state"] != market.BKConstituentsOK {
		t.Fatalf("unknown quote time hidden or confused with collection time: %+v", p)
	}
	if p := readBoardMembers(BoardMembersInput{Code: "600000"}, nil); p.Errors["code"] == "" {
		t.Fatalf("accepted stock code as board: %+v", p)
	}
}

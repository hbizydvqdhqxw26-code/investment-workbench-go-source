package data

import (
	"encoding/json"
	"math/big"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/capability"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"go-stock/backend/db"
)

type thsFundReplayCategory struct {
	Rows      int               `json:"rows"`
	UniqueIDs int               `json:"unique_ids"`
	Errors    []json.RawMessage `json:"errors"`
	Data      []struct {
		Name    string      `json:"name"`
		WebID   string      `json:"web_id"`
		Net100m json.Number `json:"net_100m"`
	} `json:"data"`
}

type thsFundReplaySnap struct {
	Code      string
	Name      string
	NetInflow int64
	SnapTime  string
}

// TestTHSBoardFundsReplayFromEvidence reads explicit live-capture artifacts and
// writes only a temporary test database. It exercises existing chart/rank readers,
// without activating any collector, runtime provider, or production settings.
func TestTHSBoardFundsReplayFromEvidence(t *testing.T) {
	capturePath := os.Getenv("GUANLAN_THS_FUND_REPLAY")
	mappingPath := os.Getenv("GUANLAN_THS_FUND_REPLAY_MAP")
	if capturePath == "" && mappingPath == "" {
		t.Skip("provide GUANLAN_THS_FUND_REPLAY and GUANLAN_THS_FUND_REPLAY_MAP to replay verified live evidence")
	}
	var captured struct {
		Samples []struct {
			Start    time.Time             `json:"started_at"`
			End      time.Time             `json:"end_at"`
			Industry thsFundReplayCategory `json:"industry"`
			Concept  thsFundReplayCategory `json:"concept"`
		} `json:"samples"`
	}
	var mapped struct {
		Rows []struct {
			CID       string `json:"cid"`
			PlateCode string `json:"platecode"`
		} `json:"rows"`
	}
	readTHSFundReplayEvidence(t, capturePath, &captured)
	readTHSFundReplayEvidence(t, mappingPath, &mapped)
	ids := make(map[string]string, len(mapped.Rows))
	seenCodes := make(map[string]bool, len(mapped.Rows))
	for _, row := range mapped.Rows {
		code, valid := contract.ParseTHSBoardCode(row.PlateCode)
		if !valid || row.CID == "" || ids[row.CID] != "" || seenCodes[code] {
			t.Fatalf("invalid or duplicate authoritative mapping: %+v", row)
		}
		ids[row.CID], seenCodes[code] = code, true
	}
	setupFundFlowTables(t)
	var timestamps []string
	industryRounds, conceptRounds := []map[string]thsFundReplaySnap{}, []map[string]thsFundReplaySnap{}
	complete := func(category thsFundReplayCategory, expected int) bool {
		return len(category.Errors) == 0 && category.Rows == expected && category.UniqueIDs == expected && len(category.Data) == expected
	}
	for _, sample := range captured.Samples {
		if !complete(sample.Industry, 90) || !complete(sample.Concept, 387) {
			t.Logf("source proof failed for %s: industry %d/%d with %d errors, concept %d/%d with %d errors; excluded from replay",
				sample.End, sample.Industry.Rows, sample.Industry.UniqueIDs, len(sample.Industry.Errors),
				sample.Concept.Rows, sample.Concept.UniqueIDs, len(sample.Concept.Errors))
			continue
		}
		if sample.Start.IsZero() || sample.End.Before(sample.Start) {
			t.Fatalf("invalid observation window: %s to %s", sample.Start, sample.End)
		}
		if TradingPhaseAt(sample.Start) != PhaseContinuous || TradingPhaseAt(sample.End) != PhaseContinuous {
			t.Logf("observation %s to %s was outside continuous trading; excluded from replay", sample.Start, sample.End)
			continue
		}
		at := sample.End.In(TradingLocation).Format(time.DateTime)
		if n := len(timestamps); n > 0 && (at <= timestamps[n-1] || at[:10] != timestamps[0][:10]) {
			t.Fatalf("observation %s is out of order or outside the replay trading day", at)
		}
		timestamps = append(timestamps, at)
		industryRounds = append(industryRounds, thsFundReplaySnaps(t, sample.Industry, at, nil))
		conceptRounds = append(conceptRounds, thsFundReplaySnaps(t, sample.Concept, at, ids))
	}
	if len(timestamps) < 2 {
		t.Fatalf("need at least two complete jointly captured intraday rounds, got %d", len(timestamps))
	}
	verifyTHSFundReplayReaders(t, FundFlowBoardIndustry, "881117.TI", timestamps, industryRounds)
	verifyTHSFundReplayReaders(t, FundFlowBoardConcept, "886042.TI", timestamps, conceptRounds)
}

func readTHSFundReplayEvidence(t *testing.T, path string, into any) {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read evidence %q: %v", path, err)
	}
	if err := json.Unmarshal(content, into); err != nil {
		t.Fatalf("decode evidence %q: %v", path, err)
	}
}

func thsFundReplaySnaps(t *testing.T, category thsFundReplayCategory, at string, ids map[string]string) map[string]thsFundReplaySnap {
	t.Helper()
	values := make(map[string]thsFundReplaySnap, len(category.Data))
	for _, row := range category.Data {
		code := row.WebID + ".TI"
		if ids != nil {
			code = ids[row.WebID]
		}
		if _, valid := contract.ParseTHSBoardCode(code); !valid || row.Name == "" || values[code].Code != "" {
			t.Fatalf("invalid, unresolved, or repeated board %q: %v", code, row)
		}
		net, ok := new(big.Rat).SetString(row.Net100m.String())
		if !ok {
			t.Fatalf("invalid published net value for %s: %q", code, row.Net100m)
		}
		net.Mul(net, big.NewRat(100_000_000, 1))
		if !net.IsInt() || !net.Num().IsInt64() {
			t.Fatalf("published net for %s is not exact integer RMB: %s", code, net)
		}
		values[code] = thsFundReplaySnap{Code: code, Name: row.Name, NetInflow: net.Num().Int64(), SnapTime: at}
	}
	return values
}

func verifyTHSFundReplayReaders(t *testing.T, kind, selected string, timestamps []string, rounds []map[string]thsFundReplaySnap) {
	t.Helper()
	last := rounds[len(rounds)-1]
	changed := false
	for _, round := range rounds {
		if len(round) != len(last) {
			t.Fatalf("%s changed coverage between complete rounds", kind)
		}
		for code, row := range round {
			want, ok := last[code]
			if !ok {
				t.Fatalf("%s roster changed on %s", kind, code)
			}
			changed = changed || row.NetInflow != want.NetInflow
		}
	}
	if !changed || last[selected].Code == "" {
		t.Fatalf("%s evidence did not establish an update and the selected board %s", kind, selected)
	}
	table, err := capability.FundFlowSnapshotTable(kind)
	if err != nil {
		t.Fatal(err)
	}
	for _, round := range rounds {
		rows := make([]thsFundReplaySnap, 0, len(round))
		for _, row := range round {
			rows = append(rows, row)
		}
		if err := db.Dao.Table(table).CreateInBatches(rows, 200).Error; err != nil {
			t.Fatalf("write isolated %s capture: %v", kind, err)
		}
	}
	latest := timestamps[len(timestamps)-1]
	day := latest[:10]
	assertTHSFundReplayRank(t, kind, day, last)
	points, gotKind, err := capability.BoardFlowPoints(db.Dao, selected, day)
	if err != nil || gotKind != kind || len(points) != len(rounds) {
		t.Fatalf("%s single board %s: %s, %+v, %v", kind, selected, gotKind, points, err)
	}
	for i, point := range points {
		if point.Time != timestamps[i][11:16] || point.MainNet != float64(rounds[i][selected].NetInflow) {
			t.Fatalf("%s single board %s observation %d differs from capture: %+v", kind, selected, i, point)
		}
	}
	lines := capability.ReadBoardFlowLines(db.Dao, kind, 8)
	if lines.Error != "" || lines.Kind != kind || lines.Total != len(last) || lines.FetchedAt != latest ||
		lines.Date != day || lines.AsOf != "" {
		t.Fatalf("%s heatmap capture metadata mismatch: %+v", kind, lines)
	}
	var positive, negative []int64
	for _, row := range last {
		switch {
		case row.NetInflow > 0:
			positive = append(positive, row.NetInflow)
		case row.NetInflow < 0:
			negative = append(negative, row.NetInflow)
		}
	}
	slices.Sort(positive)
	slices.Reverse(positive)
	slices.Sort(negative)
	assertTHSFundReplayHeatmapRanks(t, kind+" inflow", lines.Inflow, positive[:min(8, len(positive))])
	assertTHSFundReplayHeatmapRanks(t, kind+" outflow", lines.Outflow, negative[:min(8, len(negative))])
	index := make(map[string]int, len(lines.Times))
	for i, clock := range lines.Times {
		index[clock] = i
	}
	for _, line := range append(lines.Inflow, lines.Outflow...) {
		if row, ok := last[line.Code]; !ok || line.Name != row.Name || line.Last != float64(row.NetInflow) {
			t.Fatalf("%s latest heatmap point mismatch for %s", kind, line.Code)
		}
		buckets := make(map[int]float64, len(timestamps))
		for i, at := range timestamps {
			if bucket, ok := capability.FlowBucketOf(at, index); ok {
				buckets[bucket] = float64(rounds[i][line.Code].NetInflow)
			}
		}
		if len(line.Values) != len(lines.Times) || len(buckets) == 0 {
			t.Fatalf("%s heatmap bucket dimensions mismatch for %s", kind, line.Code)
		}
		for i, value := range line.Values {
			expected, ok := buckets[i]
			if (value != nil) != ok || (ok && *value != expected) {
				t.Fatalf("%s heatmap bucket %d mismatch for %s", kind, i, line.Code)
			}
		}
	}
	t.Logf("%s: %d complete rounds, %d boards; rank, %s series and heatmap matched observation data through %s", kind, len(rounds), len(last), selected, latest)
}

func assertTHSFundReplayHeatmapRanks(t *testing.T, side string, lines []capability.BoardFlowLine, want []int64) {
	t.Helper()
	if len(lines) != len(want) {
		t.Fatalf("%s heatmap rank size = %d, want %d", side, len(lines), len(want))
	}
	seen := make(map[string]bool, len(lines))
	for i, line := range lines {
		if seen[line.Code] || line.Last != float64(want[i]) {
			t.Fatalf("%s heatmap rank %d was %s with %v, want %d yuan", side, i+1, line.Code, line.Last, want[i])
		}
		seen[line.Code] = true
	}
}

func assertTHSFundReplayRank(t *testing.T, kind, day string, expected map[string]thsFundReplaySnap) {
	t.Helper()
	var got []thsFundReplaySnap
	if kind == FundFlowBoardIndustry {
		rows, err := NewBKFundFlowApi().GetBKFundFlowTopListByDate(day, len(expected))
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range rows {
			got = append(got, thsFundReplaySnap{row.Code, row.Name, row.NetInflow, row.SnapTime})
		}
	} else {
		rows, err := NewConceptFundFlowApi().GetConceptFundFlowTopListByDate(day, len(expected))
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range rows {
			got = append(got, thsFundReplaySnap{row.Code, row.Name, row.NetInflow, row.SnapTime})
		}
	}
	if len(got) != len(expected) {
		t.Fatalf("%s latest rank coverage = %d, want %d", kind, len(got), len(expected))
	}
	seen := make(map[string]bool, len(got))
	for i, row := range got {
		if seen[row.Code] || row != expected[row.Code] || (i > 0 && row.NetInflow > got[i-1].NetInflow) {
			t.Fatalf("%s latest rank row %d mismatch: %+v", kind, i+1, row)
		}
		seen[row.Code] = true
	}
}

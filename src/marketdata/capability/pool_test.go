package capability

import (
	"context"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
)

func TestPoolSnapshotArchiveSelectionAndEmpty(t *testing.T) {
	root := poolDays{}
	usePools(t, root)
	writePoolDay(t, root, "20261110", map[string]string{"zt": `{"c":"000530","lbc":2}`})
	writePoolDay(t, root, "20261111", nil)
	packet := PoolSnapshot(t.Context(), PoolInput{})
	state := packet.Data.CurrentState.(poolCurrent)
	if packet.Status != "empty" || state.Date != "2026-11-11" || state.ZT == nil || len(state.ZT) != 0 ||
		state.Counts["zt"] != 0 || state.Counts["seal_rate"] != nil || state.Counts["y_avg_change"] != nil ||
		packet.Data.Process != nil || *packet.FetchedAt != "2026-11-12 15:30:00" {
		t.Fatalf("latest true empty archive: %+v, %+v", packet, state)
	}
	if _, err := packet.JSON(); err != nil {
		t.Fatal(err)
	}

	for _, date := range []string{"2026-11-09", "2026-11-12"} {
		p := PoolSnapshot(t.Context(), PoolInput{Date: date})
		if p.Status != "unavailable" || p.Data != nil || p.Errors["source"] == "" || *p.Params["date"].(*string) != date {
			t.Fatalf("missing explicit day switched archive: %+v", p)
		}
	}
	root["20261112"] = nil // 这一天的记录读不出来
	p := PoolSnapshot(t.Context(), PoolInput{})
	if p.Status != "unavailable" || p.Data != nil || p.Errors["source"] == "" {
		t.Fatalf("broken latest switched to older archive: %+v", p)
	}
}

func TestPoolSnapshotNamesActualSourcesForDerivedYesterdayPool(t *testing.T) {
	const derived = "ths-datacenter+tdx-daily-package"
	old := poolSnapshotFn
	t.Cleanup(func() { poolSnapshotFn = old })
	poolSnapshotFn = func(context.Context, string) market.PoolSnapshot {
		return market.PoolSnapshot{
			Date: "20261120", Status: contract.StatusOK, Provider: derived,
			ZT: []market.PoolStock{{Code: "000001", Reason: "测试原因"}},
			ZB: []market.PoolStock{}, DT: []market.PoolStock{}, YZT: []market.PoolStock{},
		}
	}
	got := PoolSnapshot(t.Context(), PoolInput{Date: "2026-11-20"})
	if got.Data == nil {
		t.Fatalf("pool data unavailable: %+v", got)
	}
	evidence := got.Data.Evidence.(map[string]any)
	for pool, want := range map[string]string{
		"ZT": "ths-datacenter", "ZB": "ths-datacenter", "DT": "ths-datacenter", "YZT": derived,
	} {
		if entry := evidence[pool].(map[string]any); entry["provider"] != want {
			t.Errorf("%s provider=%v, want %s", pool, entry["provider"], want)
		}
	}
	if evidence["THS"].(map[string]any)["status"] != "ok" {
		t.Errorf("THS evidence=%v", evidence["THS"])
	}
}

func TestPoolSnapshotKeepsUnknownAndTHSFailure(t *testing.T) {
	root := poolDays{}
	usePools(t, root)
	writePoolDay(t, root, "20261111", map[string]string{
		"zt": `{"c":"000530","n":"A","p":"-","zdp":0,"lbc":"--","zbc":0}`,
		"zb": "corrupt", "dt": "missing", "ths": "corrupt",
		"yzt": `{"c":"000531","n":"B","p":null,"ztp":11000,"ylbc":1,"zdp":0}`,
	})
	packet := PoolSnapshot(t.Context(), PoolInput{Date: "20261111"})
	if packet.Status != "partial" || len(packet.Errors) != 3 || packet.Errors["ZB"] == "" || packet.Errors["DT"] == "" || packet.Errors["THS"] == "" {
		t.Fatalf("source failures: %+v", packet)
	}
	state := packet.Data.CurrentState.(poolCurrent)
	if len(state.ZT) != 1 || state.ZT[0].Price != nil || state.ZT[0].BoardCount != nil ||
		state.ZT[0].ChangePct == nil || *state.ZT[0].ChangePct != 0 || state.ZT[0].SealBreaks == nil || *state.ZT[0].SealBreaks != 0 {
		t.Fatalf("source missing values or zero: %+v", state.ZT)
	}
	if state.Counts["zt"] != 1 || state.Counts["zb"] != nil || state.Counts["dt"] != nil || state.Counts["lian_ban"] != nil ||
		state.Counts["seal_rate"] != nil || state.Counts["y_rate"] != nil || state.Counts["y_avg_change"] != float64(0) ||
		state.ZB != nil || state.DT != nil || len(state.Promotion) != 1 || state.Promotion[0].Promoted != nil || state.Promotion[0].Rate != nil {
		t.Fatalf("derived fields or pool rows: %+v", state)
	}
	if _, err := packet.JSON(); err != nil {
		t.Fatal(err)
	}
}

func TestPoolSnapshotKeepsEachFailureWithoutRows(t *testing.T) {
	root := poolDays{}
	usePools(t, root)
	writePoolDay(t, root, "20261111", map[string]string{"zt": "corrupt", "zb": "corrupt", "dt": "missing", "yzt": "missing"})
	p := PoolSnapshot(t.Context(), PoolInput{Date: "20261111"})
	if p.Status != "unavailable" || p.Data != nil {
		t.Fatalf("bad archive: %+v", p)
	}
	for _, key := range []string{"ZT", "ZB", "DT", "YZT"} {
		if p.Errors[key] == "" {
			t.Errorf("missing error for %s", key)
		}
	}
	if _, err := p.JSON(); err != nil {
		t.Fatal(err)
	}
}

func TestPoolViewsPreserveWholeArchiveStatistics(t *testing.T) {
	root := poolDays{}
	usePools(t, root)
	writePoolDay(t, root, "20261111", map[string]string{
		"zt":  `{"c":"000530","lbc":2},{"c":"000531","lbc":2}`,
		"zb":  `{"c":"000531"}`,
		"dt":  "missing",
		"yzt": `{"c":"000530","ylbc":1,"p":1000,"ztp":1000,"zdp":0}`,
	})

	full := PoolSnapshot(t.Context(), PoolInput{}).Data.CurrentState.(poolCurrent)
	if full.Selection != nil || len(full.ZT) != 2 || len(full.Ladder[0].Codes) != 2 {
		t.Fatalf("full default changed: %+v", full)
	}
	summary := PoolSnapshot(t.Context(), PoolInput{View: "summary"}).Data.CurrentState.(poolCurrent)
	if summary.Selection.StatsScope != "whole_archive" || summary.Counts["zt"] != 2 ||
		summary.ZT != nil || summary.ZB != nil || summary.YZT != nil || summary.Ladder[0].Count != 2 || summary.Ladder[0].Codes != nil {
		t.Fatalf("summary = %+v", summary)
	}
	for pool, detail := range summary.Selection.MemberDetails {
		if detail.Status != "not_requested" || detail.ReturnedRows != nil {
			t.Fatalf("summary member details for %s = %+v", pool, detail)
		}
	}

	packet := PoolSnapshot(t.Context(), PoolInput{Pool: "ZT", Code: "000530.SZ"})
	selected := packet.Data.CurrentState.(poolCurrent)
	details := selected.Selection.MemberDetails
	if selected.Selection.StatsScope != "whole_archive" || selected.Counts["zt"] != 2 ||
		selected.Counts["zb"] != 1 || len(selected.ZT) != 1 || selected.ZT[0].Code != "000530" ||
		selected.ZB != nil || details["zt"].Status != "ok" || *details["zt"].ReturnedRows != 1 || details["zb"].Status != "not_requested" {
		t.Fatalf("selected = %+v, details = %+v", selected, details)
	}
	packet = PoolSnapshot(t.Context(), PoolInput{Code: "000530"})
	selected = packet.Data.CurrentState.(poolCurrent)
	details = selected.Selection.MemberDetails
	if selected.ZB == nil || len(selected.ZB) != 0 || details["zb"].Status != "empty" || *details["zb"].ReturnedRows != 0 ||
		details["dt"].Status != "unavailable" || details["dt"].ReturnedRows != nil || selected.Counts["dt"] != nil {
		t.Fatalf("empty filtered pool confused with unavailable: %+v / %+v", selected, details)
	}
	if packet := PoolSnapshot(t.Context(), PoolInput{View: "summary", Code: "000530"}); packet.Errors["view"] == "" {
		t.Fatalf("incompatible selection was accepted: %+v", packet)
	}
}

func TestPoolSnapshotPreservesStaleStatus(t *testing.T) {
	old := poolSnapshotFn
	t.Cleanup(func() { poolSnapshotFn = old })
	price := 10.5
	poolSnapshotFn = func(_ context.Context, _ string) market.PoolSnapshot {
		return market.PoolSnapshot{
			Date:      "20261125",
			Status:    contract.StatusStale,
			Layer:     "live",
			Provider:  "ths-datacenter+tdx-daily-package",
			FetchedAt: "2026-11-25 14:55:00",
			Issues:    []contract.Issue{{Code: "providers_failed", Severity: contract.SeverityError, Detail: "所有来源均不可用"}},
			ZT:        []market.PoolStock{{Code: "000001", Name: "平安银行", Price: &price}},
			ZB:        []market.PoolStock{},
			DT:        []market.PoolStock{},
			YZT:       []market.PoolStock{},
		}
	}
	p := PoolSnapshot(t.Context(), PoolInput{Date: "2026-11-25"})
	if p.Status != "stale" || p.Data == nil || p.AsOf == nil || *p.AsOf != "2026-11-25" {
		t.Fatalf("expected stale status with preserved rows, got %+v", p)
	}
	if len(p.Data.Gaps) == 0 {
		t.Fatalf("expected stale issue detail in gaps, got %+v", p.Data.Gaps)
	}
}

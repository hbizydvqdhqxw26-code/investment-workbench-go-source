package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/client"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/tidwall/gjson"
)

func TestFullMarketEntriesPrepareOnline(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"review", []string{"review", "market", "--date", "2026-12-04", "--days", "1"}},
		{"cost", []string{"review", "cost-matrix", "--date", "2026-12-04", "--code", "sh600000"}},
		{"scan", []string{"screen", "scan", "--date", "2026-12-04", "--expr", "CLOSE>0", "--limit", "1"}},
		{"study", []string{"screen", "study", "--from", "2026-12-02", "--to", "2026-12-03", "--expr", "CLOSE>0", "--horizons", "1", "--max-hits", "1"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "data")
			run := func(mode, path string, prefix ...string) gjson.Result {
				cmd := storeChild(t, path, append(prefix, tc.args...)...)
				cmd.Env = append(cmd.Env, productStoreChild+"="+mode)
				return readChildPacket(t, cmd)
			}
			online := run("prepare-recorded", dir)
			if online.Get("status").String() == "unavailable" || online.Get("data.current_state").Type == gjson.Null {
				t.Fatalf("cold online query returned no business data: %s", online.Raw)
			}
			offline := run("prepare-recorded", dir, "--offline")
			for _, field := range []string{"data.current_state", "data.process"} {
				if !bytes.Equal(businessState(t, online.Get(field).Raw), businessState(t, offline.Get(field).Raw)) {
					t.Fatalf("%s differs after offline restart\nonline=%s\noffline=%s", field, online.Get(field).Raw, offline.Get(field).Raw)
				}
			}
			short := run("prepare-short", filepath.Join(t.TempDir(), "data"))
			if short.Get("status").String() != "partial" ||
				!short.Get("data.process.preparation.budget_exhausted").Bool() ||
				short.Get("data.process.preparation.resume_command").String() == "" ||
				len(short.Get("data.process.preparation.missing_dates").Array()) == 0 {
				t.Fatalf("short-budget query did not report resumable gaps: %s", short.Raw)
			}
		})
	}
}

// TDX daily archives are intentionally excluded from the existing HTTP tape.
// Supply deterministic stock rows at the same fetch boundary for this test only.
func preparationTDXRows(ctx context.Context, date string) ([]market.TDXDailyRow, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	rows := make([]market.TDXDailyRow, 1100)
	for i := range rows {
		rows[i] = market.TDXDailyRow{Date: date, Market: "sh", Code: fmt.Sprint(600000 + i), Name: "回放样本",
			Open: 10, High: 10.2, Low: 9.9, Close: 10, PrevClose: 10, Volume: 200000, AmountYuan: 2000000}
	}
	return rows, nil
}

func TestPreparationChainColdStart(t *testing.T) {
	tp, now := productStoreTape(t)
	useTape(t, tp)
	t.Cleanup(resolve.FreezeSystemNow(now))
	cases := []struct {
		name  string
		query []string
		tool  string
		input string
	}{
		{"search", []string{"stock", "search", "--query", "600519"}, "security_search", `{"query":"600519"}`},
		{"bars", storeBarsQuery, "daily_bars", `{"code":"sh600519","start_date":"2026-11-02","end_date":"2026-11-06"}`},
		{"pools", storePoolQuery, "pool_snapshot", `{"date":"2026-12-04","view":"summary"}`},
		{"breadth", []string{"market", "state", "--view", "history", "--days", "3"}, "market_state", `{"view":"history","days":3}`},
		{"review", []string{"review", "market", "--date", "2026-12-04"}, "review_market", `{"date":"2026-12-04"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "data")
			run := func(prefix ...string) *exec.Cmd {
				cmd := storeChild(t, dir, append(prefix, tc.query...)...)
				cmd.Env = append(cmd.Env, productStoreChild+"=prepare")
				return cmd
			}
			plan := readChildPacket(t, run("data", "plan", "--"))
			if plan.Get("projection").String() != "data_plan" || len(plan.Get("data.current_state.need_online").Array()) == 0 {
				t.Fatalf("cold plan must explain what to fetch: %s", plan.Raw)
			}
			if _, err := os.Stat(dir); !os.IsNotExist(err) {
				t.Fatalf("plan created data: %v", err)
			}
			prepare := readChildPacket(t, run("data", "prepare", "--"))
			offline := readChildPacket(t, run("--offline"))
			if prepare.Get("status").String() == "unavailable" || !prepare.Get("data.current_state").Exists() {
				t.Fatalf("prepare has no data: %s", prepare.Get("errors").Raw)
			}
			for _, field := range []string{"data.current_state", "data.process"} {
				if !bytes.Equal(businessState(t, prepare.Get(field).Raw), businessState(t, offline.Get(field).Raw)) {
					t.Fatalf("%s differs after reopening offline\nonline=%s\noffline=%s", field, prepare.Get(field).Raw, offline.Get(field).Raw)
				}
			}
			// 准备后离线结果完整（ok）时，兜底链上探到却缺的键（如磁带没录的通达信个股包）只留在 inputs，不算要联网补的。
			// 广度历史例外：磁带没录通达信指数包和一年前的交易日历，准备本身就是 partial，这几项是真缺口，plan 必须照实列出。
			after := readChildPacket(t, run("data", "plan", "--"))
			need := after.Get("data.current_state.need_online").Array()
			if tc.name != "breadth" {
				if status := after.Get("data.current_state.result_status").String(); status != "ok" || len(need) != 0 {
					t.Fatalf("plan after prepare: result %q, still asks to fetch %s", status, after.Get("data.current_state.need_online").Raw)
				}
			} else if prepare.Get("status").String() != "partial" || len(need) == 0 {
				t.Fatalf("breadth on the tape should stay partial with listed gaps: %s", after.Raw)
			}
			for _, k := range need {
				tapeGap := k.Get("dataset").String() == "raw.tdx.day" ||
					k.Get("dataset").String() == "trading_calendar" && k.Get("date").String() < "2026-11-01"
				if !tapeGap {
					t.Fatalf("unexpected gap after prepare: %s", k.Raw)
				}
			}
			conn, err := client.Open(client.Options{DataDir: dir, ConfigDir: t.TempDir(), Offline: true})
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			got, err := conn.Query(t.Context(), tc.tool, []byte(tc.input))
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(businessState(t, offline.Raw), businessState(t, string(got))) {
				t.Fatalf("Go client and CLI differ\ncli=%s\ngo=%s", offline.Raw, got)
			}
			t.Logf("need_online before=%d, missing inputs after=%d", len(plan.Get("data.current_state.need_online").Array()),
				len(after.Get(`data.current_state.inputs.#(state=="missing")#`).Array()))
		})
	}
}

func TestClientProfileAndPreparation(t *testing.T) {
	tp, now := productStoreTape(t)
	useTape(t, tp)
	t.Cleanup(resolve.FreezeSystemNow(now))
	t.Setenv("FUYAO_API_KEY", "test-key")
	t.Setenv("TICKFLOW_API_KEY", "")
	dir := filepath.Join(t.TempDir(), "data")
	profile := client.Options{DataDir: dir, ConfigDir: t.TempDir(), Writable: true}
	conn, err := client.Open(profile)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if another, err := client.Open(client.Options{DataDir: t.TempDir()}); err == nil {
		another.Close()
		t.Fatal("opened a different profile in the same process")
	}
	const op = "security_search"
	input := []byte(`{"query":"600519"}`)
	plan, err := conn.Plan(t.Context(), op, input)
	if err != nil || len(gjson.GetBytes(plan, "data.current_state.need_online").Array()) == 0 {
		t.Fatalf("client Plan missed the cold profile: %v", err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("client Plan created data: %v", err)
	}
	result, report, err := conn.Prepare(t.Context(), op, input)
	if err != nil || len(report.Written) == 0 || gjson.GetBytes(result, "status").String() != "ok" {
		t.Fatalf("client Prepare did not persist the resolved result: %v, %+v", err, report)
	}
	plan, err = conn.Plan(t.Context(), op, input)
	if err != nil || len(gjson.GetBytes(plan, "data.current_state.need_online").Array()) != 0 {
		t.Fatalf("client Plan did not see stored inputs: %v", err)
	}
}

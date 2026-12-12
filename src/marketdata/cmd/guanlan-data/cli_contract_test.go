package main

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"strings"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/capability"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"

	"github.com/tidwall/gjson"
)

// TestCLIStandardContract 锁定标准 CLI 合同：版本/帮助写 stdout、语义退出码、
// stdout/stderr 隔离、旧命令兼容、--format md 零整包倾倒与 24KB 上限、--fields 白名单。
func TestCLIStandardContract(t *testing.T) {
	exec := func(args ...string) (string, string, error) {
		var out, stderr bytes.Buffer
		err := run(t.Context(), args, &out, &stderr)
		return out.String(), stderr.String(), err
	}

	t.Run("version and help go to stdout with exit 0", func(t *testing.T) {
		for _, args := range [][]string{{"--version"}, {"version"}} {
			out, _, err := exec(args...)
			if err != nil || !strings.Contains(out, "guanlan-data") || !strings.Contains(out, "protocol") {
				t.Fatalf("%v: err=%v out=%q", args, err, out)
			}
		}
		out, _, err := exec("market", "state", "--help")
		if err != nil || !strings.Contains(out, "{full|state|process|positions|history|background}") {
			t.Fatalf("subcommand help must list enum on stdout: err=%v out=%q", err, out)
		}
		out, _, err = exec("--help")
		for _, domain := range []string{"market", "pool", "board", "stock", "lhb", "news", "screen", "review", "history", "data", "probe", "mcp"} {
			if err != nil || !strings.Contains(out, domain) {
				t.Fatalf("root help missing domain %q: %v", domain, err)
			}
		}
		if strings.Contains(out, "market-state") {
			t.Fatal("legacy flat commands must stay hidden from root help")
		}
	})

	t.Run("usage errors exit 2 on new commands", func(t *testing.T) {
		cases := [][]string{
			{"market", "state", "--view", "bogus"},
			{"market", "state", "--no-such-flag"},
			{"market", "state", "extra"},
			{"no-such-command"},
			{"data", "time", "--format", "xml"},
		}
		for _, args := range cases {
			out, _, err := exec(args...)
			if exitCodeFor(err) != exitUsage {
				t.Fatalf("%v: exit=%d err=%v", args, exitCodeFor(err), err)
			}
			if out != "" {
				t.Fatalf("%v: usage error must not write stdout: %q", args, out)
			}
		}
	})

	t.Run("legacy flat commands keep old exit semantics", func(t *testing.T) {
		_, _, err := exec("market-state", "--view", "bogus-view-is-validated-in-packet", "--no-such-flag")
		if err == nil || exitCodeFor(err) != exitError {
			t.Fatalf("legacy flag error must keep exit 1: %d %v", exitCodeFor(err), err)
		}
	})

	t.Run("runtime error exits 1 and stdout stays clean", func(t *testing.T) {
		out, _, err := exec("data", "time", "--timezone", "America/Not_A_Zone")
		if exitCodeFor(err) != exitError || out != "" || !strings.Contains(err.Error(), "Not_A_Zone") {
			t.Fatalf("exit=%d out=%q err=%v", exitCodeFor(err), out, err)
		}
	})

	t.Run("unavailable packet exits 1 but still writes one C06 packet to stdout", func(t *testing.T) {
		out, stderr, err := exec("history", "bars", "--code", "sh600519", "--period", "1d", "--from", "2026-11-04", "--to", "2026-11-03")
		if exitCodeFor(err) == exitOK {
			t.Fatalf("expected non-zero exit for unavailable packet, out=%s", out)
		}
		if verr := contract.ValidatePacket([]byte(strings.TrimSpace(out))); verr != nil {
			t.Fatalf("stdout must be one C06 packet: %v %q", verr, out)
		}
		if gjson.Get(out, "status").String() != "unavailable" || !strings.Contains(stderr, "historical_bars") {
			t.Fatalf("stderr summary missing: %q", stderr)
		}
	})

	t.Run("successful packet exits 0", func(t *testing.T) {
		out, _, err := exec("data", "time", "--timezone", "Asia/Shanghai")
		if err != nil || gjson.Get(out, "status").String() != "ok" {
			t.Fatalf("err=%v out=%s", err, out)
		}
	})
}

func TestMarkdownRendererHasNoJSONDumpAndStaysBounded(t *testing.T) {
	rows := make([]map[string]any, 600)
	for i := range rows {
		rows[i] = map[string]any{"code": fmt.Sprintf("sh60%04d", i), "name": "中文长名称|含竖线", "note": strings.Repeat("甲", 40)}
	}
	process := map[string]any{"indices": strings.Repeat("9", 70000)}
	p := capability.Packet{
		Layer: "frozen", Provider: strPtr("fixture"), Projection: "fixture_rows", Params: map[string]any{},
		Status: contract.StatusOK, Errors: map[string]string{}, Units: map[string]string{"code": "代码"},
		Data: &capability.Result{CurrentState: map[string]any{"rows": rows}, Process: process, Gaps: []string{"样例缺口"}},
	}
	raw, err := p.JSON()
	if err != nil {
		t.Fatal(err)
	}
	var md bytes.Buffer
	if err := emitRawPacket(&md, &bytes.Buffer{}, raw, outputOpts{format: "md"}); err != nil {
		t.Fatal(err)
	}
	text := md.String()
	if strings.Contains(text, "```json") {
		t.Fatal("markdown must not dump the whole packet as a JSON block")
	}
	if len(text) > maxMarkdownBytes {
		t.Fatalf("markdown %d bytes exceeds %d", len(text), maxMarkdownBytes)
	}
	if !strings.Contains(text, "fixture_rows · ok") || !strings.Contains(text, "样例缺口") || !strings.Contains(text, `中文长名称\|含竖线`) {
		t.Fatalf("missing header, gaps or escaped cell:\n%s", text[:min(800, len(text))])
	}

	multi := capability.Packet{
		Layer: "frozen", Provider: strPtr("fixture"), Projection: "fixture_sections", Params: map[string]any{},
		Status: contract.StatusOK, Errors: map[string]string{},
		Data: &capability.Result{CurrentState: map[string]any{
			"buyers":  []map[string]any{{"seat": "甲", "net": 1}},
			"sellers": []map[string]any{{"seat": "乙", "net": -2}},
			"total":   3,
		}, Gaps: []string{}},
	}
	raw, err = multi.JSON()
	if err != nil {
		t.Fatal(err)
	}
	md.Reset()
	if err := emitRawPacket(&md, &bytes.Buffer{}, raw, outputOpts{format: "md"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(md.String(), "### buyers (1)") || !strings.Contains(md.String(), "### sellers (1)") || !strings.Contains(md.String(), "- total  3") {
		t.Fatalf("multi-section rendering failed:\n%s", md.String())
	}
}

func TestFieldsWhitelistAndCSVMetadata(t *testing.T) {
	p := capability.Packet{
		Layer: "frozen", Provider: strPtr("fixture"), Projection: "fixture_rows", Params: map[string]any{},
		Status: contract.StatusOK, Errors: map[string]string{},
		Data: &capability.Result{CurrentState: map[string]any{"rows": []map[string]any{
			{"code": "sh600519", "close": 11, "amount": int64(9007199254740993)},
		}}, Gaps: []string{}},
	}
	raw, err := p.JSON()
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := emitRawPacket(&out, &bytes.Buffer{}, raw, outputOpts{format: "json", fields: []string{"code", "amount"}}); err != nil {
		t.Fatal(err)
	}
	row := gjson.Get(out.String(), "data.current_state.rows.0")
	if row.Get("close").Exists() || row.Get("code").String() != "sh600519" || !strings.Contains(out.String(), "9007199254740993") {
		t.Fatalf("fields trim or big-int fidelity failed: %s", out.String())
	}
	err = emitRawPacket(&bytes.Buffer{}, &bytes.Buffer{}, raw, outputOpts{format: "json", fields: []string{"clsoe"}})
	if exitCodeFor(err) != exitUsage || !strings.Contains(err.Error(), "available fields: amount, close, code") {
		t.Fatalf("misspelled field must list available fields: %v", err)
	}
	scalar := capability.Packet{
		Layer: "frozen", Provider: strPtr("fixture"), Projection: "fixture_scalar", Params: map[string]any{},
		Status: contract.StatusOK, Errors: map[string]string{},
		Data: &capability.Result{CurrentState: map[string]any{"timezone": "Asia/Shanghai"}, Gaps: []string{}},
	}
	rawScalar, _ := scalar.JSON()
	if err := emitRawPacket(&bytes.Buffer{}, &bytes.Buffer{}, rawScalar, outputOpts{format: "json", fields: []string{"timezone"}}); exitCodeFor(err) != exitUsage {
		t.Fatalf("non-tabular projection must reject --fields: %v", err)
	}
	out.Reset()
	if err := emitRawPacket(&out, &bytes.Buffer{}, raw, outputOpts{format: "csv"}); err != nil {
		t.Fatal(err)
	}
	records, err := csv.NewReader(strings.NewReader(out.String())).ReadAll()
	if err != nil || len(records) != 3 || records[0][0] != "_record" || records[0][1] != "_metadata" || records[1][0] != "packet" || records[2][0] != "row" {
		t.Fatalf("csv _metadata layout changed: %v %v", records, err)
	}
}

func strPtr(s string) *string { return &s }

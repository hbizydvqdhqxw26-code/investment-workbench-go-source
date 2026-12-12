package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
)

func TestM4aCLIHelpAndHints(t *testing.T) {
	help := func(t *testing.T, args ...string) (string, string) {
		t.Helper()
		var stdout, stderr bytes.Buffer
		if err := run(t.Context(), args, &stdout, &stderr); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		return stdout.String(), stderr.String()
	}

	t.Run("daily bars describes all adjustment modes", func(t *testing.T) {
		stdout, _ := help(t, "stock", "--help")
		if !strings.Contains(stdout, "--adjust none|qfq|hfq") || strings.Contains(stdout, "Unadjusted") {
			t.Fatalf("stock help must advertise the adjustment choices in the bars description:\n%s", stdout)
		}
	})

	t.Run("LHB subcommands explain each view on stdout", func(t *testing.T) {
		seen := make(map[string]string)
		for _, view := range []string{"summary", "cross", "rank", "seats"} {
			stdout, stderr := help(t, "lhb", view, "--help")
			short, _, _ := strings.Cut(strings.TrimSpace(stdout), "\n")
			if short == "" || stderr != "" {
				t.Errorf("lhb %s --help must write help to stdout, got stdout=%q stderr=%q", view, stdout, stderr)
				continue
			}
			if previous := seen[short]; previous != "" {
				t.Errorf("lhb %s and %s share the same description: %q", previous, view, short)
			}
			seen[short] = view
			if view == "seats" && !strings.Contains(short, "--code") {
				t.Errorf("lhb seats description must mention required --code: %q", short)
			}
		}
	})

	t.Run("partial daily preparation explains how to resume", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "data with spaces")
		cmd := storeChild(t, dir, "screen", "scan", "--date", "2026-12-04", "--expr", "CLOSE > 0", "--limit", "1")
		cmd.Env = append(cmd.Env, productStoreChild+"=prepare-short")
		packet := readChildPacket(t, cmd)
		if packet.Get("status").String() != "partial" || len(packet.Get("data.process.preparation.missing_dates").Array()) == 0 {
			t.Fatalf("expected partial because of a missing TDX daily bundle: %s", packet.Raw)
		}
		want := "guanlan-data data prepare -- --data-dir '" + dir + "' screen scan --date 2026-12-04 --expr 'CLOSE > 0' --limit 1"
		note := packet.Get("note").String()
		if !strings.Contains(note, want) {
			t.Fatalf("partial note has no command to resume the original query: %q, want %q", note, want)
		}
	})
}

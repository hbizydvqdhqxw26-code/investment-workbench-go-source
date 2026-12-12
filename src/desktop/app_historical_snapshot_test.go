package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/capability"
)

func TestReadHistoricalSnapshotBinding(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	app := &App{ctx: ctx}
	input := capability.HistoricalSnapshotInput{Action: "coverage"}
	config := filepath.Join(t.TempDir(), "config.json")
	t.Setenv("WB_SNAPSHOT_CONFIG", config)
	if err := os.WriteFile(config, []byte(`{"python":"config.json","script":"config.json","snapshots":[{"date":"2026-10-23","time":"09:55","facts":"config.json"}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := app.ReadHistoricalSnapshot(input)
	if err != nil {
		t.Fatal(err)
	}
	want, err := capability.HistoricalSnapshot(ctx, input)
	if err != nil || got != string(want) || !strings.Contains(got, "2026-10-23") {
		t.Fatalf("binding didn't return configured coverage: %s (%v)", got, err)
	}
	t.Setenv("WB_SNAPSHOT_CONFIG", filepath.Join(t.TempDir(), "missing.json"))
	got, err = app.ReadHistoricalSnapshot(input)
	if err != nil || !strings.Contains(got, "历史快照配置不可读") {
		t.Fatalf("binding didn't return configuration failure packet: %s (%v)", got, err)
	}
	cancel()
	got, err = app.ReadHistoricalSnapshot(input)
	if got != "" || !errors.Is(err, context.Canceled) {
		t.Fatalf("binding didn't use app context: %s (%v)", got, err)
	}
}

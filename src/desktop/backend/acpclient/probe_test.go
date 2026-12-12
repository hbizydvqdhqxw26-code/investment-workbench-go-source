package acpclient

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestAgentCatalogLookupAndProbe(t *testing.T) {
	var catalog AgentCatalog
	decl, ok := catalog.LookupBuiltin("  CODEX ")
	if !ok || decl.ID != "codex" || len(decl.Argv) == 0 || decl.Argv[0] != "codex-acp" {
		t.Fatalf("LookupBuiltin(codex) = (%+v, %v)", decl, ok)
	}
	if _, ok := catalog.LookupBuiltin("nonexistent"); ok {
		t.Fatal("expected unknown agent lookup to fail")
	}

	binDir := t.TempDir()
	workDir := t.TempDir()
	exeName := "codex-acp"
	if runtime.GOOS == "windows" {
		exeName += ".exe"
	}
	fakeExe := filepath.Join(binDir, exeName)
	if err := os.WriteFile(fakeExe, []byte("stub"), 0o755); err != nil {
		t.Fatal(err)
	}

	factory := LaunchFactory{
		BaseEnv: func() []string {
			if runtime.GOOS == "windows" {
				return []string{"PATH=" + binDir, "PATHEXT=.EXE;.CMD;.BAT"}
			}
			return []string{"PATH=" + binDir}
		},
	}

	statuses := catalog.Probe(workDir, factory)
	if len(statuses) != len(catalog.Builtins()) {
		t.Fatalf("expected %d probe statuses, got %d", len(catalog.Builtins()), len(statuses))
	}
	byID := make(map[string]AgentProbeStatus, len(statuses))
	for _, s := range statuses {
		byID[s.ID] = s
	}
	if !byID["codex"].Available || !strings.EqualFold(byID["codex"].ExecutablePath, fakeExe) {
		t.Fatalf("expected codex available at %s, got %+v", fakeExe, byID["codex"])
	}
	if byID["claude"].Available || byID["claude"].Reason == "" {
		t.Fatalf("expected claude unavailable with reason, got %+v", byID["claude"])
	}
}

func TestIsExpectedShutdownExit(t *testing.T) {
	if !isExpectedShutdownExit(nil) {
		t.Fatal("nil error should be accepted")
	}
	if !isExpectedShutdownExit(context.DeadlineExceeded) {
		t.Fatal("graceful deadline exceeded after successful forceStop should be accepted")
	}
	if !isExpectedShutdownExit(errors.Join(context.DeadlineExceeded, nil)) {
		t.Fatal("joined deadline exceeded should be accepted")
	}
	realErr := errors.New("job termination failed")
	if isExpectedShutdownExit(errors.Join(context.DeadlineExceeded, realErr)) {
		t.Fatal("joined real cleanup error must not be hidden")
	}
}

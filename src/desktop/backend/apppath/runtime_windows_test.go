package apppath

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func isolateRuntimeConfig(t *testing.T) (configDir, fixedExe string) {
	t.Helper()
	appData, localData := t.TempDir(), t.TempDir()
	t.Setenv("GUANLAN_MCP_CONFIG_DIR", "")
	t.Setenv("APPDATA", appData)
	t.Setenv("LOCALAPPDATA", localData)
	t.Setenv("GO_STOCK_ROOT_DIR", "")
	return filepath.Join(appData, "Guanlan"), filepath.Join(localData, "Guanlan", "bin", mcpExeName)
}

func putFile(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestPublishMCPCompanionAndSyncExecutable(t *testing.T) {
	configDir, target := isolateRuntimeConfig(t)
	exeDir := t.TempDir()
	packaged := filepath.Join(exeDir, mcpExeName)
	putFile(t, packaged, "build 1")

	publish := func() {
		t.Helper()
		if _, err := PublishMCPCompanion(exeDir); err != nil {
			t.Fatal(err)
		}
	}
	publish()
	// 只发布程序与样例：不再给 CLI 发布桌面数据目录、stock.db 或快照配置。
	if _, err := os.Stat(filepath.Join(configDir, "runtime.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("runtime.json must not be published: %v", err)
	}
	var sample map[string]any
	if err := json.Unmarshal(readFile(t, filepath.Join(configDir, "mcp-config.json")), &sample); err != nil {
		t.Fatal(err)
	}
	wantSample := map[string]any{"mcpServers": map[string]any{"guanlan": map[string]any{
		"command": target, "args": []any{"mcp"},
	}}}
	if !reflect.DeepEqual(sample, wantSample) {
		t.Fatalf("MCP sample = %#v, want %#v", sample, wantSample)
	}
	if got := string(readFile(t, target)); got != "build 1" {
		t.Fatalf("first copy = %q", got)
	}
	stamp := time.Date(2025, 11, 1, 0, 0, 0, 0, time.UTC)
	if err := os.Chtimes(target, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	publish()
	if info, err := os.Stat(target); err != nil || !info.ModTime().Equal(stamp) {
		t.Fatalf("unchanged executable was rewritten: %v, %v", info, err)
	}
	// Same size is insufficient. Compare the SHA-256 before skipping the copy.
	putFile(t, packaged, "build 2")
	publish()
	if got := string(readFile(t, target)); got != "build 2" {
		t.Fatalf("updated copy = %q", got)
	}
	if err := os.Remove(packaged); err != nil {
		t.Fatal(err)
	}
	publish()
	if got := string(readFile(t, target)); got != "build 2" {
		t.Fatalf("existing copy when source is absent = %q", got)
	}
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	if _, err := PublishMCPCompanion(exeDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing package should surface a startup warning, got %v", err)
	}
}

func TestPublishWhileFixedExecutableIsLocked(t *testing.T) {
	configDir, target := isolateRuntimeConfig(t)
	exeDir := t.TempDir()
	putFile(t, target, "old executable")
	putFile(t, filepath.Join(exeDir, mcpExeName), "new executable")
	path, err := windows.UTF16PtrFromString(target)
	if err != nil {
		t.Fatal(err)
	}
	handle, err := windows.CreateFile(path, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil,
		windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(handle)
	if _, err := PublishMCPCompanion(exeDir); err == nil || !strings.Contains(err.Error(), "possibly in use by a client") {
		t.Fatalf("locked executable warning = %v", err)
	}
	if got := string(readFile(t, target)); got != "old executable" {
		t.Fatalf("locked executable contents = %q", got)
	}
	var sample struct {
		Servers map[string]struct{ Command string } `json:"mcpServers"`
	}
	if err := json.Unmarshal(readFile(t, filepath.Join(configDir, "mcp-config.json")), &sample); err != nil || sample.Servers["guanlan"].Command != target {
		t.Fatalf("mcp-config.json fallback = %+v, %v", sample, err)
	}
	for _, dir := range []string{configDir, filepath.Dir(target)} {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			if strings.Contains(entry.Name(), ".tmp-") {
				t.Errorf("leftover temporary file: %s", entry.Name())
			}
		}
	}
}

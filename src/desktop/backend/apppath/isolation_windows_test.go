package apppath

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestIsolatedRuntimePublication(t *testing.T) {
	global, fixed := isolateRuntimeConfig(t)
	putFile(t, filepath.Join(global, "runtime.json"), "global runtime sentinel")
	putFile(t, fixed, "global executable sentinel")
	state, source := t.TempDir(), t.TempDir()
	t.Setenv("GUANLAN_MCP_CONFIG_DIR", state)
	target := filepath.Join(state, mcpExeName)
	putFile(t, filepath.Join(source, mcpExeName), "isolated build")
	result, err := PublishMCPCompanion(source)
	if err != nil || result.MCPExecutable != target {
		t.Fatalf("publish=%+v err=%v", result, err)
	}
	if string(readFile(t, target)) != "isolated build" {
		t.Fatal("companion not synchronized")
	}
	var sample struct {
		Servers map[string]struct {
			Command string
			Env     map[string]string
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal(readFile(t, filepath.Join(state, "mcp-config.json")), &sample); err != nil {
		t.Fatal(err)
	}
	if sample.Servers["guanlan"].Command != target || sample.Servers["guanlan"].Env != nil {
		t.Fatalf("sample=%+v", sample)
	}
	if err := os.Remove(filepath.Join(source, mcpExeName)); err != nil {
		t.Fatal(err)
	}
	if _, err := PublishMCPCompanion(source); err != nil {
		t.Fatalf("prebuilt dev companion: %v", err)
	}
	if string(readFile(t, filepath.Join(global, "runtime.json"))) != "global runtime sentinel" || string(readFile(t, fixed)) != "global executable sentinel" {
		t.Fatal("global files changed")
	}
	entries, err := os.ReadDir(global)
	if err != nil || len(entries) != 1 {
		t.Fatalf("global writes: %v %v", entries, err)
	}
	t.Logf("isolated sample=%s companion=%s; global files unchanged", filepath.Join(state, "mcp-config.json"), target)
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	if _, err := PublishMCPCompanion(source); err == nil || !strings.Contains(err.Error(), target) {
		t.Fatalf("missing companion error=%v", err)
	}
	if err := os.Mkdir(target, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := PublishMCPCompanion(source); err == nil {
		t.Fatal("directory accepted as executable")
	}
}

func TestMCPStateDirExplicitOnly(t *testing.T) {
	global, _ := isolateRuntimeConfig(t)
	t.Setenv("GO_STOCK_INSTANCE", "guanlan-dev")
	t.Setenv("GO_STOCK_ROOT_DIR", t.TempDir())
	dir, isolated, err := MCPStateDir()
	if err != nil || isolated || dir != global {
		t.Fatalf("implicit isolation: %q %t %v", dir, isolated, err)
	}
	t.Chdir(t.TempDir())
	t.Setenv("GUANLAN_MCP_CONFIG_DIR", "mcp")
	dir, isolated, err = MCPStateDir()
	if err != nil || !isolated || !filepath.IsAbs(dir) {
		t.Fatalf("explicit isolation: %q %t %v", dir, isolated, err)
	}
}

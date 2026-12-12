//go:build windows

package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"go-stock/backend/apppath"
	"go-stock/backend/mcpbridge"
)

func TestDesktopMCPUIWindowsNamedPipeEndToEnd(t *testing.T) {
	t.Setenv("GUANLAN_MCP_CONFIG_DIR", "")
	t.Setenv("APPDATA", filepath.Join(t.TempDir(), "GuanlanTest"))

	var exec *desktopUIExecutor
	var dispatched atomic.Int32
	exec = newDesktopUIExecutor(nil, func(_ context.Context, event string, payload ...any) bool {
		if event != mcpUIExecEvent || len(payload) != 1 {
			return false
		}
		req := payload[0].(mcpUIExecRequest)
		dispatched.Add(1)
		go exec.Complete(req.CallID, `{"command":"`+req.CommandID+`","ok":true}`, "")
		return true
	})

	bridge, err := mcpbridge.Listen(t.Context(), exec, AllowedDesktopUICommands())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = bridge.Close() })
	if _, err := bridge.PublishLauncher(); err != nil {
		t.Fatal(err)
	}

	got, err := mcpbridge.CallDesktopUI(t.Context(), "stock.openContext", json.RawMessage(`{"code":"sh600519"}`))
	if err != nil || string(got) != `{"command":"stock.openContext","ok":true}` {
		t.Fatalf("named pipe round-trip: got=%s err=%v", got, err)
	}
	if dispatched.Load() != 1 {
		t.Fatalf("expected 1 dispatch, got %d", dispatched.Load())
	}

	if _, err := mcpbridge.CallDesktopUI(t.Context(), "settings.setAiConfig", json.RawMessage(`{}`)); !errors.Is(err, mcpbridge.ErrCommandNotAllowed) {
		t.Fatalf("destructive settings command should be denied, got %v", err)
	}
	if dispatched.Load() != 1 {
		t.Fatalf("denied command reached desktop executor")
	}
}

// TestDesktopUIMCPLauncherBinaryRoundTrip：固定启动器调起本程序的 --mcp-ui（测试里由 TestMain 顶替桌面 main 的同一分流），
// 界面 MCP 只给 guanlan_ui_execute，经命名管道走到桌面执行器；取数工具不在这里。
func TestDesktopUIMCPLauncherBinaryRoundTrip(t *testing.T) {
	tmp := t.TempDir()
	appData := filepath.Join(tmp, "appdata")
	localAppData := filepath.Join(tmp, "localappdata")
	for _, dir := range []string{appData, localAppData} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("GUANLAN_MCP_CONFIG_DIR", "")
	t.Setenv("APPDATA", appData)
	t.Setenv("LOCALAPPDATA", localAppData)

	var execBridge *desktopUIExecutor
	var calls atomic.Int32
	execBridge = newDesktopUIExecutor(nil, func(_ context.Context, event string, payload ...any) bool {
		if event != mcpUIExecEvent || len(payload) != 1 {
			return false
		}
		req := payload[0].(mcpUIExecRequest)
		calls.Add(1)
		reply, _ := json.Marshal(map[string]any{
			"ok":        true,
			"commandId": req.CommandID,
			"params":    json.RawMessage(req.Params),
		})
		go execBridge.Complete(req.CallID, string(reply), "")
		return true
	})

	bridge, err := mcpbridge.Listen(t.Context(), execBridge, AllowedDesktopUICommands())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = bridge.Close() })

	launch, err := bridge.PublishLauncher()
	if err != nil {
		t.Fatalf("PublishLauncher: %v", err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, launch.Command, launch.Args...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatalf("start launcher %q %v: %v", launch.Command, launch.Args, err)
	}
	t.Cleanup(func() {
		_ = stdin.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})

	reader := bufio.NewReader(stdout)
	send := func(msg map[string]any) {
		raw, err := json.Marshal(msg)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := stdin.Write(append(raw, '\n')); err != nil {
			t.Fatalf("write MCP request: %v", err)
		}
	}
	recv := func(expectID int) map[string]any {
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				t.Fatalf("read MCP response for id=%d: %v", expectID, err)
			}
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			var msg map[string]any
			if err := json.Unmarshal([]byte(line), &msg); err != nil {
				t.Fatalf("invalid JSON-RPC line %q: %v", line, err)
			}
			if id, ok := msg["id"].(float64); ok && int(id) == expectID {
				return msg
			}
		}
	}

	// 1. Handshake
	send(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
		"params": map[string]any{
			"protocolVersion": "2024-11-05",
			"capabilities":    map[string]any{},
			"clientInfo":      map[string]any{"name": "guanlan-1b-test", "version": "1.0.0"},
		},
	})
	initResp := recv(1)
	if initResp["error"] != nil {
		t.Fatalf("initialize error: %+v", initResp["error"])
	}
	send(map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized", "params": map[string]any{}})

	// 2. The UI server exposes only the desktop tool; data tools come from guanlan-data mcp.
	send(map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/list", "params": map[string]any{}})
	listResp := recv(2)
	listJSON, _ := json.Marshal(listResp["result"])
	if strings.Contains(string(listJSON), `"get_current_time"`) || !strings.Contains(string(listJSON), `"guanlan_ui_execute"`) {
		t.Fatalf("UI launcher tools: %s", listJSON)
	}

	// 4. Call real UI MCP tool guanlan_ui_execute over DPAPI + Windows named pipe
	send(map[string]any{
		"jsonrpc": "2.0",
		"id":      4,
		"method":  "tools/call",
		"params": map[string]any{
			"name": "guanlan_ui_execute",
			"arguments": map[string]any{
				"commandId": "stock.openContext",
				"params":    map[string]any{"code": "sh600519", "name": "贵州茅台"},
			},
		},
	})
	uiResp := recv(4)
	uiJSON, _ := json.Marshal(uiResp["result"])
	if uiResp["error"] != nil || !strings.Contains(string(uiJSON), "sh600519") || calls.Load() != 1 {
		t.Fatalf("guanlan_ui_execute round-trip failed: resp=%+v calls=%d", uiResp, calls.Load())
	}

	// 5. Verify disallowed command is rejected without reaching desktopUIExecutor
	send(map[string]any{
		"jsonrpc": "2.0",
		"id":      5,
		"method":  "tools/call",
		"params": map[string]any{
			"name": "guanlan_ui_execute",
			"arguments": map[string]any{
				"commandId": "settings.setAiConfig",
				"params":    map[string]any{},
			},
		},
	})
	denyResp := recv(5)
	denyJSON, _ := json.Marshal(denyResp)
	if calls.Load() != 1 || (!strings.Contains(string(denyJSON), `"isError":true`) && denyResp["error"] == nil) {
		t.Fatalf("disallowed command was not rejected cleanly: resp=%s calls=%d", denyJSON, calls.Load())
	}
}

func TestMCPConfigStatusCompanionLifecycle(t *testing.T) {
	for _, isolated := range []bool{false, true} {
		t.Run(fmt.Sprint("isolated=", isolated), func(t *testing.T) {
			t.Setenv("APPDATA", t.TempDir())
			t.Setenv("LOCALAPPDATA", t.TempDir())
			t.Setenv("GUANLAN_MCP_CONFIG_DIR", "")
			if isolated {
				t.Setenv("GUANLAN_MCP_CONFIG_DIR", t.TempDir())
			}
			source := t.TempDir()
			if err := os.WriteFile(filepath.Join(source, "guanlan-data.exe"), []byte("companion"), 0700); err != nil {
				t.Fatal(err)
			}
			result, err := apppath.PublishMCPCompanion(source)
			if err != nil {
				t.Fatal(err)
			}
			app := &App{}
			t.Cleanup(app.stopDesktopMCPBridge)
			app.startDesktopMCPBridge(t.Context(), result.MCPExecutable)
			servers := desktopMCPLaunchMap()
			if status := app.GetMCPConfigStatus(); !status.Running || servers["guanlan_data"].Command != result.MCPExecutable ||
				strings.Join(servers["guanlan_data"].Args, " ") != "mcp" || servers["guanlan_desktop"].Command != status.Command {
				t.Fatalf("live status=%+v servers=%+v", status, servers)
			}
			if err := os.Remove(result.MCPExecutable); err != nil {
				t.Fatal(err)
			}
			status := app.GetMCPConfigStatus()
			if status.Running || !strings.Contains(status.Error, result.MCPExecutable) || desktopMCPLaunchMap() != nil {
				t.Fatalf("deleted companion status=%+v", status)
			}
			t.Logf("deleted companion status=%+v", status)
			app.stopDesktopMCPBridge()
			app.startDesktopMCPBridge(t.Context(), result.MCPExecutable)
			if status := app.GetMCPConfigStatus(); status.Running || !strings.Contains(status.Error, result.MCPExecutable) || desktopMCPLaunchMap() != nil {
				t.Fatalf("missing at startup=%+v", status)
			}
			if err := os.Mkdir(result.MCPExecutable, 0700); err != nil {
				t.Fatal(err)
			}
			app.startDesktopMCPBridge(t.Context(), result.MCPExecutable)
			if status := app.GetMCPConfigStatus(); status.Running || !strings.Contains(status.Error, "not a regular file") {
				t.Fatalf("directory companion=%+v", status)
			}
		})
	}
}

// TestMain 让测试二进制在 --mcp-ui 下走与桌面 main 相同的界面 MCP 分流（启动器调起的是 os.Executable()）。
func TestMain(m *testing.M) {
	if serveMCPUI(os.Args) {
		os.Exit(0)
	}
	os.Exit(m.Run())
}

package mcpbridge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// TestMain 让测试二进制顶替桌面可执行文件：启动器以 UIServerArg 调起它时只跑界面 MCP，与桌面 main 的分支一致。
func TestMain(m *testing.M) {
	if len(os.Args) == 2 && os.Args[1] == UIServerArg {
		if err := ServeUI(context.Background()); err != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestUnifiedMCPLauncher(t *testing.T) {
	for _, mode := range []string{"global", "isolated"} {
		t.Run(mode, func(t *testing.T) { testUnifiedMCPLauncher(t, mode == "isolated") })
	}
}

func testUnifiedMCPLauncher(t *testing.T, isolated bool) {
	t.Setenv("GUANLAN_MCP_CONFIG_DIR", "")
	t.Setenv("APPDATA", filepath.Join(t.TempDir(), "Roaming Profile"))
	local := filepath.Join(t.TempDir(), "Local Program Cache")
	t.Setenv("LOCALAPPDATA", local)
	state := filepath.Join(os.Getenv("APPDATA"), "Guanlan")
	if isolated {
		state = filepath.Join(t.TempDir(), "Isolated MCP")
		t.Setenv("GUANLAN_MCP_CONFIG_DIR", state)
	}
	bridge, err := Listen(t.Context(), uiExecutorFunc(func(_ context.Context, cmdID string, params json.RawMessage) (json.RawMessage, error) {
		if cmdID != "stock.openContext" || string(params) != `{"code":"600519"}` {
			return nil, errors.New("unexpected UI intent")
		}
		return json.RawMessage(`{"opened":"600519"}`), nil
	}), []string{"stock.openContext"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = bridge.Close() })
	launch, err := bridge.PublishLauncher()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{launcherName, endpointName} {
		if _, err := os.Stat(filepath.Join(state, name)); err != nil {
			t.Fatal(err)
		}
	}
	if isolated {
		for _, path := range []string{filepath.Join(os.Getenv("APPDATA"), "Guanlan"), filepath.Join(local, "Guanlan")} {
			if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("global write: %s %v", path, err)
			}
		}
	}
	// 启动器只调起桌面可执行文件的界面模式，不再经过取数 CLI。
	script, err := os.ReadFile(filepath.Join(state, launcherName))
	if err != nil || bytes.Contains(script, []byte("guanlan-data")) || !bytes.Contains(script, []byte(UIServerArg)) {
		t.Fatalf("launcher script = %q, %v", script, err)
	}
	ctx, stop := context.WithTimeout(t.Context(), 30*time.Second)
	defer stop()
	child := exec.CommandContext(ctx, launch.Command, launch.Args...)
	child.Dir = t.TempDir()
	var stderr bytes.Buffer
	child.Stderr = &stderr
	client := mcp.NewClient(&mcp.Implementation{Name: "unified-launcher-test", Version: "1"}, nil)
	session, err := client.Connect(ctx, &mcp.CommandTransport{Command: child}, nil)
	if err != nil {
		t.Fatalf("connect to batch-launched stdio: %v\n%s", err, stderr.String())
	}
	defer session.Close()
	list, err := session.ListTools(ctx, nil)
	if err != nil || len(list.Tools) != 1 || list.Tools[0].Name != "guanlan_ui_execute" {
		t.Fatalf("UI MCP must serve exactly guanlan_ui_execute: %+v %v", list, err)
	}
	call := func() (string, bool) {
		t.Helper()
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "guanlan_ui_execute", Arguments: map[string]any{
			"commandId": "stock.openContext", "params": map[string]string{"code": "600519"}}})
		if err != nil || len(result.Content) != 1 {
			t.Fatalf("UI call returned a protocol error: %v", err)
		}
		content, ok := result.Content[0].(*mcp.TextContent)
		if !ok {
			t.Fatalf("content type = %T", result.Content[0])
		}
		return content.Text, result.IsError
	}
	if output, failed := call(); failed || output != `{"opened":"600519"}` {
		t.Fatalf("online UI: isError=%t output=%s", failed, output)
	}
	if err := bridge.Close(); err != nil {
		t.Fatal(err)
	}
	if output, failed := call(); !failed || !strings.Contains(output, ErrDesktopUnavailable.Error()) {
		t.Fatalf("UI after desktop closure: isError=%t output=%s", failed, output)
	}
	if err := session.Close(); err != nil {
		t.Fatal(err)
	}
	if err := session.Wait(); err != nil {
		t.Fatal(err)
	}
	if child.ProcessState == nil || child.ProcessState.ExitCode() != 0 {
		t.Fatalf("launcher process did not exit cleanly: %v", child.ProcessState)
	}
	t.Log("batch launcher started the UI server from paths with spaces; live UI call succeeded; after pipe closure the tool reported unavailable")
}

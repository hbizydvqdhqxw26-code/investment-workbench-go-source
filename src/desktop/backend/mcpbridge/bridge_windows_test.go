package mcpbridge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type uiExecutorFunc func(context.Context, string, json.RawMessage) (json.RawMessage, error)

func (f uiExecutorFunc) ExecUI(ctx context.Context, id string, params json.RawMessage) (json.RawMessage, error) {
	return f(ctx, id, params)
}

func TestNamedPipeUIBridge(t *testing.T) {
	t.Setenv("GUANLAN_MCP_CONFIG_DIR", "")
	t.Setenv("APPDATA", filepath.Join(t.TempDir(), "Roaming Profile"))
	const cmdID = "stock.openContext"
	params := json.RawMessage(`{"code":"600519"}`)
	var calls atomic.Int32
	executor := uiExecutorFunc(func(_ context.Context, id string, input json.RawMessage) (json.RawMessage, error) {
		calls.Add(1)
		if id != cmdID || !bytes.Equal(input, params) {
			return nil, errors.New("unexpected command")
		}
		return json.RawMessage(`{"opened":true}`), nil
	})
	bridge, err := Listen(t.Context(), executor, []string{cmdID})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = bridge.Close() })
	if _, err := bridge.PublishLauncher(); err != nil {
		t.Fatal(err)
	}

	wrong := bridge.endpoint
	wrong.Token = strings.Repeat("0", len(wrong.Token))
	if _, err := invoke(t.Context(), wrong, cmdID, params); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("wrong token should be rejected before execution, got %v", err)
	}
	if calls.Load() != 0 {
		t.Fatal("wrong token reached UIExecutor")
	}
	t.Log("real named pipe rejected the wrong token before UI execution")

	if _, err := CallDesktopUI(t.Context(), "system.unregistered", params); !errors.Is(err, ErrCommandNotAllowed) {
		t.Fatalf("unlisted command should be denied, got %v", err)
	}
	if _, err := CallDesktopUI(t.Context(), cmdID, json.RawMessage(`[1]`)); !errors.Is(err, ErrBadArguments) {
		t.Fatalf("non-object parameters should be rejected, got %v", err)
	}
	if calls.Load() != 0 {
		t.Fatal("a rejected command reached UIExecutor")
	}
	result, err := CallDesktopUI(t.Context(), cmdID, params)
	if err != nil || string(result) != `{"opened":true}` || calls.Load() != 1 {
		t.Fatalf("authenticated command: result=%s err=%v calls=%d", result, err, calls.Load())
	}
	if err := bridge.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := CallDesktopUI(t.Context(), cmdID, params); !errors.Is(err, ErrDesktopUnavailable) {
		t.Fatalf("closed named pipe should report desktop unavailable, got %v", err)
	}
	t.Log("closed real named pipe returned desktop unavailable")
}

func TestNamedPipeReportsUnconfirmedResult(t *testing.T) {
	t.Setenv("GUANLAN_MCP_CONFIG_DIR", "")
	t.Setenv("APPDATA", t.TempDir())
	const command = "stock.openContext"
	var calls atomic.Int32
	bridge, err := Listen(t.Context(), uiExecutorFunc(func(context.Context, string, json.RawMessage) (json.RawMessage, error) {
		calls.Add(1)
		return json.Marshal(strings.Repeat("x", maxFrameBytes))
	}), []string{command})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = bridge.Close() })
	if _, err := bridge.PublishLauncher(); err != nil {
		t.Fatal(err)
	}
	if _, err := CallDesktopUI(t.Context(), command, nil); !errors.Is(err, ErrResultUnavailable) || calls.Load() != 1 {
		t.Fatalf("oversized result after one execution: error=%v calls=%d", err, calls.Load())
	}
}

func TestLauncherReplacesEndpointAtomically(t *testing.T) {
	appData := filepath.Join(t.TempDir(), "Roaming Profile")
	t.Setenv("GUANLAN_MCP_CONFIG_DIR", "")
	t.Setenv("APPDATA", appData)
	commands := []string{"board.openContext"}
	start := func(response string) *Bridge {
		t.Helper()
		bridge, err := Listen(t.Context(), uiExecutorFunc(func(context.Context, string, json.RawMessage) (json.RawMessage, error) {
			return json.RawMessage(response), nil
		}), commands)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = bridge.Close() })
		return bridge
	}
	first := start(`"first"`)
	second := start(`"second"`)
	if first.endpoint.ID == second.endpoint.ID || first.endpoint.Token == second.endpoint.Token {
		t.Fatal("desktop instances reused a pipe ID or token")
	}
	config, err := first.PublishLauncher()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(appData, "Guanlan")
	firstReader, err := openEndpoint(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer firstReader.Close()
	if _, err := second.PublishLauncher(); err != nil {
		t.Fatal(err)
	}
	previous, err := io.ReadAll(firstReader)
	if err != nil {
		t.Fatal(err)
	}
	current, err := os.ReadFile(filepath.Join(dir, endpointName))
	if err != nil || len(previous) == 0 || bytes.Equal(previous, current) {
		t.Fatalf("open readers should keep the previous snapshot across replacement: %v", err)
	}
	launcher := filepath.Join(appData, "Guanlan", "guanlan-mcp.cmd")
	if len(config.Args) != 4 || strings.Join(config.Args[:3], " ") != "/d /v:off /c" ||
		config.Args[3] != launcher || !strings.EqualFold(filepath.Base(config.Command), "cmd.exe") {
		t.Fatalf("launcher entry = %+v", config)
	}
	files, err := os.ReadDir(filepath.Dir(launcher))
	if err != nil || len(files) != 2 {
		t.Fatalf("expected launcher and endpoint with no temporary files: %v %v", files, err)
	}
	for _, file := range files {
		content, err := os.ReadFile(filepath.Join(filepath.Dir(launcher), file.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(content, []byte(first.endpoint.Token)) || bytes.Contains(content, []byte(second.endpoint.Token)) {
			t.Fatal("launcher configuration contains an unprotected token")
		}
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	if result, err := CallDesktopUI(t.Context(), commands[0], nil); err != nil || string(result) != `"second"` {
		t.Fatalf("replaced endpoint did not serve the latest desktop: result=%s error=%v", result, err)
	}
	t.Log("fixed launcher replaced the Windows-user-protected endpoint; previous instance closed")
}

func TestNamedPipeCancellationReachesExecutor(t *testing.T) {
	t.Setenv("GUANLAN_MCP_CONFIG_DIR", "")
	t.Setenv("APPDATA", t.TempDir())
	const command = "stock.openContext"
	started := make(chan struct{})
	canceled := make(chan struct{})
	bridge, err := Listen(t.Context(), uiExecutorFunc(func(ctx context.Context, _ string, _ json.RawMessage) (json.RawMessage, error) {
		close(started)
		<-ctx.Done()
		close(canceled)
		return nil, ctx.Err()
	}), []string{command})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = bridge.Close() })
	if _, err := bridge.PublishLauncher(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := CallDesktopUI(ctx, command, nil); done <- err }()
	select {
	case <-started:
	case err := <-done:
		t.Fatalf("command exited before the executor started: %v", err)
	case <-ctx.Done():
		t.Fatal("executor did not start")
	}
	cancel()
	select {
	case <-canceled:
	case <-time.After(5 * time.Second):
		t.Fatal("executor did not see pipe disconnect")
	}
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("caller cancellation returned %v", err)
	}
}

func TestIsolatedBridgeOwnership(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	t.Setenv("LOCALAPPDATA", t.TempDir())
	t.Setenv("GUANLAN_MCP_CONFIG_DIR", "")
	start := func(label string) *Bridge {
		t.Helper()
		b, err := Listen(t.Context(), uiExecutorFunc(func(context.Context, string, json.RawMessage) (json.RawMessage, error) { return json.Marshal(label) }), []string{"ui.getState"})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := b.Close(); err != nil {
				t.Error(err)
			}
		})
		if _, err := b.PublishLauncher(); err != nil {
			t.Fatal(err)
		}
		return b
	}
	global := start("global")
	state := t.TempDir()
	t.Setenv("GUANLAN_MCP_CONFIG_DIR", state)
	isolated := start("isolated")
	for _, target := range []struct{ dir, label string }{{"", "global"}, {state, "isolated"}} {
		t.Setenv("GUANLAN_MCP_CONFIG_DIR", target.dir)
		got, err := CallDesktopUI(t.Context(), "ui.getState", nil)
		if err != nil || string(got) != strconv.Quote(target.label) {
			t.Fatalf("cross-instance call=%s err=%v want=%s", got, err, target.label)
		}
	}
	t.Setenv("GUANLAN_MCP_CONFIG_DIR", state)
	newer := start("newer")
	if err := isolated.Close(); err != nil {
		t.Fatal(err)
	}
	got, err := CallDesktopUI(t.Context(), "ui.getState", nil)
	if err != nil || string(got) != `"newer"` {
		t.Fatalf("old close removed new credentials: %s %v", got, err)
	}
	// Close must use its recorded publication directory, not the current environment.
	t.Setenv("GUANLAN_MCP_CONFIG_DIR", "")
	if err := newer.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(state, endpointName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("owner credentials not cleaned: %v", err)
	}
	got, err = CallDesktopUI(t.Context(), "ui.getState", nil)
	if err != nil || string(got) != `"global"` {
		t.Fatalf("global instance affected: %s %v", got, err)
	}
	if err := global.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(os.Getenv("APPDATA"), "Guanlan", endpointName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("global owner not cleaned: %v", err)
	}
	t.Log("global and isolated pipes dispatched independently; old close preserved newer ID; current owner cleaned recorded directory")
}

func TestIsolatedLauncherRejectsCmdSyntax(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	t.Setenv("LOCALAPPDATA", t.TempDir())
	state, root := t.TempDir(), t.TempDir()
	t.Setenv("GUANLAN_MCP_CONFIG_DIR", state)
	b, err := Listen(t.Context(), uiExecutorFunc(func(context.Context, string, json.RawMessage) (json.RawMessage, error) { return nil, nil }), []string{"ui.getState"})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	for _, c := range cmdSyntax {
		t.Setenv("GUANLAN_MCP_CONFIG_DIR", filepath.Join(root, "bad"+string(c)))
		if _, err := b.PublishLauncher(); err == nil {
			t.Fatalf("accepted state directory character %q", c)
		}
	}
	t.Setenv("GUANLAN_MCP_CONFIG_DIR", state)
	if _, err := launcherScript(filepath.Join(root, "观澜 bad&.exe"), ""); err == nil {
		t.Fatal("accepted desktop executable path with cmd.exe syntax")
	}
	if _, err := os.Stat(filepath.Join(state, endpointName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("published credentials after rejected path: %v", err)
	}
}

package chat

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/cloudwego/eino/adk/filesystem"
	"golang.org/x/sys/windows"
)

func TestWindowsSkillShellKillTree(t *testing.T) {
	command, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	pidPath := filepath.Join(root, "child.pid")
	t.Setenv("GUANLAN_TEST_SKILL_SHELL_CHILD", "1")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	commandCode := fmt.Sprintf("$p = Start-Process -FilePath %s -ArgumentList '-test.run=^TestWindowsSkillShellHelper$' -WindowStyle Hidden -PassThru; [IO.File]::WriteAllText(%s, [string]$p.Id); Wait-Process -Id $p.Id",
		powerShellQuote(command), powerShellQuote(pidPath))
	errs := make(chan error, 1)
	go func() {
		_, err := (powershell{dir: root}).Execute(ctx, &filesystem.ExecuteRequest{Command: commandCode})
		errs <- err
	}()
	timer := time.NewTimer(8 * time.Second)
	defer timer.Stop()
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	var handle windows.Handle
waitChild:
	for {
		select {
		case <-ticker.C:
			raw, err := os.ReadFile(pidPath)
			if err != nil || len(raw) == 0 {
				continue
			}
			pid, err := strconv.ParseUint(strings.TrimSpace(string(raw)), 10, 32)
			if err != nil {
				t.Fatal(err)
			}
			handle, err = windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
			if err != nil {
				t.Fatalf("could not observe the booted child before cancellation: %v", err)
			}
			break waitChild
		case err := <-errs:
			t.Fatalf("shell exited before child started: %v", err)
		case <-timer.C:
			t.Fatal("shell did not start its child process")
		}
	}
	defer windows.CloseHandle(handle)
	cancel()
	select {
	case err := <-errs:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("shell did not return cancellation: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("shell did not stop after cancellation")
	}
	status, err := windows.WaitForSingleObject(handle, 3000)
	if err != nil || status != windows.WAIT_OBJECT_0 {
		t.Fatalf("shell child outlived cancellation: %d %v", status, err)
	}
}

func TestWindowsSkillShellHelper(t *testing.T) {
	if os.Getenv("GUANLAN_TEST_SKILL_SHELL_CHILD") != "1" {
		t.Skip("launched by the native shell test")
	}
	time.Sleep(30 * time.Second)
}

func powerShellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "''") + "'"
}

func TestWindowsExternalMCPDisconnectsProcessTree(t *testing.T) {
	command, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"graceful-timeout", "turn-cancel"} {
		t.Run(mode, func(t *testing.T) {
			root := t.TempDir()
			pidPath := filepath.Join(root, "child.pid")
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			_, closeSession, err := connectExternalServer(ctx, root, "fixture", mcpServerConfig{
				Type: "stdio", Command: command, Args: []string{"-test.run=^TestExternalMCPStdioHelper$"},
				Env: map[string]string{
					"GUANLAN_TEST_MCP_CLOSE_MARKER": filepath.Join(root, "closed.txt"),
					"GUANLAN_TEST_MCP_CHILD_PID":    pidPath,
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			raw, err := os.ReadFile(pidPath)
			if err != nil {
				t.Fatal(err)
			}
			pid, err := strconv.ParseUint(strings.TrimSpace(string(raw)), 10, 32)
			if err != nil {
				t.Fatal(err)
			}
			handle, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
			if err != nil {
				t.Fatal(err)
			}
			defer windows.CloseHandle(handle)
			if mode == "turn-cancel" {
				cancel()
			}
			closeSession()
			status, err := windows.WaitForSingleObject(handle, 3000)
			if err != nil || status != windows.WAIT_OBJECT_0 {
				t.Fatalf("MCP child outlived close: %d %v", status, err)
			}
		})
	}
}

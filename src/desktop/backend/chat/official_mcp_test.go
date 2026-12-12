package chat

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/cloudwego/eino-ext/components/tool/mcp/officialmcp"
	"github.com/cloudwego/eino/components/tool"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestExternalMCPHTTPFailureAndCancellation(t *testing.T) {
	started := make(chan struct{})
	cancelled := make(chan struct{})
	server := mcp.NewServer(&mcp.Implementation{Name: "http-fixture", Version: "1"}, nil)
	mcp.AddTool(server, &mcp.Tool{Name: "invalid"}, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
		return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "REMOTE_FAILURE_PROOF"}}}, nil, nil
	})
	mcp.AddTool(server, &mcp.Tool{Name: "block"}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
		close(started)
		<-ctx.Done()
		close(cancelled)
		return nil, nil, ctx.Err()
	})
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil)
	remote := httptest.NewServer(handler)
	defer remote.Close()
	tools, closeSession, err := connectExternalServer(t.Context(), t.TempDir(), "fixture", mcpServerConfig{Type: "http", URL: remote.URL})
	if err != nil {
		t.Fatal(err)
	}
	defer closeSession()
	find := func(name string) tool.InvokableTool {
		t.Helper()
		for _, candidate := range tools {
			info, err := candidate.Info(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if info.Name == name {
				return candidate.(tool.InvokableTool)
			}
		}
		t.Fatalf("missing MCP tool %s", name)
		return nil
	}
	if _, err := find("mcp_fixture__invalid").InvokableRun(t.Context(), "{}"); !officialmcp.IsErrorKind(err, officialmcp.ErrorKindServerToolError) ||
		!strings.Contains(err.Error(), "REMOTE_FAILURE_PROOF") {
		t.Fatalf("provider error was not exposed: %v", err)
	}
	block := find("mcp_fixture__block")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	errs := make(chan error, 1)
	go func() {
		_, err := block.InvokableRun(ctx, "{}")
		errs <- err
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("remote tool did not start")
	}
	cancel()
	select {
	case err := <-errs:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("MCP did not end with cancellation: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("MCP tool cancellation did not return")
	}
	select {
	case <-cancelled:
	case <-time.After(5 * time.Second):
		t.Fatal("SDK server did not receive MCP cancellation")
	}
}

func TestExternalMCPStdioClosesItsProcess(t *testing.T) {
	command, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(t.TempDir(), "closed.txt")
	tools, closeSession, err := connectExternalServer(t.Context(), filepath.Dir(marker), "fixture", mcpServerConfig{
		Type: "stdio", Command: command, Args: []string{"-test.run=^TestExternalMCPStdioHelper$"},
		Env: map[string]string{"GUANLAN_TEST_MCP_CLOSE_MARKER": marker},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer closeSession()
	if len(tools) != 1 {
		t.Fatalf("found %d configured stdio tools, want 1", len(tools))
	}
	got, err := tools[0].(tool.InvokableTool).InvokableRun(t.Context(), "{}")
	if err != nil || !strings.Contains(got, "STDIO_FIXTURE_PROOF") {
		t.Fatalf("official stdio tool did not run: %q %v", got, err)
	}
	closeSession()
	if got, err := os.ReadFile(marker); err != nil || string(got) != "stdin closed" {
		t.Fatalf("stdio server did not close normally: %q %v", got, err)
	}
}

func TestExternalMCPStdioHelper(t *testing.T) {
	marker := os.Getenv("GUANLAN_TEST_MCP_CLOSE_MARKER")
	if marker == "" {
		t.Skip("launched by the stdio test")
	}
	childPIDPath := os.Getenv("GUANLAN_TEST_MCP_CHILD_PID")
	if childPIDPath != "" {
		child := exec.Command(os.Args[0], "-test.run=^TestWindowsSkillShellHelper$")
		child.Env = append(child.Environ(), "GUANLAN_TEST_SKILL_SHELL_CHILD=1")
		if err := child.Start(); err != nil {
			os.Exit(3)
		}
		if err := os.WriteFile(childPIDPath, []byte(strconv.Itoa(child.Process.Pid)), 0o600); err != nil {
			os.Exit(4)
		}
	}
	server := mcp.NewServer(&mcp.Implementation{Name: "stdio-fixture", Version: "1"}, nil)
	mcp.AddTool(server, &mcp.Tool{Name: "probe"}, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "STDIO_FIXTURE_PROOF"}}}, nil, nil
	})
	if err := server.Run(t.Context(), &mcp.StdioTransport{}); err != nil {
		os.Exit(1)
	}
	if childPIDPath != "" {
		// Exercise the application's tree cleanup before the SDK's fallback kill.
		time.Sleep(30 * time.Second)
	}
	if err := os.WriteFile(marker, []byte("stdin closed"), 0o600); err != nil {
		os.Exit(2)
	}
	os.Exit(0) // Test runner output is not valid MCP stdout.
}

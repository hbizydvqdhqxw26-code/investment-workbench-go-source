package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const standaloneModule = "github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata"

func TestStandaloneModule(t *testing.T) {
	if testing.Short() {
		t.Skip("standalone module test builds three targets and a separate consumer")
	}

	// Copy only the module. Neither Go nor the running CLI can use the checkout.
	sandbox := t.TempDir()
	module := filepath.Join(sandbox, "marketdata")
	if err := os.CopyFS(module, os.DirFS("../..")); err != nil {
		t.Fatal(err)
	}
	goIn := func(dir, goos, goarch string, args ...string) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "go", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GOWORK=off", "GOOS="+goos, "GOARCH="+goarch, "CGO_ENABLED=0")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: go %s (%s): %v\n%s", dir, strings.Join(args, " "), goos, err, out)
		}
	}
	for _, goos := range []string{"linux", "windows", "darwin"} {
		goIn(module, goos, "amd64", "build", "-mod=readonly", "./...")
	}
	goIn(module, runtime.GOOS, runtime.GOARCH, "vet", "-mod=readonly", "./...")
	goIn(module, runtime.GOOS, runtime.GOARCH, "test", "-mod=readonly", "./cmd/guanlan-data", "-run", "^(TestRepresentativeQueriesReplay|TestCLICommandTreeSnapshot)$")

	consumer := filepath.Join(sandbox, "consumer")
	if err := os.Mkdir(consumer, 0o755); err != nil {
		t.Fatal(err)
	}
	goMod := fmt.Sprintf("module example.com/consumer\n\ngo 1.27.2\n\nrequire %[1]s v0.0.0\nreplace %[1]s => ../marketdata\n", standaloneModule)
	source := fmt.Sprintf(`package main

import (
	"context"
	"fmt"

	"%[1]s/client"
	"%[1]s/contract"
)

func main() {
	conn, err := client.Open(client.Options{DataDir: ".", ConfigDir: ".", Offline: true})
	if err != nil {
		panic(err)
	}
	defer conn.Close()
	packet, err := conn.Query(context.Background(), "get_current_time", []byte("{}"))
	if err != nil {
		panic(err)
	}
	fmt.Println(contract.ValidatePacket(packet) == nil)
}
`, standaloneModule)
	for name, contents := range map[string]string{"go.mod": goMod, "main.go": source} {
		if err := os.WriteFile(filepath.Join(consumer, name), []byte(contents), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	goIn(consumer, runtime.GOOS, runtime.GOARCH, "build", "-mod=mod", ".")
	goIn(consumer, runtime.GOOS, runtime.GOARCH, "run", "-mod=mod", ".")

	exe := filepath.Join(sandbox, "guanlan-data")
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	goIn(module, runtime.GOOS, runtime.GOARCH, "build", "-mod=readonly", "-o", exe, "./cmd/guanlan-data")
	state := t.TempDir()
	runDir := t.TempDir()
	run := func(ctx context.Context, args ...string) *exec.Cmd {
		cmd := exec.CommandContext(ctx, exe, args...)
		cmd.Dir = runDir
		cmd.Env = append(os.Environ(),
			"APPDATA="+state, "LOCALAPPDATA="+state, "XDG_CONFIG_HOME="+state, "HOME="+state,
			"GUANLAN_MCP_CONFIG_DIR=", "WB_SNAPSHOT_CONFIG=", "FUYAO_API_KEY=", "TICKFLOW_API_KEY=",
		)
		return cmd
	}
	if out, err := run(t.Context(), "--version").CombinedOutput(); err != nil || !strings.HasPrefix(string(out), "guanlan-data ") {
		t.Fatalf("--version: %v\n%s", err, out)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	client := mcp.NewClient(&mcp.Implementation{Name: "standalone-module-test", Version: "1"}, nil)
	session, err := client.Connect(ctx, &mcp.CommandTransport{Command: run(ctx, "mcp")}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	got, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Tools) != 30 || got.NextCursor != "" {
		t.Fatalf("tools/list = %d tools (next cursor %q), want all 30", len(got.Tools), got.NextCursor)
	}
}

package acpclient

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	acp "github.com/caelis-labs/acp-go-sdk"
)

func TestLaunchFactoryWindowsBatch(t *testing.T) {
	events := new(testEvents)
	service, request, ctx := newTestService(t, "batch", ServiceOptions{Emit: events.add})
	dir := filepath.Join(request.Launch.CWD, "ACP shims")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	shim := filepath.Join(dir, "fixture.cmd")
	script := fmt.Sprintf("@echo off\r\nif not \"%%~1\"==\"value with spaces\" exit /b 31\r\nif not \"%%HTTPS_PROXY%%\"==\"http://127.0.0.1:1\" exit /b 32\r\n\"%s\" -test.run=TestACPHelper -- batch\r\n", request.Launch.Argv[0])
	if err := os.WriteFile(shim, []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}
	request.Launch.Argv = []string{"fixture", "value with spaces"}
	request.Launch.Env = map[string]string{"path": dir, "PATHEXT": ".EXE;.CMD"}
	request.Launch.ProxyEnv = map[string]string{"https_proxy": "http://127.0.0.1:1"}
	if _, err := service.NewSession(ctx, request, nil); err != nil {
		t.Fatal(err)
	}
	terminal, err := service.Prompt(ctx, request.UIID, []acp.ContentBlock{acp.TextBlock("batch passed")})
	got := events.drain()
	if err != nil || terminal.Kind != EventDone || len(got) != 1 || got[0].Text != "batch passed" {
		t.Fatalf("batch stdio: %+v, %v, %+v", terminal, err, got)
	}
	if err := service.Close(request.UIID); err != nil {
		t.Fatal(err)
	}
	for _, arg := range []string{"bad&whoami", "%PATH%", "!PATH!", "bad\"arg", "bad\r\narg", "a b\\"} {
		req := request
		req.Launch.Argv = []string{"fixture", arg}
		_, err := service.NewSession(context.Background(), req, nil)
		if !errors.Is(err, ErrUnsafeBatchArg) || strings.Contains(err.Error(), arg) {
			t.Fatalf("unsafe batch argument was accepted or logged: %v", err)
		}
	}
}

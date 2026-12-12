package acpclient

import (
	"strconv"
	"strings"
	"testing"

	acp "github.com/caelis-labs/acp-go-sdk"
	"golang.org/x/sys/windows"
)

func TestACPClientProcessTree(t *testing.T) {
	for _, scenario := range []string{"close", "exit", "eof", "inherited-exit"} {
		t.Run(scenario, func(t *testing.T) {
			events := new(testEvents)
			service, request, ctx := newTestService(t, "tree-"+scenario, ServiceOptions{Emit: events.add})
			if _, err := service.NewSession(ctx, request, nil); err != nil {
				t.Fatal(err)
			}
			if _, err := service.Prompt(ctx, "ui", []acp.ContentBlock{acp.TextBlock("tree")}); err != nil {
				t.Fatal(err)
			}
			got := events.drain()
			if len(got) != 1 || len(strings.Split(got[0].Text, ",")) != 2 {
				t.Fatalf("expected two live PIDs: %+v", got)
			}
			var handles []windows.Handle
			for _, value := range strings.Split(got[0].Text, ",") {
				pid, err := strconv.ParseUint(value, 10, 32)
				if err != nil || pid == 0 {
					t.Fatalf("bad process id %q: %v", value, err)
				}
				handle, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = windows.CloseHandle(handle) })
				if state, err := windows.WaitForSingleObject(handle, 0); err != nil || state != uint32(windows.WAIT_TIMEOUT) {
					t.Fatalf("fixture process %d is not alive: %d, %v", pid, state, err)
				}
				handles = append(handles, handle)
			}
			if scenario == "inherited-exit" {
				results := make(chan Terminal, 1)
				go func() {
					terminal, _ := service.Prompt(ctx, "ui", []acp.ContentBlock{acp.TextBlock(scenario)})
					results <- terminal
				}()
				for _, handle := range handles {
					if state, err := windows.WaitForSingleObject(handle, 7000); err != nil || state != windows.WAIT_OBJECT_0 {
						t.Fatalf("descendant inherited the pipes and prevented cleanup: %d, %v", state, err)
					}
				}
				select {
				case result := <-results:
					if result.Kind != EventError {
						t.Fatalf("process exit returned %+v", result)
					}
				case <-ctx.Done():
					t.Fatal("prompt did not return after tree exited")
				}
			} else if scenario == "close" {
				if err := service.Close("ui"); err != nil {
					t.Fatal(err)
				}
			} else {
				result, err := service.Prompt(ctx, "ui", []acp.ContentBlock{acp.TextBlock(scenario)})
				if err == nil || result.Kind != EventError {
					t.Fatalf("transport termination was reported as %+v, %v", result, err)
				}
			}
			for _, handle := range handles {
				if state, err := windows.WaitForSingleObject(handle, 5000); err != nil || state != windows.WAIT_OBJECT_0 {
					t.Fatalf("Windows process tree was not reaped: %d, %v", state, err)
				}
			}
			t.Log("Agent and descendant both exited (Windows process handles signaled)")
		})
	}
}

package main

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"go-stock/backend/mcpbridge"
)

func TestDesktopMCPUIExecutorRoundTrip(t *testing.T) {
	t.Run("success and error propagation", func(t *testing.T) {
		var exec *desktopUIExecutor
		exec = newDesktopUIExecutor(nil, func(_ context.Context, event string, payload ...any) bool {
			if event != mcpUIExecEvent || len(payload) != 1 {
				t.Errorf("unexpected event %q payload=%d", event, len(payload))
				return false
			}
			req := payload[0].(mcpUIExecRequest)
			go func() {
				if req.CommandID == "stock.openContext" {
					exec.Complete(req.CallID, `{"opened":true}`, "")
					return
				}
				exec.Complete(req.CallID, "", "用户取消了确认")
			}()
			return true
		})

		got, err := exec.ExecUI(t.Context(), "stock.openContext", json.RawMessage(`{"code":"sh600519"}`))
		if err != nil || string(got) != `{"opened":true}` {
			t.Fatalf("success round-trip: got=%s err=%v", got, err)
		}
		if _, err := exec.ExecUI(t.Context(), "panel.setNote", json.RawMessage(`{}`)); err == nil || err.Error() != "用户取消了确认" {
			t.Fatalf("expected error propagation, got %v", err)
		}
	})

	t.Run("unavailable emit sink fails fast", func(t *testing.T) {
		exec := newDesktopUIExecutor(nil, func(context.Context, string, ...any) bool { return false })
		if _, err := exec.ExecUI(t.Context(), "ui.getState", nil); !errors.Is(err, mcpbridge.ErrDesktopUnavailable) {
			t.Fatalf("expected ErrDesktopUnavailable, got %v", err)
		}
	})

	t.Run("cancellation cleans up pending call", func(t *testing.T) {
		exec := newDesktopUIExecutor(nil, func(context.Context, string, ...any) bool { return true })
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Millisecond)
		defer cancel()
		if _, err := exec.ExecUI(ctx, "ui.getState", nil); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("expected DeadlineExceeded, got %v", err)
		}
		exec.mu.Lock()
		remaining := len(exec.pending)
		exec.mu.Unlock()
		if remaining != 0 {
			t.Fatalf("pending map leaked %d entries", remaining)
		}
	})
}

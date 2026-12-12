package acpclient

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestACPCancelStalledDispatchReleasesProcess(t *testing.T) {
	service, request, ctx := newTestService(t, "cancel-dispatch", ServiceOptions{
		CancelGrace: 50 * time.Millisecond, ShutdownGrace: 2 * time.Second, MaxSessions: 1,
	})
	if _, err := service.NewSession(ctx, request, nil); err != nil {
		t.Fatal(err)
	}
	rt := service.get(request.UIID)
	if _, err := rt.acquire(ctx); err != nil {
		t.Fatal(err)
	}
	defer rt.release()

	// Inject a dispatch that cannot finish at the application's dispatch
	// gate. The process and its connection are still real, and Cancel has
	// no test hooks or substitute transport.
	permissions, stop := context.WithCancel(rt.lifetime)
	defer stop()
	run := &promptRun{dispatched: make(chan struct{}), done: make(chan struct{}),
		permissions: permissions, stopPermissions: stop}
	rt.mu.Lock()
	rt.active = run
	rt.mu.Unlock()
	defer rt.finishTurn(run)

	if err := service.Cancel(context.Background(), request.UIID); !errors.Is(err, ErrCancelTimeout) {
		t.Fatalf("stalled dispatch cancellation must invalidate the connection: %v", err)
	}
	select {
	case <-rt.process.Connection.Done():
	default:
		t.Fatal("connection stayed open")
	}
	if service.get(request.UIID) != nil {
		t.Fatal("cancelled process still occupies its session slot")
	}
}

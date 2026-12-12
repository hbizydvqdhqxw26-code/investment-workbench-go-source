package client

import (
	"path/filepath"
	"sync"
	"testing"

	"github.com/tidwall/gjson"
)

// 同一写模式的调用共用一个产品会话、可以并发；只读的 Plan 插进来时等在途调用结束再换模式，都不报错。
func TestClientSharesSessionAcrossConcurrentCalls(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	conn, err := Open(Options{DataDir: dir, ConfigDir: t.TempDir(), Writable: true})
	if err != nil {
		t.Fatal(err)
	}
	const op = "get_current_time"
	if _, err = conn.Query(t.Context(), op, nil); err != nil {
		t.Fatal(err)
	}
	first := profile.session
	if _, err = conn.Query(t.Context(), op, nil); err != nil {
		t.Fatal(err)
	}
	if profile.session == nil || profile.session != first {
		t.Fatal("writable calls reopened the product session")
	}

	var wg sync.WaitGroup
	errs := make(chan error, 17)
	for i := range 17 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var raw []byte
			var err error
			if i%8 == 0 {
				raw, err = conn.Plan(t.Context(), op, nil)
			} else {
				raw, err = conn.Query(t.Context(), op, nil)
			}
			if err == nil && gjson.GetBytes(raw, "status").String() != "ok" {
				t.Errorf("call %d: %s", i, raw)
			}
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if err = conn.Close(); err != nil || profile.session != nil || profile.active != 0 {
		t.Fatalf("close left the session open: %v active=%d", err, profile.active)
	}
	if _, err = conn.Query(t.Context(), op, nil); err == nil {
		t.Fatal("query after close succeeded")
	}
}

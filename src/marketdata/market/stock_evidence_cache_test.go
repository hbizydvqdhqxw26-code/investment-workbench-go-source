package market

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestCNINFODirectoryDiskCacheAcrossInstancesAndInvalidation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cninfo-directory.json")
	now := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	var requests atomic.Int32
	client := &http.Client{Transport: quoteTransport(func(req *http.Request) (*http.Response, error) {
		requests.Add(1)
		return &http.Response{StatusCode: 200, Request: req, Body: io.NopCloser(strings.NewReader(`{"stockList":[{"code":"300308","orgId":"fixture"}]}`))}, nil
	})}
	fetch := func(ctx context.Context) (map[string]CNINFOStock, error) { return fetchCNINFODirectory(ctx, client) }
	read := func(cache *cninfoDirectoryCache) {
		t.Helper()
		rows, err := cache.read(t.Context(), func() time.Time { return now }, fetch)
		if err != nil || rows["300308"].OrgID != "fixture" {
			t.Fatalf("directory=%v err=%v", rows, err)
		}
	}
	first := &cninfoDirectoryCache{}
	first.configure(path, true)
	read(first)
	if _, err := os.ReadFile(path); err != nil {
		t.Fatal(err)
	}
	now = now.Add(23 * time.Hour)
	second := &cninfoDirectoryCache{}
	second.configure(path, true)
	read(second)
	if requests.Load() != 1 {
		t.Fatalf("fresh cross-instance cache made HTTP calls: %d", requests.Load())
	}
	now = now.Add(time.Hour)
	read(second)
	if requests.Load() != 2 {
		t.Fatalf("24h expiry did not refresh: %d", requests.Load())
	}
	for _, corrupt := range []string{`{broken`, `{"fetched_at":"2026-11-27T00:00:00Z","stocks":{"300308":{"code":"300308","orgId":""}}}`} {
		if err := os.WriteFile(path, []byte(corrupt), 0600); err != nil {
			t.Fatal(err)
		}
		next := &cninfoDirectoryCache{}
		next.configure(path, true)
		before := requests.Load()
		read(next)
		if requests.Load() != before+1 {
			t.Fatal("corrupt cache did not fall back online")
		}
	}
	files, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(files) != 1 {
		t.Fatalf("atomic write leaked temporary files: %v, %v", files, err)
	}
}

func TestCNINFODirectoryImportIsReadOnlyEvenOnFallback(t *testing.T) {
	cninfoDirectory.mu.RLock()
	oldStocks, oldExpires, oldRead, oldWrite := cninfoDirectory.stocks, cninfoDirectory.expires, cninfoDirectory.readPath, cninfoDirectory.writePath
	cninfoDirectory.mu.RUnlock()
	t.Cleanup(func() {
		cninfoDirectory.mu.Lock()
		cninfoDirectory.stocks, cninfoDirectory.expires, cninfoDirectory.readPath, cninfoDirectory.writePath = oldStocks, oldExpires, oldRead, oldWrite
		cninfoDirectory.mu.Unlock()
	})
	path := filepath.Join(t.TempDir(), "cninfo-directory.json")
	now := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	calls := 0
	fetch := func(context.Context) (map[string]CNINFOStock, error) {
		calls++
		return map[string]CNINFOStock{"300308": {Code: "300308", OrgID: "fixture"}}, nil
	}
	read := func() {
		t.Helper()
		if _, err := cninfoDirectory.read(t.Context(), func() time.Time { return now }, fetch); err != nil {
			t.Fatal(err)
		}
	}
	ConfigureCNINFODirectoryCache(path)
	read()
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	ImportArchivedCNINFODirectory(path)
	read()
	if calls != 1 {
		t.Fatalf("hot imported directory fetched: %d", calls)
	}
	now = now.Add(24 * time.Hour)
	read()
	if calls != 2 {
		t.Fatalf("expired import did not refresh online: %d", calls)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("import wrote archive: %v", err)
	}
	if err := os.WriteFile(path, []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	ImportArchivedCNINFODirectory(path)
	read()
	after, err = os.ReadFile(path)
	if calls != 3 || err != nil || string(after) != "broken" {
		t.Fatalf("corrupt import was written: calls=%d data=%s err=%v", calls, after, err)
	}
	missing := filepath.Join(filepath.Dir(path), "missing", "directory.json")
	ImportArchivedCNINFODirectory(missing)
	read()
	if _, err := os.Stat(filepath.Dir(missing)); !os.IsNotExist(err) {
		t.Fatalf("read-only import created directory: %v", err)
	}
}

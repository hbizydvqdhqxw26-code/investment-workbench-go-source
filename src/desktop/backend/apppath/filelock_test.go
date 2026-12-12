package apppath

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
)

func TestWithFileLockSerializesConcurrentReadModifyWrite(t *testing.T) {
	target := filepath.Join(t.TempDir(), "counter.txt")
	if err := os.WriteFile(target, []byte("0"), 0o600); err != nil {
		t.Fatal(err)
	}

	const workers = 12
	const loops = 20
	var wg sync.WaitGroup
	errCh := make(chan error, workers*loops)
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < loops; i++ {
				err := WithFileLock(target, func() error {
					raw, err := os.ReadFile(target)
					if err != nil {
						return err
					}
					n, err := strconv.Atoi(strings.TrimSpace(string(raw)))
					if err != nil {
						return err
					}
					return os.WriteFile(target, []byte(strconv.Itoa(n+1)), 0o600)
				})
				if err != nil {
					errCh <- err
				}
			}
		}()
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("WithFileLock failed: %v", err)
	}
	raw, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	got, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	if want := workers * loops; got != want {
		t.Fatalf("counter = %d, want %d (lost update under concurrent WithFileLock)", got, want)
	}
}

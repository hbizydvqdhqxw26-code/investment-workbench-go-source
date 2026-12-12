package resolve_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/internal/testsupport"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func legacyGzip(t *testing.T, body []byte) []byte {
	t.Helper()
	var b bytes.Buffer
	w := gzip.NewWriter(&b)
	if _, err := w.Write(body); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestGormStoreCompressedBlobAndLegacyReads(t *testing.T) {
	dao := testsupport.TempDB(t)
	s := resolve.NewGormStore(func() *gorm.DB { return dao })
	body := []byte(strings.Repeat(`{"price":12.34,"volume":123456}`, 100))
	k := resolve.Key{Dataset: "raw.sample", Date: "2026-12-01"}
	if err := s.Put(t.Context(), resolve.Record{Key: k, Payload: body, Finalized: true, Status: "ok"}); err != nil {
		t.Fatal(err)
	}
	var stored struct {
		Kind    string
		Payload []byte
	}
	if err := dao.Raw("SELECT typeof(payload) AS kind, payload FROM resolve_records").Scan(&stored).Error; err != nil {
		t.Fatal(err)
	}
	if stored.Kind != "blob" || !bytes.HasPrefix(stored.Payload, []byte{0x1f, 0x8b}) {
		t.Fatalf("expected gzip BLOB, got %s, %x", stored.Kind, stored.Payload[:min(8, len(stored.Payload))])
	}
	r, err := gzip.NewReader(bytes.NewReader(stored.Payload))
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := io.ReadAll(r)
	_ = r.Close()
	if err != nil || !bytes.Equal(decoded, body) {
		t.Fatal("storage must have exactly one gzip layer")
	}
	if len(stored.Payload) >= len(body)/2 {
		t.Fatalf("compression ineffective: %d -> %d", len(body), len(stored.Payload))
	}
	for name, payload := range map[string]any{"plain": string(body), "gzip": legacyGzip(t, body), "legacy_base64": base64.StdEncoding.EncodeToString(legacyGzip(t, body))} {
		t.Run(name, func(t *testing.T) {
			if err := dao.Exec("UPDATE resolve_records SET payload = ?", payload).Error; err != nil {
				t.Fatal(err)
			}
			got, ok, err := s.Get(t.Context(), k)
			if err != nil || !ok || !bytes.Equal(got.Payload, body) {
				t.Fatalf("Get: hit=%v err=%v bytes=%d", ok, err, len(got.Payload))
			}
			many, err := s.Many(t.Context(), k.Dataset, "", "", []string{k.Date})
			if err != nil || !bytes.Equal(many[k.Date].Payload, body) {
				t.Fatalf("Many: %v", err)
			}
			latest, ok, err := s.LatestFinalized(t.Context(), k, "")
			if err != nil || !ok || !bytes.Equal(latest.Payload, body) {
				t.Fatalf("LatestFinalized: %v", err)
			}
		})
	}
	if err := dao.Exec("UPDATE resolve_records SET payload = ?", []byte{0x1f, 0x8b, 0}).Error; err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Get(t.Context(), k); err == nil {
		t.Fatal("corrupt gzip must be an explicit read error")
	}
}

func TestRawCacheStoreParityAndSingleCompression(t *testing.T) {
	dao := testsupport.TempDB(t)
	body := []byte(`{"source":"same bytes"}`)
	for name, s := range map[string]resolve.Store{"mem": resolve.NewMemStore(), "gorm": resolve.NewGormStore(func() *gorm.DB { return dao })} {
		t.Run(name, func(t *testing.T) {
			c := resolve.RawCache{Store: s}
			if err := c.Keep(t.Context(), "parity", "2026-12-01", "key", body); err != nil {
				t.Fatal(err)
			}
			recs, err := s.Many(t.Context(), "raw.parity", "", "a62f2225bf70bfaccbc7f1ef2a397836717377de", []string{"2026-12-01"})
			if err != nil || !bytes.Equal(recs["2026-12-01"].Payload, body) {
				t.Fatalf("Store must expose original bytes: %+v %v", recs, err)
			}
			got, hit, err := c.GetVerified(resolve.WithOffline(t.Context()), "parity", "2026-12-01", "key", true, nil)
			if err != nil || !hit || !bytes.Equal(got, body) {
				t.Fatalf("RawCache parity: %q %v %v", got, hit, err)
			}
		})
	}
}

func TestRawCachePreservesEncodedSourceBytes(t *testing.T) {
	dao := testsupport.TempDB(t)
	compressed := legacyGzip(t, []byte(`{"source":"compressed upstream response"}`))
	for name, s := range map[string]resolve.Store{"mem": resolve.NewMemStore(), "gorm": resolve.NewGormStore(func() *gorm.DB { return dao })} {
		for format, body := range map[string][]byte{"gzip": compressed, "base64": []byte(base64.StdEncoding.EncodeToString(compressed))} {
			t.Run(name+"/"+format, func(t *testing.T) {
				c := resolve.RawCache{Store: s}
				if err := c.Keep(t.Context(), format, "2026-12-01", "key", body); err != nil {
					t.Fatal(err)
				}
				ctx := resolve.WithOffline(t.Context())
				got, err := c.Get(ctx, format, "2026-12-01", "key", true, nil, nil)
				if err != nil || !bytes.Equal(got, body) {
					t.Fatalf("cached source bytes changed: got %x want %x err=%v", got, body, err)
				}
				verified, hit, err := c.GetVerified(ctx, format, "2026-12-01", "key", true, nil)
				if err != nil || !hit || !bytes.Equal(verified, body) {
					t.Fatalf("verified source bytes changed: hit=%v err=%v", hit, err)
				}
			})
		}
	}
}

type storageSQLLog struct {
	logger.Interface
	mu         sync.Mutex
	statements []string
}

func (l *storageSQLLog) Trace(_ context.Context, _ time.Time, fc func() (string, int64), _ error) {
	s, _ := fc()
	l.mu.Lock()
	defer l.mu.Unlock()
	l.statements = append(l.statements, s)
}

func TestCountStoredDatesNeverReadsPayloadAndCachesSchema(t *testing.T) {
	dao := testsupport.TempDB(t)
	c := resolve.RawCache{Store: resolve.NewGormStore(func() *gorm.DB { return dao })}
	if err := c.Keep(t.Context(), "count", "2026-12-01", "key", []byte(`{}`)); err != nil {
		t.Fatal(err)
	}
	if err := dao.Exec("UPDATE resolve_records SET payload = ?", []byte{0x1f, 0x8b, 0}).Error; err != nil {
		t.Fatal(err)
	}
	log := &storageSQLLog{Interface: logger.Default}
	readDB := dao.Session(&gorm.Session{Logger: log})
	c.Store = resolve.NewReadOnlyGormStore(func() *gorm.DB { return readDB })
	for i := 0; i < 3; i++ {
		if n := c.CountStoredDates(t.Context(), "count", "key", []string{"2026-12-01", "2026-11-30"}); n != 1 {
			t.Fatalf("count=%d", n)
		}
	}
	for i := 0; i < 3; i++ {
		if _, err := c.ListStoredDates(t.Context(), "count", "key", "", 0); err != nil {
			t.Fatal(err)
		}
	}
	probes := 0
	for _, s := range log.statements {
		lower := strings.ToLower(s)
		if strings.Contains(lower, "pragma_table_info") {
			probes++
		}
		if strings.Contains(lower, "select") && (strings.Contains(lower, "payload") || strings.Contains(lower, "select *")) {
			t.Fatalf("date query loaded payload: %s", s)
		}
	}
	if probes > 1 {
		t.Fatalf("schema detection repeated %d times", probes)
	}
}

package resolve_test

import (
	"context"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/internal/testsupport"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"

	"gorm.io/gorm"
)

func TestGormStoreNeverDowngradesFinalized(t *testing.T) {
	conn := testsupport.TempDB(t)
	st := resolve.NewGormStore(func() *gorm.DB { return conn })
	ctx := context.Background()
	key := resolve.Key{Dataset: "pools", Date: "2026-11-20"}
	if err := st.Put(ctx, resolve.Record{Key: key, Payload: []byte(`{"n":1}`), Status: "ok", Finalized: true}); err != nil {
		t.Fatal(err)
	}
	if err := st.Put(ctx, resolve.Record{Key: key, Payload: []byte(`{"n":2}`), Status: "partial"}); err != nil {
		t.Fatal(err)
	}
	rec, ok, err := st.Get(ctx, key)
	if err != nil || !ok || string(rec.Payload) != `{"n":1}` || !rec.Finalized {
		t.Fatalf("finalized record was downgraded: %+v ok=%v err=%v", rec, ok, err)
	}
	many, err := st.Many(ctx, "pools", "", "", []string{"2026-11-20", "2026-11-19"})
	if err != nil || len(many) != 1 {
		t.Fatalf("many: %v %v", many, err)
	}
}

func TestGormStoreWithoutDatabaseIsAMiss(t *testing.T) {
	st := resolve.NewGormStore(func() *gorm.DB { return nil })
	if _, ok, err := st.Get(context.Background(), resolve.Key{Dataset: "pools", Date: "2026-11-20"}); ok || err == nil {
		t.Fatalf("nil dao should be an explicit miss, ok=%v err=%v", ok, err)
	}
}

func TestReadOnlyGormStoreReadsButNeverWrites(t *testing.T) {
	conn := testsupport.TempDB(t)
	ctx := context.Background()
	key := resolve.Key{Dataset: "pools", Date: "2026-11-20"}
	ro := resolve.NewReadOnlyGormStore(func() *gorm.DB { return conn })
	if _, ok, err := ro.Get(ctx, key); ok || err == nil {
		t.Fatalf("missing table should be a miss, ok=%v err=%v", ok, err)
	}
	if err := resolve.NewGormStore(func() *gorm.DB { return conn }).Put(ctx, resolve.Record{Key: key, Payload: []byte(`{}`), Finalized: true}); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := ro.Get(ctx, key); !ok || err != nil {
		t.Fatalf("read-only store must read: ok=%v err=%v", ok, err)
	}
	if err := ro.Put(ctx, resolve.Record{Key: key}); err == nil {
		t.Fatal("read-only store must refuse writes")
	}
}

func TestReadOnlyHistoryKeepsLegacyPartialBeforeAndAfterMigration(t *testing.T) {
	conn := testsupport.TempDB(t)
	ctx := t.Context()
	if err := conn.Exec(`CREATE TABLE resolve_records (
		dataset TEXT, subject TEXT, date TEXT, params TEXT, status TEXT, finalized BOOLEAN,
		PRIMARY KEY (dataset, subject, date, params))`).Error; err != nil {
		t.Fatal(err)
	}
	const previous = "2026-11-19"
	if err := conn.Exec(`INSERT INTO resolve_records (dataset, subject, date, params, status, finalized)
		VALUES (?, '', ?, '', ?, false)`, "sample", previous, contract.StatusPartial).Error; err != nil {
		t.Fatal(err)
	}
	dao := func() *gorm.DB { return conn }
	ro := resolve.NewReadOnlyGormStore(dao)
	assertHistory := func() {
		t.Helper()
		rows, err := ro.Many(ctx, "sample", "", "", []string{previous, friday})
		if err != nil || len(rows) != 1 || rows[previous].Status != contract.StatusPartial || rows[previous].Finalized {
			t.Fatalf("read-only Many = %+v, err=%v", rows, err)
		}
		dates, err := ro.ListDates(ctx, "sample", "", "", "", 1)
		if err != nil || len(dates) != 1 || dates[0] != previous {
			t.Fatalf("read-only ListDates = %v, err=%v", dates, err)
		}
	}
	assertHistory()
	if err := resolve.NewGormStore(dao).Put(ctx, resolve.Record{
		Key: resolve.Key{Dataset: "sample", Date: friday}, Status: contract.StatusPartial, IntradayDraft: true,
	}); err != nil {
		t.Fatal(err)
	}
	assertHistory()
}

func TestStoreNeverOverwritesOldBasisFinalizedWithPartial(t *testing.T) {
	ctx := context.Background()
	key := resolve.Key{Dataset: "pools.snapshot", Date: "2026-11-20"}
	oldFinal := resolve.Record{Key: key, Basis: "v1", Payload: []byte(`{"v":1}`), Status: "ok", Finalized: true}
	newPartial := resolve.Record{Key: key, Basis: "v2", Payload: []byte(`{"v":2}`), Status: "partial", Finalized: false}
	newFinal := resolve.Record{Key: key, Basis: "v2", Payload: []byte(`{"v":2}`), Status: "ok", Finalized: true}

	conn := testsupport.TempDB(t)
	for name, st := range map[string]resolve.Store{
		"mem":  resolve.NewMemStore(),
		"gorm": resolve.NewGormStore(func() *gorm.DB { return conn }),
	} {
		t.Run(name, func(t *testing.T) {
			if err := st.Put(ctx, oldFinal); err != nil {
				t.Fatal(err)
			}
			if err := st.Put(ctx, newPartial); err != nil {
				t.Fatal(err)
			}
			got, ok, err := st.Get(ctx, key)
			if err != nil || !ok || got.Basis != "v1" || !got.Finalized || string(got.Payload) != `{"v":1}` {
				t.Fatalf("new-basis partial overwrote old finalized record: %+v ok=%v err=%v", got, ok, err)
			}
			if err := st.Put(ctx, newFinal); err != nil {
				t.Fatal(err)
			}
			got, ok, err = st.Get(ctx, key)
			if err != nil || !ok || got.Basis != "v2" || !got.Finalized || string(got.Payload) != `{"v":2}` {
				t.Fatalf("new-basis finalized failed to upgrade old finalized record: %+v ok=%v err=%v", got, ok, err)
			}
		})
	}
}

package resolve_test

import (
	"context"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
)

// 按主体（指数代码 / 板块）分开存的数据集：写库、读定稿库、在线解析都必须按 Subject 隔离，
// 否则 sh000001 与 sz399106 同一天的记录会互相覆盖。
func TestSubjectsAreStoredAndReadSeparately(t *testing.T) {
	c := testkit.At("2026-11-23 10:30")
	st := resolve.NewMemStore()
	p := &testkit.Provider[sample]{ID: "src", Reply: func(req resolve.Request) (sample, resolve.Meta, error) {
		n := 1
		if req.Key.Subject == "B" {
			n = 2
		}
		return sample{N: n, Complete: true}, resolve.Meta{}, nil
	}}
	r := resolve.New(spec(), testkit.ResolveClock(c, testkit.Calendar{}), st, 0, p)
	ctx := context.Background()

	if err := st.Put(ctx, resolve.Record{Key: resolve.Key{Dataset: "sample", Subject: "A", Date: friday}, Payload: []byte(`{"n":10,"complete":true}`),
		Status: "ok", Provider: "src", Basis: spec().Basis, Finalized: true}); err != nil {
		t.Fatal(err)
	}
	gotA, missA := r.StoredSubject(ctx, "A", []string{friday})
	gotB, missB := r.StoredSubject(ctx, "B", []string{friday})
	if gotA[friday].Value.N != 10 || len(missA) != 0 || len(gotB) != 0 || len(missB) != 1 {
		t.Fatalf("subject isolation on store/read: A=%+v/%v B=%+v/%v", gotA, missA, gotB, missB)
	}
	if got, _ := r.Stored(ctx, []string{friday}); len(got) != 0 {
		t.Fatalf("empty subject must not see subject A: %+v", got)
	}

	env := r.Resolve(ctx, resolve.Key{Subject: "B", Date: friday})
	if env.Value.N != 2 || env.Key.Subject != "B" {
		t.Fatalf("resolve B: %+v", env)
	}
	gotB, _ = r.StoredSubject(ctx, "B", []string{friday})
	gotA, _ = r.StoredSubject(ctx, "A", []string{friday})
	if gotB[friday].Value.N != 2 || gotA[friday].Value.N != 10 {
		t.Fatalf("after resolve: A=%+v B=%+v", gotA, gotB)
	}
}

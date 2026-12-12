package resolve_test

import (
	"errors"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/internal/testsupport"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"gorm.io/gorm"
)

// 体量大的原始返回（全市场 1 分钟 K）只留最近几天：PruneBefore 只删指定来源、早于给定日的原始返回，
// 不碰其他来源，也不碰由它算出、存在别的数据集里的结果；只读库不删。
func TestRawCachePruneBeforeKeepsRecentAndOtherSources(t *testing.T) {
	dao := testsupport.TempDB(t)
	for name, store := range map[string]resolve.Store{"mem": resolve.NewMemStore(), "gorm": resolve.NewGormStore(func() *gorm.DB { return dao })} {
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			c := resolve.RawCache{Store: store}
			for _, day := range []string{"2026-12-01", "2026-12-02", "2026-12-03"} {
				for _, src := range []string{"big", "small"} {
					if err := c.Keep(ctx, src, day, "batch-1", []byte(`{}`)); err != nil {
						t.Fatal(err)
					}
				}
				if err := store.Put(ctx, resolve.Record{Key: resolve.Key{Dataset: "features", Date: day}, Payload: []byte(`{}`), Status: "ok", Finalized: true}); err != nil {
					t.Fatal(err)
				}
			}
			n, err := c.PruneBefore(ctx, "big", "2026-12-02")
			if err != nil || n != 1 {
				t.Fatalf("pruned %d, err %v", n, err)
			}
			got, _ := c.ListStoredDates(ctx, "big", "batch-1", "", 0)
			if len(got) != 2 || got[1] != "2026-12-02" {
				t.Fatalf("big after prune: %v", got)
			}
			if got, _ := c.ListStoredDates(ctx, "small", "batch-1", "", 0); len(got) != 3 {
				t.Fatalf("other source touched: %v", got)
			}
			if _, ok, _ := store.Get(ctx, resolve.Key{Dataset: "features", Date: "2026-12-01"}); !ok {
				t.Fatal("derived results must survive raw pruning")
			}
			if _, err := (resolve.RawCache{Store: resolve.ReadOnly(store)}).PruneBefore(ctx, "big", "2026-12-03"); !errors.Is(err, resolve.ErrNoStore) {
				t.Fatalf("read-only store must refuse: %v", err)
			}
		})
	}
}

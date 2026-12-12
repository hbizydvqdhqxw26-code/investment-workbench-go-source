package capability

import (
	"context"
	"database/sql"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	_ "modernc.org/sqlite"
)

func TestSavePolicyNewsDedupesAndReadsBackViaArchive(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "archive.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE policy_news (
		id INTEGER PRIMARY KEY, title TEXT, url TEXT UNIQUE, date TEXT, source TEXT, deleted_at TEXT, created_at TEXT, updated_at TEXT
	)`); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 7, 18, 20, 0, 0, market.TradingLocation)
	items := []market.PolicyNewsItem{
		{Title: "关于推进能源绿色转型的通知", Url: "https://www.nea.gov.cn/a.htm", Date: "2026-12-07", Source: "国家能源局"},
		{Title: "空链接应被忽略", Url: "   ", Date: "2026-12-07", Source: "国家能源局"},
		{Title: "关于完善财政政策支持的意见", Url: "https://www.mof.gov.cn/b.htm", Date: "2026-12-06", Source: "财政部"},
	}
	saved, err := SavePolicyNews(t.Context(), db, items, at)
	if err != nil || saved != 2 {
		t.Fatalf("first SavePolicyNews = %d, %v, want 2", saved, err)
	}
	saved2, err := SavePolicyNews(t.Context(), db, items, at.Add(time.Hour))
	if err != nil || saved2 != 0 {
		t.Fatalf("duplicate SavePolicyNews = %d, %v, want 0", saved2, err)
	}
	pkt, err := (AnomalySource{HistoryDB: dbPath}).PolicyNewsArchive(t.Context(), PolicyNewsArchiveInput{
		StartDate: "2026-12-06",
		EndDate:   "2026-12-07",
		Limit:     10,
	})
	if err != nil || pkt.Status != "ok" {
		t.Fatalf("PolicyNewsArchive readback = %+v, %v", pkt, err)
	}
}

func TestCollectPolicyNewsCountsAndSavesEveryDepartment(t *testing.T) {
	var mu sync.Mutex
	var saved []string
	crawl := func(_ context.Context, dept string) []market.PolicyNewsItem {
		if dept == "断网部" {
			return nil
		}
		return []market.PolicyNewsItem{
			{Title: dept + "一", Url: "https://x/" + dept + "/1", Date: "2026-12-06", Source: dept},
			{Title: dept + "二", Url: "https://x/" + dept + "/2", Date: "2026-12-07", Source: dept},
		}
	}
	save := func(_ context.Context, items []market.PolicyNewsItem) (int64, error) {
		mu.Lock()
		defer mu.Unlock()
		for _, it := range items {
			saved = append(saved, it.Url)
		}
		return int64(len(items) - 1), nil
	}
	res, err := collectPolicyNews(t.Context(), []string{"甲部", "乙部", "断网部"}, crawl, save, 2)
	if err != nil {
		t.Fatal(err)
	}
	if res.Departments != 3 || res.Empty != 1 || res.Fetched != 4 || res.Saved != 2 || res.LatestDate != "2026-12-07" {
		t.Fatalf("结果不对：%+v", res)
	}
	if len(saved) != 4 {
		t.Fatalf("取到的 4 条都应交给入库，实际 %d", len(saved))
	}
}

func TestPolicyArchiveSlotsAndNextCollect(t *testing.T) {
	at := func(s string) time.Time {
		v, err := time.ParseInLocation("2006-01-02 15:04", s, market.TradingLocation)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	cases := map[string]string{
		"2026-11-14 07:00": "2026-11-13 18:20",
		"2026-11-14 08:20": "2026-11-14 08:20",
		"2026-11-14 12:00": "2026-11-14 08:20",
		"2026-11-14 23:59": "2026-11-14 18:20",
	}
	for now, want := range cases {
		if got := LastPolicyArchiveSlot(at(now)); !got.Equal(at(want)) {
			t.Errorf("%s 的上一个归档时刻应为 %s，实际 %s", now, want, got.Format("2006-01-02 15:04"))
		}
	}
	if got := NextPolicyCollect(at("2026-12-07 08:25"), "2026-12-07 08:20"); !got.Equal(at("2026-12-07 18:20")) {
		t.Fatalf("after 08:20 slot, next = %s, want 2026-12-07 18:20", got.Format("2006-01-02 15:04"))
	}
	if got := NextPolicyCollect(at("2026-12-07 18:25"), "2026-12-07 18:20"); !got.Equal(at("2026-12-08 08:20")) {
		t.Fatalf("after 18:20 slot, next = %s, want 2026-12-08 08:20", got.Format("2006-01-02 15:04"))
	}
}

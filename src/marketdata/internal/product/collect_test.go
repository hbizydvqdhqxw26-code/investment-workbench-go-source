package product

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
)

type fakeClock struct{ t time.Time }

func (c *fakeClock) Now() time.Time { return c.t }

func testCollector(t *testing.T, clock *fakeClock, domains ...CollectDomain) Collector {
	t.Helper()
	db, err := openWritableArchive(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return Collector{DB: db, Domains: domains, Now: clock.Now, Owner: "test/1"}
}

func hourly(now time.Time, _ string, _ bool) time.Time { return now.Add(time.Hour) }

func TestCollectRecordsWatermarkFailuresAndRecovery(t *testing.T) {
	clock := &fakeClock{time.Date(2026, 12, 7, 17, 0, 0, 0, market.TradingLocation)}
	fail := true
	var seen []string
	d := CollectDomain{Name: "futures", Next: hourly, Run: func(_ context.Context, _ *sql.DB, _ time.Time, watermark string) (CollectOutcome, error) {
		seen = append(seen, watermark)
		if fail {
			return CollectOutcome{}, errors.New("源超时")
		}
		return CollectOutcome{Rows: 4, Watermark: "2026-12-07", Gaps: []string{"IM：未取到主力合约"}}, nil
	}}
	c := testCollector(t, clock, d)
	jobs, err := c.Jobs(t.Context())
	if err != nil || len(jobs) != 1 || jobs[0].State != JobNeverRun {
		t.Fatalf("未运行过的域也要列出：%+v %v", jobs, err)
	}
	for range 2 {
		if runs, err := c.RunOnce(t.Context(), c.Domains); err != nil || runs[0].Error != "源超时" {
			t.Fatalf("失败应记录在运行结果里：%+v %v", runs, err)
		}
	}
	job, _ := c.job(t.Context(), "futures")
	if job.State != JobFailed || job.Attempts != 2 || job.LastError != "源超时" || job.LeaseOwner != "" || job.LastSuccessAt != "" {
		t.Fatalf("连续失败应计次、交出租约：%+v", job)
	}
	fail = false
	clock.t = clock.t.Add(time.Minute)
	runs, err := c.RunOnce(t.Context(), c.Domains)
	if err != nil || runs[0].Outcome == nil || runs[0].LeaseGeneration != 3 {
		t.Fatalf("恢复后应成功：%+v %v", runs, err)
	}
	job, _ = c.job(t.Context(), "futures")
	want := clock.t.Add(time.Hour).Format(time.RFC3339)
	if job.State != JobIdle || job.Attempts != 0 || job.Watermark != "2026-12-07" || job.LastRows != 4 ||
		job.NextRunAt != want || len(job.Gaps) != 1 || job.LastError != "" || job.LastSuccessAt == "" {
		t.Fatalf("成功应推进水位、清零失败、记下漏采与下一次时点：%+v", job)
	}
	// 水位不回退：后一次只覆盖更早的日期时保留已有水位，并把已有水位交给采集函数。
	d.Run = func(_ context.Context, _ *sql.DB, _ time.Time, watermark string) (CollectOutcome, error) {
		seen = append(seen, watermark)
		return CollectOutcome{Watermark: "2026-12-04"}, nil
	}
	c.Domains = []CollectDomain{d}
	if _, err := c.RunOnce(t.Context(), c.Domains); err != nil {
		t.Fatal(err)
	}
	job, _ = c.job(t.Context(), "futures")
	if job.Watermark != "2026-12-07" || strings.Join(seen, ",") != ",,,2026-12-07" {
		t.Fatalf("水位回退或未传给采集函数：%+v %q", job, seen)
	}
}

func TestCollectLeaseKeepsOneWriterAndRejectsLateResults(t *testing.T) {
	clock := &fakeClock{time.Date(2026, 12, 7, 10, 0, 0, 0, market.TradingLocation)}
	var other Collector
	var inner []CollectRun
	d := CollectDomain{Name: "telegraph", Next: hourly}
	d.Run = func(context.Context, *sql.DB, time.Time, string) (CollectOutcome, error) {
		// 同一域被另一个进程在租约内再次请求：跳过。
		runs, err := other.RunOnce(t.Context(), other.Domains)
		if err != nil {
			t.Fatal(err)
		}
		inner = append(inner, runs...)
		// 租约过期后另一个进程接管并完成。
		clock.t = clock.t.Add(CollectLease + time.Second)
		other.Domains[0].Run = func(context.Context, *sql.DB, time.Time, string) (CollectOutcome, error) {
			return CollectOutcome{Rows: 2, Watermark: "2026-12-07 10:10:00"}, nil
		}
		runs, err = other.RunOnce(t.Context(), other.Domains)
		if err != nil {
			t.Fatal(err)
		}
		inner = append(inner, runs...)
		return CollectOutcome{Rows: 9, Watermark: "2026-12-07 10:00:00"}, nil
	}
	c := testCollector(t, clock, d)
	other = Collector{DB: c.DB, Domains: []CollectDomain{{Name: "telegraph", Next: hourly}}, Now: clock.Now, Owner: "test/2"}
	runs, err := c.RunOnce(t.Context(), c.Domains)
	if err != nil {
		t.Fatal(err)
	}
	if len(inner) != 2 || !strings.Contains(inner[0].Skipped, "test/1 持有租约") || inner[1].LeaseGeneration != 2 || inner[1].LeaseLost {
		t.Fatalf("租约内应跳过，过期后由另一进程接管：%+v", inner)
	}
	if !runs[0].LeaseLost || runs[0].LeaseGeneration != 1 {
		t.Fatalf("迟到的结果应报告租约已失：%+v", runs[0])
	}
	job, _ := c.job(t.Context(), "telegraph")
	if job.LastRows != 2 || job.Watermark != "2026-12-07 10:10:00" || job.LeaseGeneration != 2 || job.State != JobIdle {
		t.Fatalf("任务记录应保留接管者的结果：%+v", job)
	}
}

func TestCollectCancelResumeAndInterrupt(t *testing.T) {
	clock := &fakeClock{time.Date(2026, 12, 7, 10, 0, 0, 0, market.TradingLocation)}
	var c Collector
	cancelInside := false
	calls := 0
	d := CollectDomain{Name: "telegraph", Next: hourly, Run: func(ctx context.Context, _ *sql.DB, _ time.Time, _ string) (CollectOutcome, error) {
		calls++
		if cancelInside {
			if _, err := c.Cancel(t.Context(), "telegraph"); err != nil {
				t.Fatal(err)
			}
		}
		return CollectOutcome{Rows: 1}, ctx.Err()
	}}
	c = testCollector(t, clock, d)
	job, err := c.Cancel(t.Context(), "telegraph")
	if err != nil || job.State != JobCancelled || !job.CancelRequested {
		t.Fatalf("取消：%+v %v", job, err)
	}
	runs, _ := c.RunOnce(t.Context(), c.Domains)
	if calls != 0 || !strings.Contains(runs[0].Skipped, "data jobs resume") {
		t.Fatalf("已取消的域不应运行：%+v", runs)
	}
	if job, err = c.Resume(t.Context(), "telegraph"); err != nil || job.State != JobIdle || job.CancelRequested || job.NextRunAt != clock.t.Format(time.RFC3339) {
		t.Fatalf("恢复应立即可采：%+v %v", job, err)
	}
	// 运行中被取消：这一次照常落数据，之后停在取消状态。
	cancelInside = true
	if runs, _ = c.RunOnce(t.Context(), c.Domains); calls != 1 || runs[0].Outcome == nil {
		t.Fatalf("运行中的那一次应完成：%+v", runs)
	}
	if job, _ = c.job(t.Context(), "telegraph"); job.State != JobCancelled || job.LastRows != 1 {
		t.Fatalf("运行结束后应停在取消状态：%+v", job)
	}
	// 进程收到中断：返回 context.Canceled，不计失败，下次立即续采。
	cancelInside = false
	c.Resume(t.Context(), "telegraph")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := c.RunOnce(ctx, c.Domains); !errors.Is(err, context.Canceled) {
		t.Fatalf("中断应返回 context.Canceled：%v", err)
	}
	if job, _ = c.job(t.Context(), "telegraph"); job.Attempts != 0 || job.NextRunAt != clock.t.Format(time.RFC3339) || job.LeaseOwner != "" {
		t.Fatalf("中断应交出租约、不计失败、立即续采：%+v", job)
	}
}

func TestCollectReportsStaleLeaseFromKilledProcess(t *testing.T) {
	clock := &fakeClock{time.Date(2026, 12, 7, 10, 0, 0, 0, market.TradingLocation)}
	c := testCollector(t, clock, CollectDomain{Name: "futures", Next: hourly,
		Run: func(context.Context, *sql.DB, time.Time, string) (CollectOutcome, error) {
			return CollectOutcome{}, nil
		}})
	if _, err := c.DB.Exec(`INSERT INTO collect_jobs (domain, state, lease_owner, lease_generation, lease_expires_at)
		VALUES ('futures', 'running', 'gone/9', 4, ?)`, stamp(clock.t.Add(-time.Second))); err != nil {
		t.Fatal(err)
	}
	job, _ := c.job(t.Context(), "futures")
	if job.State != JobFailed || !strings.Contains(job.LastError, "租约已过期") {
		t.Fatalf("强杀遗留的租约不应显示为运行中：%+v", job)
	}
	runs, err := c.RunOnce(t.Context(), c.Domains)
	if err != nil || runs[0].LeaseGeneration != 5 || runs[0].Skipped != "" {
		t.Fatalf("过期租约应可续采：%+v %v", runs, err)
	}
}

func TestCollectFollowRunsDueDomainsUntilInterrupted(t *testing.T) {
	clock := &fakeClock{time.Date(2026, 12, 7, 10, 0, 0, 0, market.TradingLocation)}
	count := map[string]int{}
	run := func(name string) func(context.Context, *sql.DB, time.Time, string) (CollectOutcome, error) {
		return func(context.Context, *sql.DB, time.Time, string) (CollectOutcome, error) {
			count[name]++
			return CollectOutcome{}, nil
		}
	}
	soon := func(now time.Time, _ string, _ bool) time.Time { return now }
	c := testCollector(t, clock,
		CollectDomain{Name: "telegraph", Next: soon, Run: run("telegraph")},
		CollectDomain{Name: "futures", Next: hourly, Run: run("futures")})
	ctx, cancel := context.WithCancel(t.Context())
	emitted := 0
	err := c.Follow(ctx, c.Domains, func(r CollectRun) error {
		emitted++
		if emitted == 4 {
			cancel()
		}
		return nil
	})
	if !errors.Is(err, context.Canceled) || count["futures"] != 1 || count["telegraph"] != 3 {
		t.Fatalf("到期的域应反复运行，未到期的不运行：%v %+v", err, count)
	}
}

func TestExportArchiveRangeAndRestore(t *testing.T) {
	dir := t.TempDir()
	db, err := openWritableArchive(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`INSERT INTO futures_position_daily (variety, contract, trade_date, net_position, index_source, index_fetched_at) VALUES
		('IM','IM2612','2026-12-03',-5,'tdx.daily','2026-12-03T17:00:00+08:00'), ('IM','IM2612','2026-12-07',-6,NULL,NULL);
		INSERT INTO telegraph_list (time, data_time, title, source, source_id) VALUES
		('2026-12-07 09:30:00','2026-12-07T01:30:00Z','a','财联社电报','1'), ('2026-12-01 09:30:00','2026-12-01T01:30:00Z','b','财联社电报','2');
		INSERT INTO policy_news (title, url, date) VALUES ('p', 'https://example.invalid/p', NULL);
		INSERT INTO collect_jobs (domain, state) VALUES ('futures', 'idle')`); err != nil {
		t.Fatal(err)
	}
	boards := filepath.Join(dir, BoardsName)
	if err := os.WriteFile(boards, []byte(`{"boards":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "export")
	manifest, err := ExportArchive(t.Context(), db, boards, target, "2026-12-02", "", "v-test", "2026-12-07T20:00:00+08:00")
	if err != nil {
		t.Fatal(err)
	}
	if f := manifest.Tables["futures_position_daily"]; f.Seen != 2 || f.Start != "2026-12-03" {
		t.Fatalf("期指应导出范围内两行：%+v", f)
	}
	if tg := manifest.Tables["telegraph_list"]; tg.Seen != 1 || tg.Start != "2026-12-07" {
		t.Fatalf("快讯按上海日期过滤：%+v", tg)
	}
	if p := manifest.Tables["policy_news"]; p.Seen != 0 {
		t.Fatalf("缺日期的行在按范围导出时不带：%+v", p)
	}
	if !manifest.Boards || !strings.Contains(manifest.Restore, "--boards-file") {
		t.Fatalf("应带板块文件与恢复命令：%+v", manifest)
	}
	if _, err := ExportArchive(t.Context(), db, boards, target, "", "", "v-test", ""); err == nil || !strings.Contains(err.Error(), "已有") {
		t.Fatalf("不能覆盖已有导出：%v", err)
	}
	exported, err := sql.Open("sqlite", filepath.Join(target, ArchiveName))
	if err != nil {
		t.Fatal(err)
	}
	var jobsTables int
	exported.QueryRow(`SELECT count(*) FROM sqlite_master WHERE name = 'collect_jobs'`).Scan(&jobsTables)
	exported.Close()
	if jobsTables != 0 {
		t.Fatal("本机采集任务记录不应导出")
	}
	restoreDir := t.TempDir()
	report, err := ImportArchive(t.Context(), restoreDir, filepath.Join(target, ArchiveName), filepath.Join(target, BoardsName), false)
	if err != nil || report.Tables["futures_position_daily"].Written != 2 || report.Tables["telegraph_list"].Written != 1 || report.BoardsWritten != 0 {
		t.Fatalf("导出目录应能由 data import 恢复：%+v %v", report, err)
	}
	restored, err := openWritableArchive(t.Context(), restoreDir)
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	var source string
	if err := restored.QueryRow(`SELECT index_source FROM futures_position_daily WHERE trade_date = '2026-12-03'`).Scan(&source); err != nil || source != "tdx.daily" {
		t.Fatalf("恢复应保留现货来源：%q %v", source, err)
	}
	if raw, err := os.ReadFile(filepath.Join(restoreDir, BoardsName)); err != nil || string(raw) != `{"boards":[]}` {
		t.Fatalf("恢复应写回板块文件：%q %v", raw, err)
	}
}

func TestCompareArchiveShowsWatermarksAndOneSidedDays(t *testing.T) {
	dir := t.TempDir()
	db, err := openWritableArchive(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO futures_position_daily (contract, trade_date) VALUES
		('IF2612','2026-12-04'), ('IH2612','2026-12-04'), ('IF2612','2026-12-07')`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	legacyPath := filepath.Join(t.TempDir(), "stock.db")
	legacy, err := sql.Open("sqlite", legacyPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := legacy.Exec(`CREATE TABLE futures_position_daily (contract TEXT, trade_date TEXT)`); err != nil {
		t.Fatal(err)
	}
	if _, err := legacy.Exec(`INSERT INTO futures_position_daily VALUES ('IF2612','2026-12-03'), ('IF2612','2026-12-04'), ('', '2026-12-05')`); err != nil {
		t.Fatal(err)
	}
	legacy.Close()
	tables, err := CompareArchive(t.Context(), dir, legacyPath, 10)
	if err != nil {
		t.Fatal(err)
	}
	f := tables["futures_position_daily"]
	if f.LegacyStart != "2026-12-03" || f.LegacyEnd != "2026-12-04" || f.ArchiveStart != "2026-12-04" || f.ArchiveEnd != "2026-12-07" {
		t.Fatalf("watermarks (rows without identity excluded): %+v", f)
	}
	if len(f.Days) != 3 || f.Days[0] != (CompareDay{"2026-12-07", 0, 1}) || f.Days[1] != (CompareDay{"2026-12-04", 1, 2}) ||
		strings.Join(f.LegacyOnly, ",") != "2026-12-03" || strings.Join(f.ArchiveOnly, ",") != "2026-12-07" {
		t.Fatalf("per-day counts: %+v", f)
	}
	if tables["telegraph_list"].Gap != "legacy 没有该表" {
		t.Fatalf("a missing legacy table is reported: %+v", tables["telegraph_list"])
	}
	if _, err := CompareArchive(t.Context(), t.TempDir(), legacyPath, 10); err == nil {
		t.Fatal("no standalone archive must be an error")
	}
}

func TestTelegraphGoTimestampFormatsInImportExportCompare(t *testing.T) {
	legacyPath := filepath.Join(t.TempDir(), "stock.db")
	legacy, err := sql.Open("sqlite", legacyPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := legacy.Exec(`CREATE TABLE telegraph_list (
		time TEXT, data_time TEXT, title TEXT, content TEXT, is_red INTEGER, url TEXT, source TEXT, source_id TEXT, deleted_at TEXT
	)`); err != nil {
		t.Fatal(err)
	}
	if _, err := legacy.Exec(`INSERT INTO telegraph_list (time, data_time, title, content, is_red, url, source, source_id) VALUES
		('17:02:28', '2026-12-03 17:02:28.9919079 +0800 CST', 't3', 'c3', 0, 'u3', '财联社电报', 'id3'),
		('23:59:58', '2026-12-04 23:59:58 +0800 CST', 't4', 'c4', 0, 'u4', '财联社电报', 'id4'),
		('12:30:00', '2026-12-06 12:30:00 -0500 EST', 't7est', 'c7est', 0, 'u7a', '财联社电报', 'id7a'),
		('23:59:59', '', 't-nodate', 'c-nodate', 0, 'u0', '财联社电报', 'id0')`); err != nil {
		t.Fatal(err)
	}
	legacy.Close()

	// 1. Standalone archive has a newly collected RFC3339 row on 2026-12-07.
	dir := t.TempDir()
	db, err := openWritableArchive(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO telegraph_list (time, data_time, title, content, is_red, url, source, source_id) VALUES
		('2026-12-07 22:07:15', '2026-12-07T22:07:15+08:00', 't7new', 'c7new', 0, 'u7b', '财联社电报', 'id7b')`); err != nil {
		t.Fatal(err)
	}
	db.Close()

	cmp, err := CompareArchive(t.Context(), dir, legacyPath, 10)
	if err != nil {
		t.Fatal(err)
	}
	tl := cmp["telegraph_list"]
	if tl.LegacyStart != "2026-12-03" || tl.LegacyEnd != "2026-12-07" {
		t.Fatalf("legacy telegraph bounds must convert Go timestamps to Shanghai YYYY-MM-DD (not HH:MM:SS): %+v", tl)
	}
	if len(tl.Days) != 3 || tl.Days[0] != (CompareDay{"2026-12-07", 1, 1}) ||
		tl.Days[1] != (CompareDay{"2026-12-04", 1, 0}) || tl.Days[2] != (CompareDay{"2026-12-03", 1, 0}) {
		t.Fatalf("telegraph per-day compare mismatch: %+v", tl)
	}

	// 2. Import legacy into dir and verify bounds + date-filtered export.
	rep, err := ImportArchive(t.Context(), dir, legacyPath, "", false)
	if err != nil {
		t.Fatal(err)
	}
	imp := rep.Tables["telegraph_list"]
	if imp.Start != "2026-12-03" || imp.End != "2026-12-07" || imp.Written != 4 {
		t.Fatalf("import telegraph bounds/count mismatch: %+v", imp)
	}

	db, err = openWritableArchive(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	expDir := filepath.Join(t.TempDir(), "exp")
	manifest, err := ExportArchive(t.Context(), db, "", expDir, "2026-12-04", "2026-12-07", "v-test", "2026-12-07T23:10:00+08:00")
	if err != nil {
		t.Fatal(err)
	}
	exp := manifest.Tables["telegraph_list"]
	if exp.Written != 3 || exp.Start != "2026-12-04" || exp.End != "2026-12-07" {
		t.Fatalf("date-filtered export must keep Go-formatted rows in Shanghai range: %+v", exp)
	}
}

func TestCompareArchiveSplitsTelegraphBySource(t *testing.T) {
	dir := t.TempDir()
	db, err := openWritableArchive(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO telegraph_list (source, source_id, time) VALUES ('财联社电报', '1', '2026-12-07 09:00:00')`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	legacyPath := filepath.Join(t.TempDir(), "stock.db")
	legacy, err := sql.Open("sqlite", legacyPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := legacy.Exec(`CREATE TABLE telegraph_list (source TEXT, source_id TEXT, time TEXT, data_time TEXT);
		INSERT INTO telegraph_list VALUES ('财联社电报', '1', '2026-12-07 09:00:00', NULL), ('新浪财经', '9', '2026-12-07 09:01:00', NULL),
		('新浪财经', '8', '2026-12-07 09:02:00', NULL)`); err != nil {
		t.Fatal(err)
	}
	legacy.Close()
	tables, err := CompareArchive(t.Context(), dir, legacyPath, 10)
	if err != nil {
		t.Fatal(err)
	}
	tg := tables["telegraph_list"]
	if len(tg.LegacyOnly) != 0 || tg.Days[0] != (CompareDay{"2026-12-07", 3, 1}) {
		t.Fatalf("the combined count hides which source is missing: %+v", tg)
	}
	cls, sina := tg.BySource["财联社电报"], tg.BySource["新浪财经"]
	if cls.Days[0] != (CompareDay{"2026-12-07", 1, 1}) || len(cls.LegacyOnly) != 0 ||
		strings.Join(sina.LegacyOnly, ",") != "2026-12-07" || sina.Days[0] != (CompareDay{"2026-12-07", 2, 0}) || len(tg.BySource) != 2 {
		t.Fatalf("by source: %+v", tg.BySource)
	}
}

// 归档写不进去（2026-12-08 Windows 低完整性进程报 attempt to write a readonly database）时，
// 运行记录要带上错误，不能既无结果也无错误，让调用方当成功去读结果。
func TestCollectArchiveWriteFailureIsRecordedAsError(t *testing.T) {
	clock := &fakeClock{time.Date(2026, 12, 7, 17, 0, 0, 0, market.TradingLocation)}
	c := testCollector(t, clock, CollectDomain{Name: "futures", Next: hourly,
		Run: func(context.Context, *sql.DB, time.Time, string) (CollectOutcome, error) { return CollectOutcome{}, nil }})
	c.DB.SetMaxOpenConns(1)
	if _, err := c.DB.ExecContext(t.Context(), "PRAGMA query_only = ON"); err != nil {
		t.Fatal(err)
	}
	runs, err := c.RunOnce(t.Context(), c.Domains)
	if err == nil || len(runs) != 1 || runs[0].Error == "" || runs[0].Outcome != nil {
		t.Fatalf("写失败应作为错误记录：%+v %v", runs, err)
	}
}

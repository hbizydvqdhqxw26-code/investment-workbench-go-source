package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/capability"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/pools"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market/markettest"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
	"go-stock/backend/apppath"
	"go-stock/backend/chat"
	"go-stock/backend/data"
	"go-stock/backend/db"
	"go-stock/backend/models"

	"github.com/cloudwego/eino/adk"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

type reviewTestEvent struct {
	name   string
	fields map[string]string
}

func setupReviewBinding(t *testing.T) (*App, <-chan reviewTestEvent) {
	t.Helper()
	conn, err := gorm.Open(sqlite.New(sqlite.Config{DriverName: "sqlite", DSN: filepath.Join(t.TempDir(), "review.db")}), &gorm.Config{Logger: gormlogger.Default.LogMode(gormlogger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.AutoMigrate(&data.Settings{}, &data.AIConfig{}); err != nil {
		t.Fatal(err)
	}
	if err := migrateReviewReports(conn); err != nil {
		t.Fatal(err)
	}
	sqlDB, err := conn.DB()
	if err != nil {
		t.Fatal(err)
	}
	oldDB, oldEmit, oldConfig := db.Dao, wailsEmit, sidebarConfigByID
	db.Dao = conn
	events := make(chan reviewTestEvent, 4096)
	wailsEmit = func(_ context.Context, name string, args ...any) {
		events <- reviewTestEvent{name, args[0].(map[string]string)}
	}
	t.Cleanup(func() {
		db.Dao, wailsEmit, sidebarConfigByID = oldDB, oldEmit, oldConfig
		_ = sqlDB.Close()
	})
	return &App{ctx: t.Context()}, events
}

// reviewFixturePool 某日涨停池的在线原始返回（rows 为东财 pool 行，空串 = 空池；其它池没有返回）经真实抓取路径
// 得到的四池，作为这一天的在线结果（夹具来源按日期给出）。
func reviewFixturePool(snaps map[string]market.PoolSnapshot, day string, fetched time.Time, rows string) {
	snaps["|"+day[:4]+"-"+day[4:6]+"-"+day[6:]] = markettest.PoolSnapshot(day, fetched, map[string]string{"zt": rows})
}

func waitReviewEvent(t *testing.T, events <-chan reviewTestEvent, date, suffix string) reviewTestEvent {
	t.Helper()
	for {
		select {
		case event := <-events:
			if event.fields["date"] != date {
				t.Fatalf("wrong event date: %+v", event)
			}
			if strings.HasSuffix(event.name, suffix) {
				return event
			}
		case <-t.Context().Done():
			t.Fatal("test context cancelled")
		case <-time.After(90 * time.Second):
			t.Fatal("no report event")
		}
	}
}

func TestReviewBinding(t *testing.T) {
	app, events := setupReviewBinding(t)
	root := t.TempDir()
	t.Setenv("WB_SNAPSHOT_CONFIG", filepath.Join(root, "not-configured"))
	// 四池：夹具就是各日的在线结果（测试不联网）。
	clock := testkit.ResolveClock(testkit.At("2026-11-20 16:00"), testkit.Calendar{})
	poolSnaps := map[string]market.PoolSnapshot{}
	poolResolver := resolve.New(pools.Spec(), clock, nil, 0, testkit.Fixed("fixture", poolSnaps))
	t.Cleanup(pools.Use(poolResolver))
	t.Cleanup(sources.Use(resolve.NewMemStore()))
	const date = "2026-11-04"
	fetched, err := time.ParseInLocation(contract.AsOfDateTimeLayout, date+" 15:30:00", market.TradingLocation)
	if err != nil {
		t.Fatal(err)
	}
	reviewFixturePool(poolSnaps, "20261104", fetched, `{"c":"000530","lbc":2}`)
	reviewFixturePool(poolSnaps, "20261105", fetched.Add(48*time.Hour), "")
	reviewFixturePool(poolSnaps, "20261106", fetched.Add(48*time.Hour), "")

	// 2026-11-07 是周六：确实没有四池（empty），不能被别的日子顶替。
	missing, err := app.ReadReviewContext("daily", "2026-11-07")
	if err != nil || missing.AsOf != nil || missing.EvidenceDate != "" || !strings.Contains(string(missing.Packets["pool_snapshot"]), `"status":"empty"`) {
		t.Fatalf("requested date gap lost: %+v, %v", missing, err)
	}
	unknownStrategy, err := app.ReadReviewContext("strategy", "2026-11-04")
	if err != nil || unknownStrategy.AsOf != nil || !strings.Contains(string(unknownStrategy.Packets["pool_snapshot"]), `"status":"unavailable"`) {
		t.Fatalf("strategy with no prior archive: %+v, %v", unknownStrategy, err)
	}
	strategy, err := app.ReadReviewContext("strategy", "2026-11-06")
	if err != nil || strategy.EvidenceDate != date {
		t.Fatalf("strategy admitted same-day or late archive: %+v, %v", strategy, err)
	}
	if _, err := app.GenerateReview("daily", date, 9, ""); err == nil {
		t.Fatal("missing connection accepted")
	}
	if _, err := app.ReadReviewContext("daily", "2026-02-30"); err == nil {
		t.Fatal("invalid day accepted")
	}

	evidence, err := app.ReadReviewContext("daily", date)
	if err != nil || evidence.EvidenceDate != date || !strings.Contains(string(evidence.Packets["pool_snapshot"]), `"status":"partial"`) ||
		!strings.Contains(string(evidence.Packets["historical_snapshot"]), `"status":"unavailable"`) {
		t.Fatalf("data gaps lost: %+v, %v", evidence, err)
	}
	var mode atomic.Int32
	var submitted atomic.Value
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Tools    []json.RawMessage
			Messages []struct{ Content string }
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Tools) != 0 || len(req.Messages) == 0 {
			t.Errorf("unexpected model request tools=%d err=%v", len(req.Tools), err)
			http.Error(w, "bad request", 400)
			return
		}
		submitted.Store(req.Messages[len(req.Messages)-1].Content)
		current := mode.Load()
		if current == 2 {
			http.Error(w, `{"error":{"message":"fixture-key invalid"}}`, http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		chunk := func(delta, finish string) {
			fmt.Fprintf(w, "data: {\"id\":\"fixture\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"deepseek-flash\",\"choices\":[{\"index\":0,\"delta\":%s,\"finish_reason\":%s}]}\n\n", delta, finish)
			w.(http.Flusher).Flush()
		}
		if current != 3 {
			chunk(fmt.Sprintf(`{"content":"# 报告 %d\n正文"}`, current), "null")
		}
		if current == 4 {
			<-r.Context().Done()
			return
		}
		chunk("{}", `"stop"`)
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer server.Close()
	sidebarConfigByID = func(id int) (data.AIConfig, bool) {
		return data.AIConfig{BaseUrl: server.URL, ModelName: "deepseek-flash", ApiKey: "fixture-key", TimeOut: 30}, id == 1
	}
	if _, err := app.GenerateReview("daily", missing.Date, 1, missing.Digest); err == nil {
		t.Fatal("generation accepted without sources")
	}
	if _, err := app.GenerateReview("daily", date, 1, "old-digest"); err == nil {
		t.Fatal("generation accepted stale preview")
	}
	launch := func(kind, day, digest string) {
		t.Helper()
		if result, err := app.GenerateReview(kind, day, 1, digest); err != nil || result != "生成中" {
			t.Fatalf("dispatch: %q %v", result, err)
		}
	}
	for _, attempt := range []int32{0, 1, 2, 3, 4} {
		mode.Store(attempt)
		launch("daily", date, evidence.Digest)
		if attempt == 4 {
			waitReviewEvent(t, events, date, "Progress")
			if _, err := app.GenerateReview("daily", date, 1, evidence.Digest); err == nil {
				t.Fatal("concurrent generation accepted")
			}
			active := app.GetDailyReviewByDate(date)
			if active == nil || app.DeleteDailyReview(active.ID) == "删除成功" {
				t.Fatal("deletion removed report during generation")
			}
			app.CancelReview("daily", date)
		}
		terminal := waitReviewEvent(t, events, date, "Generated")
		report := (&App{}).GetDailyReviewByDate(date)
		if report == nil {
			t.Fatal("missing report after reopen")
		}
		if attempt < 2 {
			raw, _ := json.Marshal(evidence)
			if report.Status != "success" || terminal.fields["status"] != "success" || report.Version != int(attempt)+1 ||
				report.Content != fmt.Sprintf("# 报告 %d\n正文", attempt) || report.InputContext != string(raw) ||
				!strings.HasSuffix(submitted.Load().(string), string(raw)) {
				t.Fatalf("successful report mismatch: %+v", terminal)
			}
		} else if report.Status != "failed" || terminal.fields["status"] != "failed" || report.Version != 2 ||
			report.Content != "# 报告 1\n正文" || report.DraftInputContext != report.InputContext ||
			strings.Contains(report.ErrorMessage, "fixture-key") || (attempt == 4 && report.Draft == "") {
			t.Fatalf("failed retry lost report or draft: %+v", terminal)
		}
	}
	var archived models.ReportVersion
	if err := db.Dao.Where("kind = ? AND report_date = ? AND version = ?", "daily", date, 1).Take(&archived).Error; err != nil ||
		archived.Content != "# 报告 0\n正文" || archived.InputDigest != evidence.Digest || archived.InputContext == "" {
		t.Fatalf("old version missing: %v", err)
	}
	list := app.GetDailyReviewList(1, 10)
	if list.Total != 1 || list.List[0].Content != "" || list.List[0].InputContext != "" || list.List[0].DraftChars == 0 {
		t.Fatalf("wrong report list projection: %+v", list)
	}
	mode.Store(0)
	launch("strategy", strategy.Date, strategy.Digest)
	if terminal := waitReviewEvent(t, events, strategy.Date, "Generated"); terminal.name != "morningStrategyGenerated" || terminal.fields["status"] != "success" {
		t.Fatalf("strategy generation: %+v", terminal)
	}
	if report := app.GetMorningStrategyByDate(strategy.Date); report == nil || report.InputDigest != strategy.Digest || app.GetMorningStrategyList(1, 10).Total != 1 {
		t.Fatal("strategy not reopenable")
	}
	if err := db.Dao.Model(&models.DailyReview{}).Where("review_date = ?", date).Update("status", "generating").Error; err != nil {
		t.Fatal(err)
	}
	if err := migrateReviewReports(db.Dao); err != nil {
		t.Fatal(err)
	}
	if report := app.GetDailyReviewByDate(date); report.Status != "failed" || report.Draft == "" {
		t.Fatal("restart recovery lost progress")
	}
	reviewFixturePool(poolSnaps, "20261104", fetched, `{"c":"000530","lbc":3}`)
	poolResolver.ResetMemo() // 在线结果变了（补采）：本进程记住的旧结果作废
	if changed, err := app.ReadReviewContext("daily", date); err != nil || changed.Digest == evidence.Digest {
		t.Fatalf("evidence update not detected: %s, %v", changed.Digest, err)
	}
	if _, err := app.GenerateReview("daily", date, 1, evidence.Digest); err == nil {
		t.Fatal("changed archive accepted stale preview")
	}
	report := app.GetDailyReviewByDate(date)
	if app.DeleteDailyReview(report.ID) != "删除成功" || app.GetDailyReviewByDate(date) != nil {
		t.Fatal("completed report could not be deleted")
	}
	changed, err := app.ReadReviewContext("daily", date)
	if err != nil {
		t.Fatal(err)
	}
	launch("daily", date, changed.Digest)
	if terminal := waitReviewEvent(t, events, date, "Generated"); terminal.fields["status"] != "success" {
		t.Fatalf("creating a new current report: %+v", terminal)
	}
	if current := app.GetDailyReviewByDate(date); current == nil || current.Version != 2 || current.InputDigest != changed.Digest {
		t.Fatal("new report reused an archived version number")
	}
}

func TestReviewShutdownWaitsForCancelledReportBeforeClosingSQLite(t *testing.T) {
	app, events := setupReviewBinding(t)
	conn := db.Dao
	t.Setenv("WB_SNAPSHOT_CONFIG", filepath.Join(t.TempDir(), "not-configured"))
	const date = "2026-11-04"
	clock := testkit.ResolveClock(testkit.At("2026-11-20 16:00"), testkit.Calendar{})
	snaps := map[string]market.PoolSnapshot{}
	reviewFixturePool(snaps, "20261104", testkit.At(date+" 15:30").Now(), `{"c":"000530","lbc":2}`)
	t.Cleanup(pools.Use(resolve.New(pools.Spec(), clock, nil, 0, testkit.Fixed("fixture", snaps))))
	t.Cleanup(sources.Use(resolve.NewMemStore()))
	evidence, err := app.ReadReviewContext("daily", date)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"id\":\"fixture\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"deepseek-flash\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"draft\"},\"finish_reason\":null}]}\n\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer server.Close()
	sidebarConfigByID = func(id int) (data.AIConfig, bool) {
		return data.AIConfig{BaseUrl: server.URL, ModelName: "deepseek-flash", ApiKey: "fixture-key", TimeOut: 30}, id == 1
	}
	saveStarted, saveAllowed := make(chan struct{}), make(chan struct{})
	releaseSave := sync.OnceFunc(func() { close(saveAllowed) })
	defer func() {
		releaseSave()
		app.stopReviewRuns(time.Second)
	}()
	if err := conn.Callback().Update().Before("gorm:update").Register("test:review_terminal", func(tx *gorm.DB) {
		if fields, ok := tx.Statement.Dest.(map[string]any); ok && fields["status"] == "failed" {
			close(saveStarted)
			<-saveAllowed
		}
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.GenerateReview("daily", date, 1, evidence.Digest); err != nil {
		t.Fatal(err)
	}
	waitReviewEvent(t, events, date, "Progress")
	if app.stopReviewRuns(100 * time.Millisecond) {
		t.Fatal("shutdown returned while the terminal SQLite update was blocked")
	}
	select {
	case <-saveStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("cancellation did not reach the SQLite update")
	}
	if _, err := app.GenerateReview("daily", date, 1, evidence.Digest); err == nil || !strings.Contains(err.Error(), "正在关闭") {
		t.Fatalf("GenerateReview accepted a request after shutdown: %v", err)
	}
	releaseSave()
	if !app.stopReviewRuns(5 * time.Second) {
		t.Fatal("terminal SQLite update did not drain")
	}
	terminal := waitReviewEvent(t, events, date, "Generated")
	report := app.GetDailyReviewByDate(date)
	if report == nil || report.Status != "failed" || !strings.Contains(report.ErrorMessage, "取消") ||
		report.Draft != "draft" || terminal.fields["errorMessage"] != report.ErrorMessage {
		t.Fatalf("terminal state was not saved before closing SQLite: report=%+v event=%+v", report, terminal)
	}
	sqlDB, err := conn.DB()
	if err != nil {
		t.Fatal(err)
	}
	if err := sqlDB.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestReviewShutdownTimesOutWhenModelIgnoresCancellation(t *testing.T) {
	app, _ := setupReviewBinding(t)
	const date = "2026-11-04"
	started, finishModel := make(chan struct{}), make(chan struct{})
	releaseModel := sync.OnceFunc(func() { close(finishModel) })
	defer func() {
		releaseModel()
		app.stopReviewRuns(time.Second)
	}()
	model := chat.FrozenRun(func(context.Context, string, string, adk.AgentRunOption, func(chat.Event)) error {
		close(started)
		<-finishModel
		return nil
	})
	ctx, cancel := context.WithCancel(t.Context())
	stopOption, stop := adk.WithCancel()
	run := &reviewRun{cancel: cancel, stop: stop}
	key := "daily/" + date
	app.reviewRuns.Store(key, run)
	app.reviewWG.Add(1)
	go app.runReview(ctx, run, db.Dao, targetForReview("daily"), key, capability.ReviewContext{Kind: "daily", Date: date}, "", 1, "", model, stopOption)
	<-started
	if app.stopReviewRuns(30*time.Millisecond) || ctx.Err() == nil {
		t.Fatal("shutdown must cancel the context and return on timeout while the model is running")
	}
	releaseModel()
	if !app.stopReviewRuns(5 * time.Second) {
		t.Fatal("review did not exit after the model returned")
	}
}

func TestReviewBindingStoredConnectionLive(t *testing.T) {
	configID, err := strconv.Atoi(os.Getenv("GUANLAN_SIDEBAR_STORED_CONFIG_ID"))
	date := os.Getenv("GUANLAN_REVIEW_LIVE_DATE")
	if configID <= 0 || err != nil || date == "" {
		t.Skip("set GUANLAN_SIDEBAR_STORED_CONFIG_ID, GUANLAN_REVIEW_LIVE_DATE and repository data environment to run")
	}
	root := os.Getenv("GO_STOCK_ROOT_DIR")
	if !filepath.IsAbs(root) || apppath.File("stock.db") != filepath.Join(root, "data", "stock.db") {
		t.Fatal("GO_STOCK_ROOT_DIR must select the desktop database explicitly")
	}
	path := url.URL{Path: filepath.ToSlash(apppath.File("stock.db"))}
	readOnly, err := gorm.Open(sqlite.New(sqlite.Config{DriverName: "sqlite", DSN: "file:" + path.EscapedPath() + "?mode=ro&_pragma=query_only(1)"}), &gorm.Config{Logger: gormlogger.Default.LogMode(gormlogger.Silent)})
	if err != nil {
		t.Fatalf("open read-only connection database: %v", err)
	}
	conn, err := readOnly.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	var cfg data.AIConfig
	if err := readOnly.First(&cfg, configID).Error; err != nil {
		t.Fatal("cannot read selected connection")
	}
	app, events := setupReviewBinding(t)
	sidebarConfigByID = func(id int) (data.AIConfig, bool) { return cfg, id == configID }
	for _, kind := range []string{"daily", "strategy"} {
		evidence, err := app.ReadReviewContext(kind, date)
		if err != nil {
			t.Fatalf("read %s evidence for %s: %v", kind, date, err)
		}
		if evidence.AsOf == nil {
			t.Logf("%s report date=%s has no eligible evidence", kind, date)
			continue
		}
		if _, err := app.GenerateReview(kind, date, configID, evidence.Digest); err != nil {
			t.Fatal(err)
		}
		terminal := waitReviewEvent(t, events, date, "Generated")
		if terminal.fields["status"] != "success" {
			t.Fatalf("%s generation failed: %s", kind, terminal.fields["errorMessage"])
		}
		var report models.ReportVersion
		if err := targetForReview(kind).row(db.Dao, date).Select("version", "content", "input_context", "input_digest").Take(&report).Error; err != nil ||
			report.InputDigest != evidence.Digest || report.Content == "" || report.InputContext == "" {
			t.Fatalf("%s reload failed: %v", kind, err)
		}
		if os.Getenv("GUANLAN_REVIEW_EVIDENCE_DIR") != "" {
			var record any
			if kind == "daily" {
				record = app.GetDailyReviewByDate(date)
			} else {
				record = app.GetMorningStrategyByDate(date)
			}
			exportReviewEvidence(t, "report", kind, date, map[string]any{"record": record, "context": evidence})
		}
		t.Logf("%s date=%s asOf=%s digest=%s version=%d contentBytes=%d", kind, date, *evidence.AsOf, evidence.Digest, report.Version, len(report.Content))
	}
}

func TestReviewContextArchiveLive(t *testing.T) {
	date := os.Getenv("GUANLAN_REVIEW_LIVE_DATE")
	if date == "" {
		t.Skip("set GUANLAN_REVIEW_LIVE_DATE and repository data environment")
	}
	app := &App{ctx: t.Context()}
	for _, kind := range []string{"daily", "strategy"} {
		evidence, err := app.ReadReviewContext(kind, date)
		if err != nil {
			t.Fatalf("read %s evidence for %s: %v", kind, date, err)
		}
		replay, err := app.ReadReviewContext(kind, date)
		if err != nil || replay.Digest != evidence.Digest {
			t.Fatalf("%s evidence changed on reload: %v", kind, err)
		}
		exportReviewEvidence(t, "context", kind, date, evidence)
		if evidence.AsOf == nil {
			t.Logf("%s report date=%s has no eligible evidence", kind, date)
			continue
		}
		if (kind == "daily" && evidence.EvidenceDate != date) || (kind == "strategy" && evidence.EvidenceDate >= date) {
			t.Fatalf("wrong %s evidence date: %s", kind, evidence.EvidenceDate)
		}
		for name, raw := range evidence.Packets {
			var state struct{ Status string }
			if err := json.Unmarshal(raw, &state); err != nil {
				t.Fatal(err)
			}
			t.Logf("%s report date=%s evidence asOf=%s packet=%s status=%s digest=%s", kind, date, *evidence.AsOf, name, state.Status, evidence.Digest)
		}
	}
}

func exportReviewEvidence(t *testing.T, category, kind, date string, value any) {
	t.Helper()
	dir := strings.TrimSpace(os.Getenv("GUANLAN_REVIEW_EVIDENCE_DIR"))
	if dir == "" {
		return
	}
	raw, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("%s-%s-%s.json", category, kind, date)
	if err := os.WriteFile(filepath.Join(dir, name), raw, 0600); err != nil {
		t.Fatal(err)
	}
}

package main

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/concepts"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/internal/product"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
	"github.com/tidwall/gjson"
)

// m4bNow 是 M4b 采集测试的此刻：交易日收盘后，异动、资金流都在可采窗口内，不随跑测试的钟点变化。
var m4bNow = time.Date(2026, 12, 7, 15, 3, 0, 0, market.TradingLocation)

// m4bSource 模拟东财主力合约、期指日报与财联社快讯缓存，并把生产时钟冻结在 m4bNow。
func m4bSource(t *testing.T, failCLS *bool) {
	t.Helper()
	t.Cleanup(resolve.FreezeSystemNow(m4bNow))
	restore := market.UseSourceGetter(func(_ context.Context, endpoint, _ string) ([]byte, error) {
		switch {
		case strings.Contains(endpoint, "RPT_FUTU_POSITIONCODE"):
			for _, v := range []string{"IF", "IH", "IC", "IM"} {
				if strings.Contains(endpoint, "%22"+v+"%22") {
					return []byte(`{"success":true,"result":{"data":[{"SECURITY_CODE":"` + v + `2612"}]}}`), nil
				}
			}
		case strings.Contains(endpoint, "RPT_FUTU_NET_POSITION"):
			return []byte(`{"success":true,"result":{"data":[` +
				`{"TRADE_DATE":"2026-12-04 00:00:00","SETTLE_PRICE":3900,"TOTAL_LONG_POSITION":100,"TOTAL_SHORT_POSITION":120,"NET_POSITION":-20,"CLOSE_PRICE":3910,"BASIS":10},` +
				`{"TRADE_DATE":"2026-12-03 00:00:00","SETTLE_PRICE":3890,"TOTAL_LONG_POSITION":100,"TOTAL_SHORT_POSITION":110,"NET_POSITION":-10,"CLOSE_PRICE":3900,"BASIS":10}]}}`), nil
		case strings.Contains(endpoint, "push2ex.eastmoney.com"):
			return []byte(`{"data":{"tc":1,"allstock":[{"tm":145039,"c":"600691","m":1,"n":"潞化科技","t":4,"i":"2.44,22890,0,0.0991"}]}}`), nil
		case strings.Contains(endpoint, "getbkzj"):
			at := m4bNow.Format(time.DateTime)
			return []byte(`{"rc":0,"data":{"total":1,"diff":[{"f12":"BK0001","f13":90,"f14":"电子","f3":150,"f62":-1200,"f124":"` + at + `"}]}}`), nil
		case strings.Contains(endpoint, "cls.cn"):
			if *failCLS {
				return nil, errors.New("cls down")
			}
			return []byte(`{"errno":0,"data":{"roll_data":[` +
				`{"id":2551002,"ctime":1796444400,"title":"新","content":"第二条"},{"id":2551001,"ctime":1796441000,"title":"旧","content":"第一条"}]}}`), nil
		}
		return nil, fmt.Errorf("unexpected %s", endpoint)
	}, m4bNewsTransport(failCLS))
	t.Cleanup(restore)
}

// m4bNewsTransport 模拟新浪 7x24 与 TradingView：两条新浪、一条外媒（正文另取）。
func m4bNewsTransport(fail *bool) http.RoundTripper {
	return policyRoundTrip(func(req *http.Request) (*http.Response, error) {
		if *fail {
			return nil, errors.New("news down")
		}
		body := ""
		switch req.URL.Host {
		case "zhibo.sina.com.cn":
			body = `try{callback({"result":{"status":{"code":0},"data":{"feed":{"list":[` +
				`{"id":901,"rich_text":"【新】第二条","create_time":"2026-12-05 12:21:00"},` +
				`{"id":900,"rich_text":"第一条","create_time":"2026-12-05 12:19:00","tag":[{"name":"焦点"}]}]}}}});}catch(e){};`
		case "news-mediator.tradingview.com":
			body = `{"items":[{"id":"tag:1","title":"外媒标题","published":1796444400}]}`
		case "news-headlines.tradingview.com":
			body = `{"shortDescription":"外媒摘要"}`
		default:
			return nil, fmt.Errorf("unexpected %s", req.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}, Request: req}, nil
	})
}

func weekdayCalendar(t *testing.T) {
	t.Helper()
	old := market.TradingDayLookup
	t.Cleanup(func() { market.TradingDayLookup = old; market.ClearCalendarFailure() })
	market.ClearCalendarFailure()
	market.TradingDayLookup = func(day time.Time) (bool, string, error) {
		return day.Weekday() != time.Saturday && day.Weekday() != time.Sunday, "", nil
	}
}

func m4bRun(t *testing.T, wantErr bool, args ...string) gjson.Result {
	t.Helper()
	var stdout, stderr bytes.Buffer
	err := run(t.Context(), args, &stdout, &stderr)
	if (err != nil) != wantErr {
		t.Fatalf("%v: err=%v stderr=%s stdout=%s", args, err, stderr.String(), stdout.String())
	}
	return gjson.Parse(stdout.String())
}

func TestM4bCollectJobsExportAndRestore(t *testing.T) {
	failCLS := false
	m4bSource(t, &failCLS)
	weekdayCalendar(t)
	dir := t.TempDir()

	got := m4bRun(t, false, "--data-dir", dir, "data", "collect", "--domain", "anomaly,futures,telegraph")
	runs := got.Get("data.current_state.runs")
	if got.Get("status").String() != "ok" || len(runs.Array()) != 3 ||
		runs.Get("0.outcome.rows").Int() != 1 || !strings.HasSuffix(runs.Get("0.outcome.watermark").String(), " 14:50:39") ||
		runs.Get("1.outcome.rows").Int() != 8 || runs.Get("1.outcome.watermark").String() != "2026-12-04" ||
		runs.Get("2.outcome.rows").Int() != 5 || runs.Get("2.outcome.watermark").String() != "2026-12-05 12:20:00" {
		t.Fatalf("one-shot collect: %s", got.Raw)
	}

	jobs := m4bRun(t, false, "--data-dir", dir, "data", "jobs")
	if jobs.Get("status").String() != "ok" || jobs.Get("data.current_state.jobs.#(domain==futures).watermark").String() != "2026-12-04" ||
		jobs.Get("data.current_state.jobs.#(domain==telegraph).state").String() != "idle" {
		t.Fatalf("jobs: %s", jobs.Raw)
	}

	// 失败计次、取消后跳过、恢复后续采。
	failCLS = true
	failed := m4bRun(t, true, "--data-dir", dir, "data", "collect", "--domain", "telegraph")
	if failed.Get("status").String() != "unavailable" || !strings.Contains(failed.Get("errors.telegraph").String(), "cls down") {
		t.Fatalf("failed collect: %s", failed.Raw)
	}
	if job := m4bRun(t, false, "--data-dir", dir, "data", "jobs"); job.Get("status").String() != "partial" ||
		job.Get("data.current_state.jobs.#(domain==telegraph).attempts").Int() != 1 {
		t.Fatalf("failure not recorded: %s", job.Raw)
	}
	m4bRun(t, false, "--data-dir", dir, "data", "jobs", "cancel", "telegraph")
	skipped := m4bRun(t, true, "--data-dir", dir, "data", "collect", "--domain", "telegraph")
	if !strings.Contains(skipped.Get("errors.telegraph").String(), "data jobs resume") {
		t.Fatalf("cancelled domain must be skipped: %s", skipped.Raw)
	}
	failCLS = false
	m4bRun(t, false, "--data-dir", dir, "data", "jobs", "resume", "telegraph")
	if again := m4bRun(t, false, "--data-dir", dir, "data", "collect", "--domain", "telegraph"); again.Get("status").String() != "ok" {
		t.Fatalf("resumed collect: %s", again.Raw)
	}

	export := filepath.Join(t.TempDir(), "portable")
	exported := m4bRun(t, false, "--data-dir", dir, "data", "export", "--to", export, "--start", "2026-12-04")
	if exported.Get("data.current_state.tables.futures_position_daily.rows_seen").Int() != 4 ||
		exported.Get("data.current_state.tables.telegraph_list.rows_seen").Int() != 5 ||
		exported.Get("data.current_state.tables.stock_change_history.rows_seen").Int() != 1 {
		t.Fatalf("export: %s", exported.Raw)
	}
	restoreDir := t.TempDir()
	restored := m4bRun(t, false, "--data-dir", restoreDir, "data", "import", "--from-stock-db", filepath.Join(export, "archive.db"))
	if restored.Get("data.current_state.tables.futures_position_daily.rows_written").Int() != 4 {
		t.Fatalf("restore: %s", restored.Raw)
	}
	offline := m4bRun(t, false, "--offline", "--data-dir", restoreDir, "history", "futures", "--contract", "IF2612",
		"--start-date", "2026-12-01", "--end-date", "2026-12-04")
	if offline.Get("data.current_state.rows").Int() != 1 || offline.Get("data.process.0.net_position").Int() != -20 {
		t.Fatalf("restored archive must read back offline: %s", offline.Raw)
	}

	for _, args := range [][]string{
		{"--offline", "data", "collect"}, {"--no-store", "data", "collect"}, {"data", "collect", "--domain", "nope"},
		{"data", "collect", "--follow", "--format", "md"}, {"data", "jobs", "cancel"}, {"data", "export"},
		{"data", "export", "--to", export, "--start", "2026-12-05", "--end", "2026-12-04"},
	} {
		var stdout, stderr bytes.Buffer
		if err := run(t.Context(), append([]string{"--data-dir", dir}, args...), &stdout, &stderr); exitCodeFor(err) != exitUsage {
			t.Errorf("%v must be a usage error, got %v", args, err)
		}
	}
}

func TestM4bFuturesCollectSchedule(t *testing.T) {
	weekdayCalendar(t)
	at := func(day, hm string) time.Time {
		t, err := time.ParseInLocation("2006-01-02 15:04", day+" "+hm, market.TradingLocation)
		if err != nil {
			panic(err)
		}
		return t
	}
	for _, c := range []struct {
		now, watermark, want string
	}{
		{"2026-12-07 09:00", "2026-12-04", "2026-12-07 16:30"}, // 周一盘前：等今天的发布窗口
		{"2026-12-07 17:00", "2026-12-04", "2026-12-07 17:30"}, // 窗口内未覆盖今天：30 分钟后重试
		{"2026-12-07 19:00", "2026-12-07", "2026-12-08 16:30"}, // 今天已覆盖：下一个交易日
		{"2026-12-07 22:50", "2026-12-04", "2026-12-08 16:30"}, // 窗口已过：明天再取，回取会补上今天
		{"2026-12-11 23:00", "2026-12-11", "2026-12-14 16:30"}, // 周五之后跳过周末
	} {
		now := at(c.now[:10], c.now[11:])
		if got := nextFuturesCollect(now, c.watermark, true).Format("2006-01-02 15:04"); got != c.want {
			t.Errorf("%s watermark %s: next %s, want %s", c.now, c.watermark, got, c.want)
		}
	}
}

func TestM4bTelegraphCollectReportsRollGap(t *testing.T) {
	failCLS := false
	m4bSource(t, &failCLS)
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "archive.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE telegraph_list (id INTEGER PRIMARY KEY, time TEXT, data_time TEXT, title TEXT, content TEXT,
		is_red INTEGER, url TEXT, source TEXT, source_id TEXT, deleted_at TEXT, body_status TEXT, UNIQUE(source, source_id))`); err != nil {
		t.Fatal(err)
	}
	for watermark, gap := range map[string]bool{"": false, "2026-12-05 11:30:00": false, "2026-12-05 11:00:00": true} {
		out, err := collectTelegraph(t.Context(), db, time.Time{}, watermark)
		if err != nil || out.Rows != 5 || (len(out.Gaps) == 1) != gap {
			t.Errorf("watermark %q: %+v %v", watermark, out, err)
		}
	}
	var body, status string
	if err := db.QueryRow(`SELECT content, body_status FROM telegraph_list WHERE source = '外媒' AND source_id = 'tag:1'`).Scan(&body, &status); err != nil ||
		body != "外媒摘要" || status != "complete" {
		t.Fatalf("TradingView body: %q %q %v", body, status, err)
	}
	// 新浪本批与已留存的同源快讯不重合：记漏采。
	if _, err := db.Exec(`DELETE FROM telegraph_list WHERE source = '新浪财经'; INSERT INTO telegraph_list (source, source_id, time) VALUES ('新浪财经', '1', '2026-12-04 09:00:00')`); err != nil {
		t.Fatal(err)
	}
	out, err := collectTelegraph(t.Context(), db, time.Time{}, "")
	if err != nil || len(out.Gaps) != 1 || !strings.HasPrefix(out.Gaps[0], "新浪财经：本批最早 2026-12-05 12:19:00") {
		t.Fatalf("sina gap: %+v %v", out, err)
	}
}

func TestM4bFundFlowCollectSchedule(t *testing.T) {
	weekdayCalendar(t)
	for _, c := range []struct{ now, watermark, want string }{
		{"2026-12-07 14:00", "2026-12-04", "2026-12-07 15:10"},
		{"2026-12-07 15:10", "2026-12-04", "2026-12-07 15:40"},
		{"2026-12-07 15:11", "2026-12-07", "2026-12-08 15:10"},
		{"2026-12-07 19:50", "2026-12-04", "2026-12-07 20:00"},
	} {
		at, _ := time.ParseInLocation("2006-01-02 15:04", c.now, market.TradingLocation)
		if got := nextFundFlowCollect(at, c.watermark, true).Format("2006-01-02 15:04"); got != c.want {
			t.Errorf("%s watermark %s: next %s, want %s", c.now, c.watermark, got, c.want)
		}
	}
}

func TestM4bAnomalyCollectSchedule(t *testing.T) {
	weekdayCalendar(t)
	for now, want := range map[string]string{
		"2026-12-07 08:00": "2026-12-07 09:15", // 盘前：等集合竞价
		"2026-12-07 10:00": "2026-12-07 10:01", // 盘中：每分钟
		"2026-12-07 15:04": "2026-12-07 15:05", // 收盘后 5 分钟内仍留存
		"2026-12-07 15:06": "2026-12-08 09:15", // 之后排到下一个交易日
		"2026-12-12 10:00": "2026-12-14 09:15", // 周末跳过
	} {
		at, _ := time.ParseInLocation("2006-01-02 15:04", now, market.TradingLocation)
		if got := nextAnomalyCollect(at, "", true).Format("2006-01-02 15:04"); got != want {
			t.Errorf("%s: next %s, want %s", now, got, want)
		}
	}
}

// 默认板块资金数据集用系统时钟：按今天是否交易日、是否已收盘断言。
func TestM4bFundFlowCollectWritesDailyRows(t *testing.T) {
	failCLS := false
	m4bSource(t, &failCLS)
	weekdayCalendar(t)
	dir := t.TempDir()
	now := m4bNow
	got := m4bRun(t, false, "--data-dir", dir, "data", "collect", "--domain", "fundflow")
	run := got.Get("data.current_state.runs.0")
	if run.Get("outcome.rows").Int() != 2 || run.Get("outcome.watermark").String() != now.Format(time.DateOnly) {
		t.Fatalf("industry and concept rows, final only after the close: %s", got.Raw)
	}
	day := now.Format(time.DateOnly)
	read := m4bRun(t, false, "--offline", "--data-dir", dir, "history", "fund-flow", "--kind", "industry", "--code", "BK0001",
		"--from", day, "--to", day)
	if read.Get("data.process.0.net_inflow").Int() != -1200 {
		t.Fatalf("collected daily value must read back offline: %s", read.Raw)
	}
}

func TestM4bCompareLegacyWatermarks(t *testing.T) {
	failCLS := false
	m4bSource(t, &failCLS)
	dir := t.TempDir()
	legacyPath := filepath.Join(t.TempDir(), "stock.db")
	legacy, err := sql.Open("sqlite", legacyPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := legacy.Exec(`CREATE TABLE futures_position_daily (contract TEXT, trade_date TEXT);
		INSERT INTO futures_position_daily VALUES ('IF2612','2026-11-02'), ('IF2612','2026-12-04')`); err != nil {
		t.Fatal(err)
	}
	legacy.Close()

	m4bRun(t, true, "--data-dir", dir, "data", "compare")
	if missing := m4bRun(t, true, "--data-dir", dir, "data", "compare", "--from-stock-db", legacyPath); missing.Get("status").String() != "unavailable" ||
		!strings.Contains(missing.Get("errors.compare").String(), "独立归档不存在") {
		t.Fatalf("compare without an archive: %s", missing.Raw)
	}

	m4bRun(t, false, "--data-dir", dir, "data", "collect", "--domain", "futures")
	got := m4bRun(t, false, "--data-dir", dir, "data", "compare", "--from-stock-db", legacyPath, "--days", "5")
	f := got.Get("data.current_state.futures_position_daily")
	if got.Get("status").String() != "partial" || f.Get("legacy_start").String() != "2026-11-02" || f.Get("archive_end").String() != "2026-12-04" ||
		f.Get("legacy_only_dates").Raw != `["2026-11-02"]` || f.Get("days.#(date==2026-12-04).legacy_rows").Int() != 1 ||
		!strings.Contains(got.Get("data.gaps").Raw, "futures_position_daily：1 天只有旧库有数据，最近 2026-11-02") ||
		!strings.Contains(got.Get("data.gaps").Raw, "policy_news：legacy 没有该表") {
		t.Fatalf("compare: %s", got.Raw)
	}
}

type policyRoundTrip func(*http.Request) (*http.Response, error)

func (f policyRoundTrip) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestM4bPolicyCollectSchedule(t *testing.T) {
	at := func(s string) time.Time {
		v, err := time.ParseInLocation("2006-01-02 15:04", s, market.TradingLocation)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	if got := nextPolicyCollect(at("2026-12-07 09:00"), "2026-12-07 08:20", true).Format("2006-01-02 15:04"); got != "2026-12-07 18:20" {
		t.Fatalf("after 08:20 slot = %s, want 2026-12-07 18:20", got)
	}
	if got := nextPolicyCollect(at("2026-12-07 19:00"), "2026-12-07 18:20", true).Format("2006-01-02 15:04"); got != "2026-12-08 08:20" {
		t.Fatalf("after 18:20 slot = %s, want 2026-12-08 08:20", got)
	}
	if got := nextPolicyCollect(at("2026-12-07 09:00"), "", false).Format("2006-01-02 15:04"); got != "2026-12-07 09:30" {
		t.Fatalf("failed policy collect must retry in 30m: %s", got)
	}
}

func TestM4bPolicyCollectWritesAndReadsOffline(t *testing.T) {
	market.ClearGovDepartmentsCache()
	t.Cleanup(market.ClearGovDepartmentsCache)
	restore := market.UseSourceTransport(policyRoundTrip(func(req *http.Request) (*http.Response, error) {
		u := req.URL.String()
		resp := func(ct, body string) *http.Response {
			return &http.Response{
				StatusCode: 200,
				Header:     http.Header{"Content-Type": []string{ct}},
				Body:       io.NopCloser(strings.NewReader(body)),
			}
		}
		switch {
		case strings.Contains(u, "content_5748953.htm"):
			return resp("text/html; charset=utf-8", `<html><body>
				<a href="https://www.mof.gov.cn/">财政部</a>
				<a href="https://www.nea.gov.cn/">国家能源局</a>
			</body></html>`), nil
		case strings.Contains(u, "mof.gov.cn"):
			return resp("text/html; charset=utf-8", `<html><body><ul>
				<li><a href="/zhengwuxinxi/caizhengxinwen/202612/t20261206_1.htm">财政部关于强化制造业税收支持的实施意见</a><span>2026-12-06</span></li>
			</ul></body></html>`), nil
		case strings.Contains(u, "nea.gov.cn"):
			return resp("application/json", `{"datasource":[
				{"title":"国家能源局关于加快电网数字化升级的指导意见","publishUrl":"../20261207/a/c.html","publishTime":"2026-12-07 10:00:00"}
			]}`), nil
		default:
			return nil, fmt.Errorf("unexpected policy URL: %s", u)
		}
	}))
	t.Cleanup(restore)

	dir := t.TempDir()
	got := m4bRun(t, false, "--data-dir", dir, "data", "collect", "--domain", "policy")
	run := got.Get("data.current_state.runs.0")
	if got.Get("status").String() != "ok" || run.Get("domain").String() != "policy" ||
		run.Get("outcome.rows").Int() != 2 || run.Get("outcome.detail.departments").Int() != 2 ||
		run.Get("outcome.detail.empty").Int() != 0 {
		t.Fatalf("first policy collect: %s", got.Raw)
	}
	// Repeat collect must be idempotent (0 newly saved rows).
	got2 := m4bRun(t, false, "--data-dir", dir, "data", "collect", "--domain", "policy")
	if got2.Get("status").String() != "ok" || got2.Get("data.current_state.runs.0.outcome.rows").Int() != 0 {
		t.Fatalf("second policy collect should save 0 duplicates: %s", got2.Raw)
	}
	read := m4bRun(t, false, "--offline", "--data-dir", dir, "news", "policy", "--from", "2026-12-01", "--to", "2026-12-07")
	if read.Get("status").String() != "ok" || read.Get("data.current_state.total_matches").Int() != 2 {
		t.Fatalf("offline policy_news_archive readback: %s", read.Raw)
	}
}

func TestConceptsCollectScheduleAndFinalize(t *testing.T) {
	weekdayCalendar(t)
	for _, c := range []struct{ now, watermark, want string }{
		{"2026-12-07 14:00", "2026-12-04", "2026-12-07 15:30"},
		{"2026-12-07 15:30", "2026-12-04", "2026-12-07 16:00"},
		{"2026-12-07 15:31", "2026-12-07", "2026-12-08 15:30"},
		{"2026-12-04 23:00", "2026-12-03", "2026-12-07 15:30"},
	} {
		at, _ := time.ParseInLocation("2006-01-02 15:04", c.now, market.TradingLocation)
		if got := nextConceptsCollect(at, c.watermark, true).Format("2006-01-02 15:04"); got != c.want {
			t.Errorf("%s watermark %s: next %s, want %s", c.now, c.watermark, got, c.want)
		}
	}

	defer sources.Use(resolve.NewMemStore())()
	rows := make([]string, 3200)
	for i := range rows {
		rows[i] = fmt.Sprintf(`{"SECURITY_CODE":"%06d","BOARD_NAME":"概念%d","NEW_BOARD_CODE":"BK%04d"}`, 600000+i, i%40, i%40)
	}
	page := []byte(fmt.Sprintf(`{"success":true,"result":{"pages":1,"count":%d,"data":[%s]}}`, len(rows), strings.Join(rows, ",")))
	collect := func(at string) product.CollectOutcome {
		t.Helper()
		now, _ := time.ParseInLocation("2006-01-02 15:04", at, market.TradingLocation)
		clk := testkit.ResolveClock(testkit.At(at), testkit.Calendar{})
		defer concepts.Use(concepts.NewResolver(clk, func(context.Context, string, string) ([]byte, error) { return page, nil }, 0))()
		out, err := collectConcepts(t.Context(), nil, now, "")
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	// 盘中只是当日快照，不算定稿；收盘定稿后才推进水位，盘面全景随后能读到它。
	if out := collect("2026-12-07 14:00"); out.Watermark != "" || len(out.Gaps) != 1 {
		t.Fatalf("intraday: %+v", out)
	}
	if out := collect("2026-12-07 15:40"); out.Watermark != "2026-12-07" || out.Rows != 3200 || len(out.Gaps) != 0 {
		t.Fatalf("settled: %+v", out)
	}
}

package main

import (
	"bytes"
	"encoding/json"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/tidwall/gjson"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMarketReviewCLI(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GO_STOCK_ROOT_DIR", dir)
	path := filepath.Join(dir, "stock.db")
	dao, err := gorm.Open(sqlite.New(sqlite.Config{DriverName: "sqlite", DSN: path}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	db, _ := dao.DB()
	defer db.Close()
	cache := resolve.RawCache{Store: resolve.NewGormStore(func() *gorm.DB { return dao })}
	dates := []string{"2026-11-26", "2026-11-27", "2026-11-30", "2026-12-01"}
	for i, day := range dates {
		c := []float64{10, 9, 11, 99}[i]
		prev := []float64{10, 10, 9, 11}[i]
		rows := []market.TDXDailyRow{{Date: day, Market: "sz", Code: "000001", Open: 10, High: max(c, 11), Low: min(c, 9), Close: c, PrevClose: prev, Volume: 100, AmountYuan: 1000}}
		if i != 1 {
			rows = append(rows, market.TDXDailyRow{Date: day, Market: "sh", Code: "600519", Open: 12, High: 12, Low: 12, Close: 12, PrevClose: 12, Volume: 100, AmountYuan: 1200})
		}
		raw, _ := json.Marshal(rows)
		if err := cache.Keep(t.Context(), "tdx.day", day, "rows", raw); err != nil {
			t.Fatal(err)
		}
	}
	useFixtureArchive(t, path)
	call := func(bad bool, args ...string) gjson.Result {
		var out, stderr bytes.Buffer
		err := run(t.Context(), append([]string{"review", "market", "--offline", "--days", "3"}, args...), &out, &stderr)
		if (err != nil) != bad {
			t.Fatalf("%v: %v %s %s", args, err, stderr.String(), out.String())
		}
		return gjson.Parse(out.String())
	}
	rows := "data.current_state.rows"
	q := call(false, "--date", dates[2], "--sql", "select count(*) n,max(c) mx,median(c) med,quantile(c,0.25) q from daily")
	if q.Get(rows+".0.n").Int() != 5 || q.Get(rows+".0.mx").Int() != 12 || q.Get(rows+".0.med").Int() != 11 || q.Get(rows+".0.q").Int() != 10 {
		t.Fatal(q)
	}
	file := filepath.Join(dir, "plan.json")
	args := []string{"--date", dates[0], "--anchor", dates[0], "--pick", "select code,c as level from latest where c=10", "--save", file, "--thesis", "收复", "--due", dates[2], "--expect", "select min(c>level) from track where t=0"}
	call(false, args...)
	call(true, args...)
	q = call(false, "--date", dates[2], "--load", file, "--view", "track")
	if q.Get("data.evidence.outcome").String() != "hit" || q.Get(rows+".2.recovered").Int() != 1 || q.Get(rows+".1.lost").Int() != 1 {
		t.Fatal(q)
	}
	q = call(false, "--date", dates[1], "--load", file)
	if q.Get("data.evidence.outcome").String() != "pending" {
		t.Fatal(q)
	}
	q = call(false, "--date", dates[2], "--anchor", dates[0], "--view", "reactions", "--codes", "sz000001")
	if q.Get(rows+".0.recovery").String() != dates[2] || q.Get(rows+".0.drawdown_pct").Float() != -10 {
		t.Fatal(q)
	}
	q = call(false, "--date", dates[2], "--anchor", dates[0], "--view", "track", "--codes", "sh600519")
	if q.Get(rows+".1.missing").Int() != 1 || q.Get(rows+".2.recovered").Int() != 0 {
		t.Fatal(q)
	}
	for _, sql := range []string{"select * from resolve_records", "select 1; select 2", "delete from daily", "select 1 a,2 a"} {
		call(true, "--date", dates[2], "--sql", sql)
	}
	auto := filepath.Join(dir, "auto.json")
	q = call(false, "--date", dates[2], "--view", "track", "--pick", "select code,c-1 level from latest where c=11", "--save", auto)
	if q.Get("data.process.frozen_anchor").String() != dates[2] || q.Get("data.process.member_preview.0.level").Float() != 10 || q.Get("params.level").String() != "pick.level" {
		t.Fatal(q)
	}
	raw, _ := os.ReadFile(auto)
	if err := os.WriteFile(auto, bytes.ReplaceAll(raw, []byte("sz000001"), []byte("sz000002")), 0600); err != nil {
		t.Fatal(err)
	}
	call(true, "--date", dates[3], "--load", auto)
	late := filepath.Join(dir, "late.json")
	call(false, "--date", dates[0], "--pick", "select code from latest where c<=10", "--save", late, "--due", dates[2], "--expect", "select max(c)=11 result,max(c) seen from track where t=0")
	q = call(false, "--date", dates[3], "--load", late)
	if q.Get("data.evidence.proof.seen").Float() != 11 || q.Get("data.evidence.membership_change.exited").Int() != 1 {
		t.Fatal(q)
	}
	var md bytes.Buffer
	if err := run(t.Context(), []string{"review", "market", "--date", dates[3], "--load", late, "--format", "md"}, &md, &md); err != nil || !strings.Contains(md.String(), "只核对") || !strings.Contains(md.String(), "seen") || !strings.Contains(md.String(), dates[2]) {
		t.Fatal(err, md.String())
	}
	missing := filepath.Join(dir, "missing.json")
	call(false, "--date", dates[0], "--pick", "select code from latest", "--save", missing, "--due", dates[1], "--expect", "select count(c)>0 result from track where t=0")
	q = call(false, "--date", dates[1], "--load", missing)
	if q.Get("data.evidence.outcome").String() != "unknown" || q.Get("data.evidence.membership_change.unavailable").Int() != 1 {
		t.Fatal(q)
	}
	q = call(false, "--date", dates[2], "--code", "sz000001", "--view", "compare", "--control", "venue", "--min-cell", "1")
	if !q.Get(rows+".0.raw_diff").Exists() || q.Get(rows+".0.adjusted_diff").Raw != "null" {
		t.Fatal(q)
	}
	call(true, "--date", dates[2], "--metric", "above")
	ref := filepath.Join(dir, "ref.json")
	call(false, "--date", dates[0], "--days", "1", "--pick", "select code from daily group by code having count(*)=1", "--reference", "昨日延续，代理", "--stance", "opposed", "--save", ref, "--due", dates[1], "--expect", "select null result")
	q = call(false, "--date", dates[3], "--load", ref)
	if q.Get("data.evidence.membership_change.retained").Int() != 2 || q.Get("data.evidence.relative_result").Exists() {
		t.Fatal(q)
	}
	call(true, "--date", dates[0], "--stance", "opposed")
	q = call(false, "--date", dates[2], "--anchor", dates[0], "--codes", "sz000001,sh600519", "--view", "relative")
	if q.Get(rows+".0.breaches").Int() != 2 || q.Get(rows+".0.day_rank").Int() != 1 || q.Get(rows+".1.transition").String() != "uncomparable" {
		t.Fatal(q)
	}
	groups := filepath.Join(dir, "groups.json")
	call(false, "--date", dates[0], "--pick", "select code,board cohort from latest", "--save", groups, "--reference", "测试对照", "--stance", "aligned", "--due", dates[1], "--expect", "select 1 result")
	q = call(false, "--date", dates[2], "--load", groups, "--view", "groups")
	if len(q.Get(rows).Array()) != 6 || q.Get(rows+".0.cohort").String() == "" {
		t.Fatal(q)
	}
	q = call(false, "--date", dates[2], "--load", groups, "--sql", "select code,status,open_to_open_pct,prior_gap_pct,round(first_body_pct,2) body,round(exit_gap_pct,2) gap from decisions where t=-2 order by code")
	if q.Get(rows+".1.body").Float() != -10 || q.Get(rows+".1.gap").Float() != 11.11 || q.Get(rows+".1.prior_gap_pct").Raw != "0" {
		t.Fatal(q)
	}
	if q.Get(rows+".0.status").String() != "missing" || q.Get(rows+".1.status").String() != "observed" || q.Get(rows+".1.open_to_open_pct").Raw != "0" {
		t.Fatal(q)
	}
	q = call(false, "--date", dates[1], "--load", groups, "--view", "decisions")
	if q.Get(rows+".0.status").String() != "pending" || q.Get(rows+".0.open_to_open_pct").Raw != "null" {
		t.Fatal(q)
	}
	// 新分域命令语义退出码：unavailable 仍在 stdout 输出 C06 包，同时返回非零错误。
	q = call(true, "--date", "2026-11-28")
	if !strings.Contains(q.Get("status").String(), "unavailable") {
		t.Fatal(q)
	}
	t.Chdir(dir)
	q = call(false, "--date", dates[0], "--code", "sz000001", "--save", "-", "--thesis", "签发日原判", "--due", dates[2], "--expect", "select min(c>level) result from track where t=0")
	record := q.Get("data.process.record")
	if record.Get("thesis").String() != "签发日原判" || record.Get("digest").String() != q.Get("data.process.record_digest").String() {
		t.Fatal("missing portable record")
	}
	if _, err := os.Stat("-"); !os.IsNotExist(err) {
		t.Fatal("stdout mode must not create a file")
	}
	for name, raw := range map[string]string{"packet.json": q.Raw, "record.json": record.Raw} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		got := call(false, "--date", dates[2], "--load", path)
		if got.Get("data.evidence.outcome").String() != "hit" || got.Get("data.process.record_digest").String() != record.Get("digest").String() {
			t.Fatal(got)
		}
	}
	call(true, "--date", "2026-11-28", "--save", "-")
	call(true, "--date", dates[2], "--load", "-", "--sql-file", "-")

	// 批 2：不选人的原判是市场层判断，不冻结成员，到期在全市场日线上结算。
	mkt := filepath.Join(dir, "market.json")
	q = call(false, "--date", dates[0], "--save", mkt, "--layer", "market", "--due", dates[2], "--expect", "select count(*)=2 result,count(*) n from latest")
	if q.Get("data.process.scope").String() != "market" || q.Get("data.process.member_count").Int() != 0 ||
		q.Get("data.process.scope_mode").String() != "daily_market" || q.Get("data.process.evidence_meta.anchor_rows").Int() != 2 {
		t.Fatal(q)
	}
	q = call(false, "--date", dates[2], "--load", mkt)
	if q.Get("data.evidence.outcome").String() != "hit" || q.Get("data.evidence.layer").String() != "market" || len(q.Get(rows).Array()) == 0 {
		t.Fatal(q)
	}
	parent := q.Get("data.process.record_digest").String()
	child := filepath.Join(dir, "child.json")
	q = call(false, "--date", dates[1], "--code", "sz000001", "--save", child, "--layer", "trade", "--parent", parent, "--revision", "revise")
	if q.Get("data.evidence.parent_digest").String() != parent || q.Get("data.evidence.revision").String() != "revise" {
		t.Fatal(q)
	}
	call(true, "--date", dates[1], "--code", "sz000001", "--save", filepath.Join(dir, "orphan.json"), "--revision", "keep")
	call(true, "--date", dates[1], "--layer", "market")
	call(true, "--date", dates[1], "--layer", "strategy", "--save", "-")
	// 逐日过程：本夹具没有四池归档，四池列为空并写明缺口，不报错。
	q = call(false, "--date", dates[2], "--view", "regime")
	if len(q.Get(rows).Array()) != 3 || !strings.Contains(q.Get("data.gaps").Raw, "四池缺档") || q.Get(rows+".2.zt").Raw != "null" {
		t.Fatal(q)
	}
	// 盘面全景：逐日看全市场，不接受名单；obs 也能被自由 SQL 直接查（drill 走这条路）。
	q = call(false, "--date", dates[2], "--view", "panorama")
	if len(q.Get(rows).Array()) != 7 || !q.Get("data.current_state.quality").Exists() || !strings.Contains(q.Get("data.gaps").Raw, "截止日无观测") {
		t.Fatal(q)
	}
	call(true, "--date", dates[2], "--view", "panorama", "--code", "sz000001")
	q = call(false, "--date", dates[2], "--sql", "select relation,count(*) n from obs where t=0 group by relation")
	if len(q.Get(rows).Array()) == 0 {
		t.Fatal(q)
	}
	q = call(false, "--date", dates[2], "--view", "feedback")
	if !q.Get("data.evidence.rolling.last5").Exists() {
		t.Fatal(q)
	}
	// 批 2 P0：--save 不得把窗口首日固定悄悄改成截止日固定；显式后两种都可保存。
	call(true, "--date", dates[2], "--code", "sz000001", "--view", "track", "--save", "-")
	q = call(false, "--date", dates[2], "--code", "sz000001", "--view", "track", "--scope-mode", "fixed_forward", "--save", "-")
	if q.Get("data.process.scope_mode").String() != "fixed_forward" || q.Get("data.process.record.anchor").String() != dates[0] {
		t.Fatal(q)
	}
	q = call(false, "--date", dates[2], "--code", "sz000001", "--view", "track")
	if q.Get("data.process.scope_mode").String() != "fixed_forward" || q.Get("params.anchor").String() != dates[0] {
		t.Fatal(q)
	}
	call(true, "--date", dates[2], "--view", "track", "--scope-mode", "daily_market")
	// 批 2 P1：默认按 24KB 完整行预算；--detail full 或 --limit 0 取全量。
	big := "with recursive r(x) as (select 1 union all select x+1 from r where x<2000) select x,'填充文字填充文字' pad from r"
	q = call(false, "--date", dates[2], "--limit", "2000", "--sql", big)
	if !q.Get("truncated").Bool() || q.Get("returned_rows").Int() >= 2000 || len(q.Raw) > 24000 {
		t.Fatal(q.Get("truncated"), q.Get("returned_rows"), len(q.Raw))
	}
	for _, args := range [][]string{{"--limit", "2000", "--detail", "full"}, {"--limit", "0"}} {
		q = call(false, append([]string{"--date", dates[2], "--sql", big}, args...)...)
		if len(q.Get(rows).Array()) != 2000 {
			t.Fatal(args, len(q.Get(rows).Array()))
		}
	}
}

package capability

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
)

func reviewTestDB(t *testing.T) (*sql.Conn, context.Context) {
	t.Helper()
	ctx := t.Context()
	db, closeDB, err := openReviewDB(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeDB)
	return db, ctx
}

func reviewOne(t *testing.T, ctx context.Context, db *sql.Conn, q string) map[string]any {
	t.Helper()
	rows, _, err := reviewRead(ctx, db, q, 0)
	if err != nil {
		t.Fatalf("%v\n%s", err, q)
	}
	if len(rows) == 0 {
		t.Fatalf("no rows: %s", q)
	}
	return rows[0]
}

// P0：除权当日前一日最高/最低/均价置空，均线跨基准置空，固定参考价跨基准不可比。
func TestReviewBaseChangeIsNotComparable(t *testing.T) {
	db, ctx := reviewTestDB(t)
	d1 := reviewDay{"sz000001": {Date: "2026-01-01", Open: 20, High: 21, Low: 19, Close: 20, PrevClose: 20, Volume: 100, AmountYuan: 2000}}
	d2 := reviewDay{"sz000001": {Date: "2026-01-02", Open: 10, High: 10.5, Low: 9.8, Close: 10.2, PrevClose: 10, Volume: 100, AmountYuan: 1000}}
	if err := appendReviewDay(ctx, db, "2026-01-01", 1, []reviewDay{d1}, nil); err != nil {
		t.Fatal(err)
	}
	if err := appendReviewDay(ctx, db, "2026-01-02", 2, []reviewDay{d1, d2}, nil); err != nil {
		t.Fatal(err)
	}
	r := reviewOne(t, ctx, db, "select base_changed,prev_high,prev_low,prev_vwap,prev_yuan,c>prev_high over_high from daily where t=0")
	if r["base_changed"] != int64(1) || r["prev_high"] != nil || r["prev_low"] != nil || r["prev_vwap"] != nil || r["prev_yuan"] == nil || r["over_high"] != nil {
		t.Fatalf("base change must null previous price range: %v", r)
	}
	history := make([]reviewDay, 0, 20)
	for i := 0; i < 20; i++ {
		prev, close := 10.0, 10.0
		if i == 10 {
			prev = 5 // 前一日收盘 10，今日昨收 5：基准变化
		}
		if i > 10 {
			prev, close = 5, 5
		}
		if i == 10 {
			close = 5
		}
		history = append(history, reviewDay{"sz000001": {Close: close, PrevClose: prev, Volume: 1, AmountYuan: 1}})
	}
	if _, ma, _, _ := reviewRolling(history, "sz000001"); ma != nil {
		t.Fatalf("ma20 across a basis change must be null, got %v", ma)
	}
	if _, err := db.ExecContext(ctx, "insert into members(code,anchor,level) values('sz000001','2026-01-01',20)"); err != nil {
		t.Fatal(err)
	}
	r = reviewOne(t, ctx, db, "select level,comparable,frozen_level from selected where date='2026-01-02'")
	if r["level"] != nil || r["comparable"] != int64(0) || r["frozen_level"] != float64(20) {
		t.Fatalf("selected must hide level after a basis change: %v", r)
	}
	r = reviewOne(t, ctx, db, "select level,comparable from selected where date='2026-01-01'")
	if r["level"] != float64(20) || r["comparable"] != int64(1) {
		t.Fatalf("anchor row must keep level: %v", r)
	}
}

// P1：同一只股票可同时属于多个事前分组，跨日跟踪按 (code,cohort) 分别计算。
func TestReviewMultiCohortPickAndTrack(t *testing.T) {
	db, ctx := reviewTestDB(t)
	_, err := db.ExecContext(ctx, `insert into sessions values('2026-01-01',1),('2026-01-02',2);update clock set seq=1;
 insert into quotes(seq,code,board,prev,o,h,l,c,shares,yuan) values(1,'sz000001','x',10,10,11,9,10,100,1000),(2,'sz000001','x',10,10,11,9,11,100,1100)`)
	if err != nil {
		t.Fatal(err)
	}
	picked, err := reviewPick(ctx, db, "select code,'top50' cohort from latest union all select code,'电子' cohort from latest")
	if err != nil || len(picked) != 2 {
		t.Fatalf("multi cohort pick: %v %v", picked, err)
	}
	if _, err = reviewPick(ctx, db, "select code,'a' cohort from latest union all select code,'a' cohort from latest"); err == nil {
		t.Fatal("duplicate (code,cohort) must be rejected")
	}
	plan := ReviewPlan{Anchor: "2026-01-01", Members: picked}
	if err = installReviewMembers(ctx, db, plan); err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, "update clock set seq=2"); err != nil {
		t.Fatal(err)
	}
	rows, _, err := reviewRead(ctx, db, "select cohort,transition from track where t=0 order by cohort", 0)
	if err != nil || len(rows) != 2 || rows[0]["cohort"] == rows[1]["cohort"] {
		t.Fatalf("track per cohort: %v %v", rows, err)
	}
	r := reviewOne(t, ctx, db, "select count(*) n from ("+reviewCompare+") where cohort='fixed' and date='2026-01-02'")
	if r["n"] != int64(1) {
		t.Fatalf("compare must not duplicate a stock held in two cohorts: %v", r)
	}
	if _, _, err = reviewRead(ctx, db, reviewRelative, 0); err != nil {
		t.Fatal(err)
	}
	if _, _, err = reviewRead(ctx, db, reviewReactions, 0); err != nil {
		t.Fatal(err)
	}
}

func seedRegimeFixture(t *testing.T, ctx context.Context, db *sql.Conn) {
	t.Helper()
	var b strings.Builder
	b.WriteString("insert into sessions values('d1',1),('d2',2),('d3',3),('d4',4);update clock set seq=4;\n")
	for seq := 1; seq <= 4; seq++ {
		for i := 0; i < 60; i++ {
			yuan := float64(60-i) * 1e6
			o, h, l, c := 10+0.1*float64(seq), 11.5, 9.5, 11.0
			if i == 49 && seq == 3 {
				h, l = o, o // 一字，次日买不到
			}
			fmt.Fprintf(&b, "insert into quotes(seq,code,name,board,prev,o,h,l,c,shares,yuan,base_changed) values(%d,'sz%06d','s%d','x',10,%g,%g,%g,%g,%g,%g,0);\n",
				seq, i, i, o, h, l, c, yuan/10, yuan)
		}
	}
	b.WriteString(`insert into pool_days values(3,'d3','ok','d3 15:30:00',''),(4,'d4','ok','d4 15:30:00','');
 insert into pool_rows(seq,pool,code,name,board_count,industry) values(3,'zt','sz000000','s0',2,'电子'),(3,'zt','sz000001','s1',1,'电子'),(4,'zt','sz000000','s0',3,'电子');
 insert into pool_rows(seq,pool,code,name,prev_board) values(4,'yzt','sz000000','s0',2),(4,'yzt','sz000001','s1',1);`)
	if _, err := db.ExecContext(ctx, b.String()); err != nil {
		t.Fatal(err)
	}
}

// P1：逐日过程视图给出广度、昨日前 50 承接与四池梯队晋级。
func TestReviewRegimeView(t *testing.T) {
	db, ctx := reviewTestDB(t)
	seedRegimeFixture(t, ctx, db)
	r := reviewOne(t, ctx, db, "select * from ("+reviewRegime+") where t=0")
	if r["n"] != int64(60) || r["top50_n"] != int64(50) || r["top50_above_vwap"] != int64(50) || r["zt"] != int64(1) ||
		r["max_board"] != int64(3) || r["prev_multi"] != int64(1) || r["prev_multi_promoted"] != int64(1) || r["pools_status"] != "ok" {
		t.Fatalf("regime t=0: %v", r)
	}
	if !strings.Contains(fmt.Sprint(r["zt_top_industries"]), "电子:1") {
		t.Fatalf("industry summary: %v", r["zt_top_industries"])
	}
	r = reviewOne(t, ctx, db, "select zt,pools_status from ("+reviewRegime+") where t=-3")
	if r["zt"] != nil || r["pools_status"] != nil {
		t.Fatalf("days without pools must stay null: %v", r)
	}
}

// P1：已结算反馈只计 s+2 不晚于截止日的信号；一字买不到单列，不计收益。
func TestReviewFeedbackIsSettledOnly(t *testing.T) {
	db, ctx := reviewTestDB(t)
	seedRegimeFixture(t, ctx, db)
	if err := materializeReviewFeedback(ctx, db); err != nil {
		t.Fatal(err)
	}
	r := reviewOne(t, ctx, db, "select max(t) maxt,count(*) n from feedback_obs")
	if r["maxt"] != int64(-2) {
		t.Fatalf("signals must be settled by cutoff (t<=-2): %v", r)
	}
	r = reviewOne(t, ctx, db, "select count(*) n,sum(blocked) blocked,count(ret) settled from feedback_obs where grp='active50' and t=-2")
	if r["n"] != int64(50) || r["blocked"] != int64(1) || r["settled"] != int64(49) {
		t.Fatalf("active50 at t=-2: %v", r)
	}
	r = reviewOne(t, ctx, db, "select count(*) n from feedback_obs where grp like 'zt_%'")
	if r["n"] != int64(0) {
		t.Fatalf("zt signal at t=-1 is not settled yet: %v", r)
	}
	rows, _, err := reviewRead(ctx, db, reviewFeedbackRolling(5), 0)
	if err != nil || len(rows) == 0 {
		t.Fatalf("rolling: %v %v", rows, err)
	}
	if _, _, err = reviewRead(ctx, db, reviewFeedback, 0); err != nil {
		t.Fatal(err)
	}
}

// P0：纯市场层原判不冻结成员；认识链字段校验；旧记录摘要不受新增可选字段影响。
func TestReviewPlanScopeAndLineage(t *testing.T) {
	market := ReviewPlan{Version: 1, Issued: "2026-01-02", Start: "2026-01-01", Anchor: "2026-01-02", Selection: "all_at_anchor", Scope: "market", Layer: "market"}
	market.Digest = market.fingerprint()
	if err := market.Validate(); err != nil {
		t.Fatalf("market scope with no members must validate: %v", err)
	}
	bad := market
	bad.Members = []ReviewMember{{Code: "sz000001"}}
	bad.Digest = bad.fingerprint()
	if bad.Validate() == nil {
		t.Fatal("market scope must not freeze members")
	}
	old := ReviewPlan{Version: 1, Issued: "2026-01-02", Start: "2026-01-01", Anchor: "2026-01-02", Selection: "codes", Level: "close", Members: []ReviewMember{{Code: "sz000001"}}, SavedAt: "x"}
	old.Digest = old.fingerprint()
	if !strings.Contains(fmt.Sprint(old.Validate()), "<nil>") {
		t.Fatalf("old member record must validate: %v", old.Validate())
	}
	if validateLineage("trade", "", "revise") == nil {
		t.Fatal("revision requires parent")
	}
	if validateLineage("trade", strings.Repeat("a", 64), "overturn") != nil {
		t.Fatal("valid lineage rejected")
	}
	if validateLineage("strategy", "", "") == nil {
		t.Fatal("unknown layer accepted")
	}
}

// P0：到期覆盖不足保守记 unknown，不以缺数冒充命中或落空。
func TestReviewDueCoverageGuards(t *testing.T) {
	db, ctx := reviewTestDB(t)
	_, err := db.ExecContext(ctx, `insert into sessions values('2026-01-01',1);update clock set seq=1;
 insert into quotes(seq,code,board,prev,o,h,l,c,shares,yuan) values(1,'sz000001','x',10,10,11,9,10,100,null),(1,'sz000002','x',10,10,11,9,10,100,1000);
 insert into members(code,anchor,level) values('sz000001','2026-01-01',10),('sz000002','2026-01-01',10)`)
	if err != nil {
		t.Fatal(err)
	}
	plan := &ReviewPlan{Anchor: "2026-01-01"}
	got, _, gaps, err := reviewDueCoverage(ctx, db, plan, "select min(c>vwap) result from track where t=0", "hit", nil, nil)
	if err != nil || got != "unknown" || len(gaps) == 0 {
		t.Fatalf("missing amount with a vwap expression must be unknown: %s %v %v", got, gaps, err)
	}
	got, _, _, _ = reviewDueCoverage(ctx, db, plan, "select min(c>=level) result from track where t=0", "hit", nil, nil)
	if got != "hit" {
		t.Fatalf("price-only expression must not be blocked by missing amount: %s", got)
	}
	proof := map[string]any{"expected_n": int64(10), "valid_n": int64(8)}
	if got, _, _, _ = reviewDueCoverage(ctx, db, plan, "select 1 result", "miss", proof, nil); got != "unknown" {
		t.Fatalf("declared partial coverage must be unknown: %s", got)
	}
	proof["min_coverage"] = 0.7
	if got, _, _, _ = reviewDueCoverage(ctx, db, plan, "select 1 result", "miss", proof, nil); got != "miss" {
		t.Fatalf("coverage above min_coverage must keep outcome: %s", got)
	}
	marketPlan := &ReviewPlan{Scope: "market", Anchor: "2026-01-01"}
	if got, cov, _, _ := reviewDueCoverage(ctx, db, marketPlan, "select 1 result", "hit", nil, nil); got != "hit" || cov["scope"] != "market" {
		t.Fatalf("market scope coverage: %s %v", got, cov)
	}
	// 到期日全市场只剩一半有行情：归档残缺，不得判命中。
	_, err = db.ExecContext(ctx, `insert into sessions values('2026-01-02',2);update clock set seq=2;
 insert into quotes(seq,code,board,prev,o,h,l,c,shares,yuan) values(2,'sz000002','x',10,10,11,9,10,100,1000)`)
	if err != nil {
		t.Fatal(err)
	}
	if got, cov, _, _ := reviewDueCoverage(ctx, db, marketPlan, "select 1 result", "hit", nil, nil); got != "unknown" || cov["observed"] != int64(1) {
		t.Fatalf("half-missing market archive must be unknown: %s %v", got, cov)
	}
}

// P0：重放时发现固定日归档被修订要能识别；补录档要能识别。
func TestReviewAnchorDigestAndBackfill(t *testing.T) {
	db, ctx := reviewTestDB(t)
	_, err := db.ExecContext(ctx, `insert into sessions values('2026-01-01',1);update clock set seq=1;
 insert into quotes(seq,code,board,prev,o,h,l,c,shares,yuan) values(1,'sz000001','x',10,10,11,9,10,100,1000);
 insert into members(code,anchor,level) values('sz000001','2026-01-01',10)`)
	if err != nil {
		t.Fatal(err)
	}
	n1, d1, err := reviewAnchorDigest(ctx, db, "")
	if err != nil || n1 != 1 {
		t.Fatal(n1, err)
	}
	if _, err = db.ExecContext(ctx, "update quotes set c=10.5"); err != nil {
		t.Fatal(err)
	}
	if _, d2, _ := reviewAnchorDigest(ctx, db, ""); d2 == d1 {
		t.Fatal("digest must change when the anchor archive is revised")
	}
	if !backfilled("2026-01-01", "2026-01-05 09:00:00") || backfilled("2026-01-01", "2026-01-01 15:30:00") {
		t.Fatal("backfill detection")
	}
}

// P1：四池按当日冻结归档写入；缺池记 partial，不可用记 unavailable。
func TestReviewAppendPools(t *testing.T) {
	db, ctx := reviewTestDB(t)
	old := poolSnapshotFn
	t.Cleanup(func() { poolSnapshotFn = old })
	two := 2
	poolSnapshotFn = func(_ context.Context, day string) market.PoolSnapshot {
		if day == "2026-01-02" {
			return market.PoolSnapshot{Date: "20260101", Layer: "frozen", Status: "ok"}
		}
		return market.PoolSnapshot{Date: "20260101", Layer: "frozen", Status: "ok", FetchedAt: "2026-01-01 15:30:00",
			ZT: []market.PoolStock{{Code: "000001", Name: "甲", BoardCount: &two, Industry: "电子"}}, ZB: []market.PoolStock{}, DT: []market.PoolStock{},
			Errors: map[string]string{"yzt": "缺"}}
	}
	if _, err := db.ExecContext(ctx, "insert into sessions values('2026-01-01',1),('2026-01-02',2);update clock set seq=2"); err != nil {
		t.Fatal(err)
	}
	status, fetched, err := appendReviewPools(ctx, db, "2026-01-01", 1)
	if err != nil || status != "partial" || fetched != "2026-01-01 15:30:00" {
		t.Fatalf("partial pools: %s %s %v", status, fetched, err)
	}
	if status, _, _ = appendReviewPools(ctx, db, "2026-01-02", 2); status != "unavailable" {
		t.Fatalf("stale pool date must be unavailable: %s", status)
	}
	r := reviewOne(t, ctx, db, "select code,board_count,industry,t from pools where pool='zt'")
	if r["code"] != "sz000001" || r["board_count"] != int64(2) || r["industry"] != "电子" || r["t"] != int64(-1) {
		t.Fatalf("pool row: %v", r)
	}
}

// P1：补录档或采集时点不明的四池，行业可能是采集当天的归属，不得写入过去。
func TestReviewPoolsNeverBackfillIndustry(t *testing.T) {
	db, ctx := reviewTestDB(t)
	old := poolSnapshotFn
	t.Cleanup(func() { poolSnapshotFn = old })
	fetched := map[string]string{"2026-01-01": "2026-01-01 15:30:00", "2026-01-02": "2026-03-01 10:00:00", "2026-01-05": ""}
	poolSnapshotFn = func(_ context.Context, day string) market.PoolSnapshot {
		return market.PoolSnapshot{Date: strings.ReplaceAll(day, "-", ""), Layer: "frozen", Status: "ok", FetchedAt: fetched[day],
			ZT: []market.PoolStock{{Code: "000001", Industry: "电子"}}, ZB: []market.PoolStock{}, DT: []market.PoolStock{}, YZT: []market.PoolStock{}}
	}
	if _, err := db.ExecContext(ctx, "insert into sessions values('2026-01-01',1),('2026-01-02',2),('2026-01-05',3);update clock set seq=3"); err != nil {
		t.Fatal(err)
	}
	for seq, day := range []string{"2026-01-01", "2026-01-02", "2026-01-05"} {
		if _, _, err := appendReviewPools(ctx, db, day, seq+1); err != nil {
			t.Fatal(err)
		}
	}
	rows, _, err := reviewRead(ctx, db, "select date,industry from pools order by date", 0)
	if err != nil || len(rows) != 3 || rows[0]["industry"] != "电子" || rows[1]["industry"] != nil || rows[2]["industry"] != nil {
		t.Fatalf("industry must stay as archived on the day: %v %v", rows, err)
	}
}

// P1：反馈视图严格无未来泄漏——截止日推后只能新增已结算的信号，已有信号的结果一字不变。
func TestReviewFeedbackHasNoLookahead(t *testing.T) {
	db, ctx := reviewTestDB(t)
	var b strings.Builder
	b.WriteString("insert into sessions values('d1',1),('d2',2),('d3',3),('d4',4),('d5',5),('d6',6);update clock set seq=6;\n")
	for seq := 1; seq <= 6; seq++ {
		for i := 0; i < 60; i++ {
			prev := 10 + float64((i*7+seq*3)%11)/10
			o, c := prev*(1+float64((i+seq)%5-2)/100), prev*(1+float64((i*3+seq)%9-4)/100)
			fmt.Fprintf(&b, "insert into quotes(seq,code,name,board,prev,o,h,l,c,shares,yuan,base_changed) values(%d,'sz%06d','s%d','x',%g,%g,%g,%g,%g,100,%g,0);\n",
				seq, i, i, prev, o, max(o, c)+0.1, min(o, c)-0.1, c, float64((i*13+seq*5)%60+1)*1e6)
		}
		fmt.Fprintf(&b, "insert into pool_days values(%d,'d%d','ok','',''),(0,'','','','') on conflict do nothing;\n", seq, seq)
		fmt.Fprintf(&b, "insert into pool_rows(seq,pool,code,board_count) values(%d,'zt','sz%06d',%d);\n", seq, seq, 1+seq%2)
	}
	if _, err := db.ExecContext(ctx, b.String()); err != nil {
		t.Fatal(err)
	}
	read := func() map[string]string {
		if err := materializeReviewFeedback(ctx, db); err != nil {
			t.Fatal(err)
		}
		rows, _, err := reviewRead(ctx, db, "select grp,date,code,buy_date,sell_date,ret,blocked from feedback_obs", 0)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]string{}
		for _, r := range rows {
			out[fmt.Sprint(r["grp"], r["date"], r["code"])] = fmt.Sprint(r["buy_date"], r["sell_date"], r["ret"], r["blocked"])
		}
		return out
	}
	full := read()
	// 退回到 d5 截止：删掉 d6 的一切。
	if _, err := db.ExecContext(ctx, "delete from quotes where seq=6;delete from pool_rows where seq=6;delete from pool_days where seq=6;delete from sessions where seq=6;update clock set seq=5"); err != nil {
		t.Fatal(err)
	}
	early := read()
	if len(early) == 0 || len(early) >= len(full) {
		t.Fatalf("earlier cutoff must settle fewer signals: %d vs %d", len(early), len(full))
	}
	for k, v := range early {
		if full[k] != v {
			t.Fatalf("settled signal %s changed with later data: %s -> %s", k, v, full[k])
		}
	}
}

// P0：样本语义显式；--save 不得悄悄改变固定日或名单。
func TestReviewScopeModeIsExplicit(t *testing.T) {
	const start, date = "2026-01-01", "2026-01-05"
	cases := []struct {
		in         MarketReviewInput
		mode, anch string
		bad        bool
	}{
		{in: MarketReviewInput{View: "track", Codes: []string{"sz000001"}}, mode: scopeFixedForward, anch: start},
		{in: MarketReviewInput{View: "track", Codes: []string{"sz000001"}, Save: true}, bad: true},
		{in: MarketReviewInput{View: "track", Codes: []string{"sz000001"}, Save: true, Anchor: date}, mode: scopeLookback, anch: date},
		{in: MarketReviewInput{View: "track", Codes: []string{"sz000001"}, Save: true, ScopeMode: scopeFixedForward}, mode: scopeFixedForward, anch: start},
		{in: MarketReviewInput{View: "track", Pick: "select code from latest"}, mode: scopeLookback, anch: date},
		{in: MarketReviewInput{View: "summary"}, mode: scopeDailyMarket, anch: date},
		{in: MarketReviewInput{View: "summary", Save: true}, mode: scopeDailyMarket, anch: date},
		{in: MarketReviewInput{View: "sql"}, mode: scopeLookback, anch: date},
		{in: MarketReviewInput{View: "sql", Save: true}, bad: true},
		{in: MarketReviewInput{View: "track", Save: true, ScopeMode: scopeFixedForward}, bad: true},
		{in: MarketReviewInput{View: "track", ScopeMode: scopeDailyMarket}, bad: true},
		{in: MarketReviewInput{View: "summary", Codes: []string{"sz000001"}, ScopeMode: scopeDailyMarket}, bad: true},
		{in: MarketReviewInput{View: "summary", Anchor: start, ScopeMode: scopeLookback}, bad: true},
		{in: MarketReviewInput{Plan: &ReviewPlan{Scope: "market", Anchor: start}}, mode: scopeDailyMarket, anch: ""},
		{in: MarketReviewInput{Plan: &ReviewPlan{Anchor: start}}, mode: scopeFixedForward, anch: ""},
	}
	for i, c := range cases {
		in := c.in
		in.Date = date
		err := in.resolveScope(start)
		if (err != nil) != c.bad {
			t.Fatalf("case %d: err=%v", i, err)
		}
		if c.bad {
			continue
		}
		if in.ScopeMode != c.mode || (c.anch != "" && in.Anchor != c.anch) {
			t.Fatalf("case %d: mode=%s anchor=%s", i, in.ScopeMode, in.Anchor)
		}
	}
}

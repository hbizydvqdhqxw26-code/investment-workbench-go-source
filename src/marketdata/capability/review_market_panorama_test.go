package capability

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"math/rand/v2"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/concepts"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/minute"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

const panoramaTestDays = 40

// seedPanorama 造一段平稳的市场：每日一个共同因子加个股噪声，指数贴着中位数走，
// 成交额随机波动，每日随机 5 只涨停，分时特征围绕一个每日共同因子波动。plant 在最后一日改写数据以埋入异常。
func seedPanorama(t *testing.T, plant func(db *sql.Conn)) *sql.Conn {
	t.Helper()
	ctx := t.Context()
	db, closeDB, err := openReviewDB(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeDB)
	r := rand.New(rand.NewPCG(7, 11))
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(ctx, q, args...); err != nil {
			t.Fatal(q, err)
		}
	}
	for i := range 60 {
		exec("insert into attr values(?,?,?,?)", fmt.Sprintf("sh6%05d", i), "concept", fmt.Sprintf("概念%d", i/10), "2026-01-01")
	}
	seals := []string{"09:30:00", "09:50:00", "11:00:00", "14:00:00"}
	for d := 1; d <= panoramaTestDays; d++ {
		exec("insert into sessions values(?,?)", fmt.Sprintf("2026-%02d-%02d", 1+d/28, 1+d%28), d)
		f := r.NormFloat64()
		rets := make([]float64, 60)
		for i := range rets {
			rets[i] = max(-9.9, min(9.9, f+2*r.NormFloat64()))
			c := 10 * (1 + rets[i]/100)
			shares := 1e6 * math.Exp(0.3*r.NormFloat64())
			board := "沪市主板"
			if i%2 == 1 {
				board = "创业板"
			}
			exec("insert into quotes(seq,code,name,board,prev,o,h,l,c,shares,yuan) values(?,?,?,?,10,10,?,?,?,?,?)",
				d, fmt.Sprintf("sh6%05d", i), fmt.Sprint(i), board, max(10, c)*1.01, min(10, c)*0.99, c, shares, c*(1+0.005*r.NormFloat64())*shares)
		}
		g := r.NormFloat64()
		for i := range 60 {
			exec("insert into minute_rows values(?,?,?,?,?,?,?,?,?)", d, fmt.Sprintf("sh6%05d", i), 1+r.IntN(240), 1+r.IntN(240),
				-math.Abs(1.5+0.3*g+r.NormFloat64()), g+r.NormFloat64(), 0.3*g+0.5*r.NormFloat64(), 50+10*r.NormFloat64(), 12+3*r.NormFloat64())
		}
		for _, code := range []string{"sh000001", "sz399106"} {
			exec("insert into index_quotes values(?,?,?,1000,?,null)", d, code, code, 1000*(1+(f+0.3*r.NormFloat64())/100))
		}
		for _, i := range r.Perm(60)[:5] {
			exec("insert into pool_rows(seq,pool,code,board_count,first_seal) values(?,?,?,?,?)", d, "zt", fmt.Sprintf("sh6%05d", i), 1+r.IntN(2), seals[r.IntN(4)])
		}
	}
	exec("update clock set seq=?", panoramaTestDays)
	if plant != nil {
		plant(db)
	}
	if err = materializePanorama(ctx, db); err != nil {
		t.Fatal(err)
	}
	return db
}

func panoramaAt(t *testing.T, db *sql.Conn, seq int) []map[string]any {
	t.Helper()
	if _, err := db.ExecContext(t.Context(), "update clock set seq=?", seq); err != nil {
		t.Fatal(err)
	}
	rows, quality, err := reviewPanorama(t.Context(), db)
	if err != nil || len(rows) != len(panoramaRelations) || len(quality) != len(panoramaRelations) {
		t.Fatal(rows, quality, err)
	}
	return rows
}

func TestPanoramaPlantedAnomaliesSurfaceFirst(t *testing.T) {
	db := seedPanorama(t, func(db *sql.Conn) {
		ctx := context.Background()
		// 指数大涨而多数股票没动；昨日涨停股今日普遍大跌。
		if _, err := db.ExecContext(ctx, `update index_quotes set c=1060 where seq=?`, panoramaTestDays); err != nil {
			panic(err)
		}
		if _, err := db.ExecContext(ctx, `update quotes set c=9.1,l=9.0,yuan=9.1*shares where seq=? and code in (select code from pool_rows where seq=? and pool='zt')`,
			panoramaTestDays, panoramaTestDays-1); err != nil {
			panic(err)
		}
		if _, err := db.ExecContext(ctx, `update minute_rows set close_from_high=-8 where seq=?`, panoramaTestDays); err != nil {
			panic(err)
		}
	})
	rows := panoramaAt(t, db, panoramaTestDays)
	want := map[string]string{"index_vs_median": "high", "yesterday_zt": "low", "fade_from_high": "low"}
	for _, row := range rows[:3] {
		side, planted := want[row["relation"].(string)]
		if !planted || row["side"] != side || row["base_rate"] != 0.0 || row["as_extreme_days"] != 0 || row["window_days"].(int) < panoramaTestDays-2 {
			t.Fatalf("planted relations must come first, unprecedented within the window: %v", row)
		}
		delete(want, row["relation"].(string))
	}
	for _, row := range rows {
		if row["drill"] == nil || row["question"] == "" {
			t.Fatal("every relation carries its question and drill", row)
		}
		if _, err := reviewReadAll(t, db, row["drill"].([]string)); err != nil {
			t.Fatal(row["relation"], err)
		}
		for _, g := range row["groups"].([]map[string]any) {
			if q, ok := g["drill"].(string); ok {
				if _, err := reviewReadAll(t, db, []string{q}); err != nil {
					t.Fatal(q, err)
				}
			}
		}
	}
}

func reviewReadAll(t *testing.T, db *sql.Conn, qs []string) (int, error) {
	n := 0
	for _, q := range qs {
		rows, _, err := reviewRead(t.Context(), db, q, 0)
		if err != nil {
			return n, err
		}
		n += len(rows)
	}
	return n, nil
}

// 平稳市场里，罕见程度要名副其实：base_rate 按今日所在的一侧计，同样极端的日子不超过 5% 的情形
// 名义上约占 10%，这里给 20% 上限；且没有哪一天半数以上的关系同时显得罕见。
func TestPanoramaQuietDaysStayQuiet(t *testing.T) {
	db := seedPanorama(t, nil)
	rare, total := 0, 0
	for seq := 21; seq <= panoramaTestDays; seq++ {
		today := 0
		for _, row := range panoramaAt(t, db, seq) {
			rate, ok := row["base_rate"].(float64)
			if !ok {
				t.Fatalf("day %d relation without base rate: %v", seq, row)
			}
			total++
			if rate <= 0.05 {
				rare++
				today++
			}
		}
		if today*2 > len(panoramaRelations) {
			t.Fatalf("day %d: %d relations rare at once on a quiet market", seq, today)
		}
	}
	t.Logf("%d of %d headline observations at base rate <= 5%%", rare, total)
	if total != 20*len(panoramaRelations) || rare > total/5 {
		t.Fatalf("%d of %d headline observations flagged as rare on quiet days", rare, total)
	}
}

// 基线只用截止日以前：改动截止日之后的数据不改变结果。
func TestPanoramaIgnoresDaysAfterCutoff(t *testing.T) {
	db := seedPanorama(t, nil)
	before := fmt.Sprint(panoramaAt(t, db, 30))
	if _, err := db.ExecContext(t.Context(), "update obs_rows set value=value*100 where seq>30"); err != nil {
		t.Fatal(err)
	}
	if after := fmt.Sprint(panoramaAt(t, db, 30)); after != before {
		t.Fatal("rows after the cutoff leaked into the baseline")
	}
}

func TestPanoramaAttrRejectsLaterSnapshot(t *testing.T) {
	old := panoramaConceptsFn
	t.Cleanup(func() { panoramaConceptsFn = old })
	snap := concepts.Snapshot{AsOf: "2026-01-05", Rows: []concepts.Row{{Code: "600000", Concepts: []string{"甲", "甲", "乙"}}}}
	panoramaConceptsFn = func(context.Context, string) (concepts.Snapshot, bool) { return snap, true }
	db, closeDB, err := openReviewDB(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer closeDB()
	if asOf, err := loadPanoramaAttr(t.Context(), db, "2026-01-04"); err != nil || asOf != "" {
		t.Fatal("snapshot after the previous session must not be used", asOf, err)
	}
	if asOf, err := loadPanoramaAttr(t.Context(), db, "2026-01-05"); err != nil || asOf != "2026-01-05" {
		t.Fatal(asOf, err)
	}
	var n int
	if err = db.QueryRowContext(t.Context(), "select count(*) from attr where code='sh600000' and key='concept'").Scan(&n); err != nil || n != 2 {
		t.Fatal(n, err)
	}
}

// 分时特征只读本地：没有的日子、覆盖不足的日子分别报出，有的照常写入。
func TestPanoramaMinuteLoadReportsMissingAndPartial(t *testing.T) {
	old := panoramaMinuteFn
	t.Cleanup(func() { panoramaMinuteFn = old })
	panoramaMinuteFn = func(_ context.Context, day string) (resolve.Envelope[minute.FeatureDay], bool) {
		row := minute.FeatureRow{Code: "sh600000", HighMinute: 12, CloseFromHighPct: -2.5}
		switch day {
		case "2026-01-02":
			return resolve.Envelope[minute.FeatureDay]{Status: "ok", Value: minute.FeatureDay{Rows: []minute.FeatureRow{row}}}, true
		case "2026-01-03":
			return resolve.Envelope[minute.FeatureDay]{Status: "partial", Value: minute.FeatureDay{Rows: []minute.FeatureRow{row}}}, true
		}
		return resolve.Envelope[minute.FeatureDay]{}, false
	}
	db, closeDB, err := openReviewDB(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer closeDB()
	for seq, day := range []string{"2026-01-02", "2026-01-03", "2026-01-05"} {
		if _, err = db.ExecContext(t.Context(), "insert into sessions values(?,?)", day, seq+1); err != nil {
			t.Fatal(err)
		}
	}
	missing, partial, err := loadPanoramaMinute(t.Context(), db)
	if err != nil || fmt.Sprint(missing) != "[2026-01-05]" || fmt.Sprint(partial) != "[2026-01-03]" {
		t.Fatal(missing, partial, err)
	}
	var n int
	if err = db.QueryRowContext(t.Context(), "select count(*) from minute_daily where close_from_high=-2.5 and high_minute=12").Scan(&n); err != nil || n != 2 {
		t.Fatal(n, err)
	}
}

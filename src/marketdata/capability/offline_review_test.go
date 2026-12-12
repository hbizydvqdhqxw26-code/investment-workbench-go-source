package capability

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/board"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/lhb"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/minute"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/quotes"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/models"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func offlineReviewDB(t *testing.T) (string, *gorm.DB, resolve.Store) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "stock.db")
	dao, err := gorm.Open(sqlite.New(sqlite.Config{DriverName: "sqlite", DSN: path}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	db, err := dao.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	store := resolve.NewGormStore(func() *gorm.DB { return dao })
	t.Cleanup(sources.Use(resolve.ReadOnly(store)))
	return path, dao, store
}

func TestOfflineReviewCatalystsRiskAndMissingQuote(t *testing.T) {
	path, dao, store := offlineReviewDB(t)
	for _, statement := range []string{
		`CREATE TABLE stock_groups(id INTEGER PRIMARY KEY,name TEXT,deleted_at DATETIME)`,
		`CREATE TABLE group_stock_info(id INTEGER PRIMARY KEY,group_id INTEGER,stock_code TEXT,deleted_at DATETIME)`,
		`CREATE TABLE followed_stock(stock_code TEXT,name TEXT,is_del INTEGER,deleted_at DATETIME)`,
		`CREATE TABLE telegraph_list(id INTEGER PRIMARY KEY,source_id TEXT,source TEXT,data_time TEXT,title TEXT,content TEXT,url TEXT,is_red INTEGER,deleted_at DATETIME)`,
		`CREATE TABLE stock_change_history(id INTEGER PRIMARY KEY, change_date TEXT,change_time TEXT,stock_code TEXT,stock_name TEXT,change_type INTEGER,type_name TEXT,volume INTEGER,price REAL,change_rate REAL,amount REAL,industry TEXT,concept TEXT)`,
		`INSERT INTO stock_groups VALUES(1,'算租与IDC暗线',NULL),(2,'华为·封装检测T1',NULL)`,
		`INSERT INTO group_stock_info VALUES(1,1,'sh600519',NULL),(2,1,'sz000001',NULL),(3,1,'sz000002','2026-11-01'),(4,2,'sh600519',NULL),(5,2,'sz000001',NULL)`,
		`INSERT INTO followed_stock VALUES('sh600519','样本甲',0,NULL),('sz000001','样本乙',0,NULL),('sz000002','已删除',1,NULL)`,
		`INSERT INTO telegraph_list VALUES(1,'a','财联社电报','2026-12-01 10:00:00+08:00','样本甲：未与华为合作/解除合同','完整原文甲','https://example.invalid/a',0,NULL),(2,'b','公司公告','2026-12-01 11:00:00+08:00','样本甲：召开股东大会','普通公告完整原文','https://example.invalid/b',0,NULL),(3,'c','财联社电报','2026-12-01 12:00:00+08:00','样本乙：采购合同','完整原文乙','https://example.invalid/c',0,NULL)`,
	} {
		if err := dao.Exec(statement).Error; err != nil {
			t.Fatal(err)
		}
	}
	days := []string{"2026-11-26", "2026-11-27", "2026-11-30", "2026-12-01"}
	for i, day := range days {
		price := 10 + float64(i)
		rows := []market.TDXDailyRow{}
		for _, code := range []string{"sh600519", "sz000001"} {
			rows = append(rows, market.TDXDailyRow{Date: day, Market: code[:2], Code: code[2:], Name: "样本", Open: price, High: price, Low: price, Close: price, PrevClose: price - 1, Volume: 10000, AmountYuan: price * 10000})
		}
		raw, _ := json.Marshal(rows)
		if err := (resolve.RawCache{Store: store}).Keep(t.Context(), "tdx.day", day, "rows", raw); err != nil {
			t.Fatal(err)
		}
	}
	price, vol, amt, mv, turnover := 13.0, 100.0, 130000.0, 1e9, 2.0
	putReviewRecord(t, store, resolve.Key{Dataset: quotes.DatasetID, Date: "2026-12-01"}, quotes.Basis, market.MarketQuotes{AsOf: "2026-12-01 15:00:00", Provider: quotes.SourceTencent, Universe: 1, Rows: []market.MarketSnapshotRow{{Code: "sh600519", Price: &price, Volume: &vol, Amount: &amt, TotalMV: &mv, FloatMV: &mv, Turnover: &turnover, AsOf: "2026-12-01 15:00:00"}}})
	source := AnomalySource{HistoryDB: path}
	ctx := resolve.WithOffline(t.Context())
	t.Run("catalysts_raw_and_risk", func(t *testing.T) {
		p, err := source.Catalysts(ctx, ReviewInput{Group: "算租与IDC暗线", Days: 7, Date: "2026-12-01"})
		if err != nil {
			t.Fatal(err)
		}
		requireReviewPacket(t, p)
		raw, _ := p.JSON()
		var doc map[string]any
		json.Unmarshal(raw, &doc)
		rows := doc["data"].(map[string]any)["current_state"].(map[string]any)["rows"].([]any)
		if len(rows) != 3 {
			t.Fatalf("must retain unflagged announcement: %s", raw)
		}
		risk, ordinary := false, false
		for _, v := range rows {
			r := v.(map[string]any)
			if r["title"] == "样本甲：未与华为合作/解除合同" {
				risk = len(r["risk_flags"].([]any)) >= 2
			}
			if r["title"] == "样本甲：召开股东大会" {
				ordinary = r["source"] == "公司公告" && r["time"] == "2026-12-01 11:00:00" && r["content"] == "普通公告完整原文"
			}
		}
		if !risk || !ordinary {
			t.Fatalf("risk or full ordinary item lost: %s", raw)
		}
		t.Logf("RISK_AND_RAW=%s", raw)
	})
	t.Run("cost_missing_quote_is_null", func(t *testing.T) {
		p, err := source.CostMatrix(ctx, ReviewInput{Group: "华为·封装检测T1", Anchors: []string{"2026-11-27", "2026-11-30", "2026-12-01"}, Date: "2026-12-01"})
		if err != nil {
			t.Fatal(err)
		}
		requireReviewPacket(t, p)
		raw, _ := p.JSON()
		var doc map[string]any
		json.Unmarshal(raw, &doc)
		rows := doc["data"].(map[string]any)["current_state"].(map[string]any)["rows"].([]any)
		if len(rows) != 2 {
			t.Fatalf("rows=%s", raw)
		}
		for _, v := range rows {
			r := v.(map[string]any)
			if r["close"] != 13.0 {
				t.Fatalf("close=%v", r)
			}
			if r["code"] == "sz000001" {
				for _, key := range []string{"turnover", "total_mv", "float_mv"} {
					value, exists := r[key]
					if !exists || value != nil {
						t.Fatalf("missing %s must be explicit null: %s", key, raw)
					}
				}
			}
		}
		t.Logf("NULL_QUOTE=%s", raw)
	})
}

func TestOfflineReviewLHBAndBoardMembers(t *testing.T) {
	_, _, store := offlineReviewDB(t)
	day := "2026-11-26"
	putReviewRecord(t, store, resolve.Key{Dataset: lhb.DatasetID, Date: day}, lhb.Basis, map[string]any{"date": day, "provider": lhb.SourceEastmoney, "covered_markets": []string{"sh", "sz", "bj"}, "rows": []any{map[string]any{"code": "sh600519", "name": "样本", "trade_date": day, "net_buy": 60}}, "seats": []any{map[string]any{"stockCode": "sh600519", "tradeDate": day, "buySeats": []any{map[string]any{"operateDeptName": "机构专用", "seatType": "机构", "buy": 100, "sell": 40}}, "sellSeats": []any{map[string]any{"operateDeptName": "机构专用", "seatType": "机构", "buy": 100, "sell": 40}}}}})
	t.Run("lhb", func(t *testing.T) {
		p := Lhb(resolve.WithOffline(t.Context()), LhbInput{Date: day})
		requireReviewPacket(t, p)
		raw, _ := p.JSON()
		var doc map[string]any
		json.Unmarshal(raw, &doc)
		state := doc["data"].(map[string]any)["current_state"].(map[string]any)
		nets, ok := state["category_net"].(map[string]any)
		if !ok || nets["机构"] != float64(60) {
			t.Fatalf("category net must count bilateral seat once: %s", raw)
		}
	})
	putReviewRecord(t, store, resolve.Key{Dataset: "board.constituents", Subject: "BK0475", Date: day}, "eastmoney-bk-constituents-v1", market.BKConstituentsFetch{Code: "BK0475", Total: 1, Rows: []market.BKConstituentStock{{Code: "600519", Name: "样本", Price: 999}}, State: contract.StatusOK, AsOf: day + " 15:00:00", OldestAsOf: day + " 15:00:00"})
	raw, _ := json.Marshal([]market.TDXDailyRow{{Date: "2026-12-01", Market: "sh", Code: "600519", Name: "样本", Open: 11, High: 13, Low: 10, Close: 12, PrevClose: 10, Volume: 10000, AmountYuan: 120000}})
	if err := (resolve.RawCache{Store: store}).Keep(t.Context(), "tdx.day", "2026-12-01", "rows", raw); err != nil {
		t.Fatal(err)
	}
	t.Run("members", func(t *testing.T) {
		out := board.Constituents(resolve.WithOffline(t.Context()), "BK0475")
		if len(out.Rows) != 1 || out.Rows[0].Price != 12 || out.Errors["membership_date"] != day {
			t.Fatalf("offline members: %+v", out)
		}
	})
}

func putReviewRecord(t *testing.T, store resolve.Store, key resolve.Key, basis string, value any) {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Put(t.Context(), resolve.Record{Key: key, Payload: raw, Basis: basis, Status: contract.StatusOK, Provider: "offline-fixture", AsOf: key.Date + " 15:00:00", FetchedAt: key.Date + " 18:00:00", Finalized: true}); err != nil {
		t.Fatal(err)
	}
}

func requireReviewPacket(t *testing.T, p Packet) {
	t.Helper()
	raw, err := p.JSON()
	if err != nil {
		t.Fatalf("packet contract: %v", err)
	}
	if err := contract.ValidatePacket(raw); err != nil {
		t.Fatal(err)
	}
	if p.Data == nil || p.Status == contract.StatusUnavailable {
		t.Fatalf("expected local facts: %s", raw)
	}
}

func TestOfflineReviewScreenerProjection(t *testing.T) {
	_, _, store := offlineReviewDB(t)
	day := "2026-12-01"
	clk := testkit.ResolveClock(testkit.At(day+" 20:00"), testkit.Calendar{})
	useScreenerQuoteArchive(t, clk)
	raw, _ := json.Marshal([]market.TDXDailyRow{{Date: day, Market: "sh", Code: "600519", Name: "样本", Open: 10, High: 12, Low: 10, Close: 11, PrevClose: 10, Volume: 10000, AmountYuan: 110000}})
	if err := (resolve.RawCache{Store: store}).Keep(t.Context(), "tdx.day", day, "rows", raw); err != nil {
		t.Fatal(err)
	}
	p64 := func(v float64) *float64 { return &v }
	// Write via the writable fixture connection, then read through the read-only store.
	putReviewRecord(t, store, resolve.Key{Dataset: quotes.DatasetID, Date: day}, quotes.Basis, market.MarketQuotes{AsOf: day + " 15:00:00", Provider: quotes.SourceTencent, Universe: 1, Rows: []market.MarketSnapshotRow{{Code: "sh600519", Name: "样本", AsOf: day + " 15:00:00", Price: p64(11), Open: p64(10), High: p64(12), Low: p64(10), PreClose: p64(10), ChangePct: p64(10), PE: p64(15), Volume: p64(100), Amount: p64(110000), TotalMV: p64(1e9), FloatMV: p64(5e8), Turnover: p64(2)}}})
	p, err := screenerScanWithClock(resolve.WithOffline(t.Context()), clk, ScreenerScanInput{Codes: []string{"sh600519"}, Date: day, Offline: true, Expressions: []string{"C > 0"}})
	if err != nil {
		t.Fatal(err)
	}
	requireReviewPacket(t, p)
	encoded, _ := p.JSON()
	var doc map[string]any
	json.Unmarshal(encoded, &doc)
	rows := doc["data"].(map[string]any)["current_state"].(map[string]any)["hits"].([]any)
	if len(rows) != 1 {
		t.Fatalf("hits: %s", encoded)
	}
	row := rows[0].(map[string]any)
	for field, want := range map[string]float64{"amount": 110000, "vwap": 11, "turnover": 2, "total_mv": 1e9, "float_mv": 5e8, "change_pct": 10} {
		if row[field] != want {
			t.Errorf("%s=%v want %v; %s", field, row[field], want, encoded)
		}
	}
}

func TestOfflineReviewBoardResonance(t *testing.T) {
	path, dao, _ := offlineReviewDB(t)
	if err := dao.Exec(`CREATE TABLE stock_change_history(id INTEGER PRIMARY KEY, change_date TEXT, change_time TEXT, stock_code TEXT, stock_name TEXT, change_type INTEGER, type_name TEXT, change_rate REAL, industry TEXT, concept TEXT)`).Error; err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if err := dao.Exec(`INSERT INTO stock_change_history VALUES(?,?,?,?,?,?,?,?,?,?)`, i+1, "2026-12-01", fmt.Sprintf("10:0%d:00", i), fmt.Sprintf("sz00000%d", i+1), "样本", 8201, "火箭发射", 2.0, "半导体", "").Error; err != nil {
			t.Fatal(err)
		}
	}
	p := (AnomalySource{HistoryDB: path}).Read(resolve.WithOffline(t.Context()), AnomalyInput{Date: "2026-12-01", View: "board_resonance"})
	requireReviewPacket(t, p)
	rows := p.Data.CurrentState.(map[string]any)["board_resonance"].([]boardResonanceRow)
	if len(rows) != 1 || rows[0].Total != 3 || rows[0].Bullish != 3 {
		t.Fatalf("local resonance: %+v", rows)
	}
}

func TestOfflineReviewLHBOldBasis(t *testing.T) {
	_, _, store := offlineReviewDB(t)
	putReviewRecord(t, store, resolve.Key{Dataset: lhb.DatasetID, Date: "2026-11-26"}, strings.TrimSuffix(lhb.Basis, "+code-v2"), lhb.DailySnapshot{Date: "2026-11-26", Provider: lhb.SourceEastmoney, Rows: []lhb.Row{{Code: "600519", Name: "样本", TradeDate: "2026-11-26"}}})
	p := Lhb(resolve.WithOffline(t.Context()), LhbInput{Date: "2026-11-26"})
	requireReviewPacket(t, p)
	if p.Status != contract.StatusPartial {
		t.Fatalf("legacy coverage cannot imply full market: %+v", p)
	}
	missing := Lhb(resolve.WithOffline(t.Context()), LhbInput{Date: "2026-11-25"})
	if _, err := missing.JSON(); err != nil {
		t.Fatal(err)
	}
	if missing.Status != contract.StatusUnavailable || missing.Data != nil {
		t.Fatalf("missing=%+v", missing)
	}
}

func TestOfflineReviewMinuteAndFiveMinuteBars(t *testing.T) {
	_, _, store := offlineReviewDB(t)
	clk := testkit.ResolveClock(testkit.At("2026-12-02 20:00"), testkit.Calendar{})
	noNetwork := func(context.Context, string, int) (market.MinuteSeries, error) {
		t.Error("network called")
		return market.MinuteSeries{}, fmt.Errorf("network forbidden")
	}
	t.Cleanup(minute.Use(minute.NewResolver(clk, resolve.ReadOnly(store), noNetwork, noNetwork)))
	series := market.MinuteSeries{Code: "sh600519", PreClose: 10}
	bounds := market.TradingSessionBounds()
	for m := bounds.Open; m <= bounds.Close; m++ {
		if m > bounds.MorningClose && m <= bounds.AfternoonOpen {
			continue
		}
		volume, amount := 10.0, 11000.0
		if m == bounds.Open {
			volume, amount = 0, 0
		}
		series.Rows = append(series.Rows, market.MinuteRow{Date: "2026-12-01", Time: fmt.Sprintf("%02d:%02d", m/60, m%60), Price: 11, Volume: &volume, Amount: &amount})
	}
	putReviewRecord(t, store, resolve.Key{Dataset: minute.DatasetID, Subject: series.Code, Date: "2026-12-01"}, minute.Basis, series)
	t.Run("sparks_latest", func(t *testing.T) {
		p, err := MinuteSparks(resolve.WithOffline(t.Context()), MinuteSparksInput{Codes: []string{series.Code}})
		if err != nil {
			t.Fatal(err)
		}
		requireReviewPacket(t, p)
		if p.Status != contract.StatusStale {
			t.Fatalf("old date must be stale: %+v", p)
		}
	})
	t.Run("bars_5m", func(t *testing.T) {
		t.Setenv("WB_SNAPSHOT_CONFIG", filepath.Join(t.TempDir(), "missing-snapshot-link.json"))
		raw, err := HistoricalBars(resolve.WithOffline(t.Context()), HistoricalBarsInput{Code: series.Code, Period: "5m", StartDate: "2026-12-01", EndDate: "2026-12-01"})
		if err != nil {
			t.Fatal(err)
		}
		var p Packet
		if err = json.Unmarshal(raw, &p); err != nil {
			t.Fatal(err)
		}
		if p.Status != contract.StatusUnavailable || p.Data != nil || p.Errors["configuration"] == "" {
			t.Fatalf("5m must require a frozen archive even with finalized minute samples: %s", raw)
		}
	})
}

func TestOfflineReviewFinalizersIdempotent(t *testing.T) {
	_, dao, store := offlineReviewDB(t)
	clk := testkit.ResolveClock(testkit.At("2026-12-01 20:00"), testkit.Calendar{})
	meta := resolve.Meta{Provider: "fixture", AsOf: "2026-12-01 15:00:00", FetchedAt: "2026-12-01 18:00:00"}
	day := "2026-12-01"
	series := market.MinuteSeries{Code: "sh600519", PreClose: 10}
	bounds := market.TradingSessionBounds()
	for m := bounds.Open; m <= bounds.Close; m++ {
		if m > bounds.MorningClose && m <= bounds.AfternoonOpen {
			continue
		}
		series.Rows = append(series.Rows, market.MinuteRow{Date: day, Time: fmt.Sprintf("%02d:%02d", m/60, m%60), Price: 11})
	}
	snap := lhb.DailySnapshot{Date: day, Provider: lhb.SourceEastmoney, Rows: []lhb.Row{{Code: "sh600519", TradeDate: day}}, Seats: []models.LhbSeatDetailData{{StockCode: "sh600519", TradeDate: day}}}
	members := market.BKConstituentsFetch{Code: "BK0475", Total: 1, Rows: []market.BKConstituentStock{{Code: "600519", Name: "样本", Price: 11}}, State: contract.StatusOK, AsOf: meta.AsOf, OldestAsOf: meta.AsOf}
	for i := 0; i < 2; i++ {
		if err := minute.Finalize(t.Context(), clk, store, series, meta); err != nil {
			t.Fatal(err)
		}
		if err := lhb.Finalize(t.Context(), clk, store, snap, meta); err != nil {
			t.Fatal(err)
		}
		if err := board.Finalize(t.Context(), clk, store, members, meta); err != nil {
			t.Fatal(err)
		}
	}
	var count int64
	if err := dao.Table("resolve_records").Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 3 {
		t.Fatalf("idempotence rows=%d", count)
	}
	early := testkit.ResolveClock(testkit.At("2026-12-01 10:00"), testkit.Calendar{})
	if err := minute.Finalize(t.Context(), early, store, series, meta); err == nil {
		t.Fatal("cannot finalize intraday")
	}
	if err := lhb.Finalize(t.Context(), early, store, snap, meta); err == nil {
		t.Fatal("cannot finalize intraday")
	}
	if err := board.Finalize(t.Context(), early, store, members, meta); err == nil {
		t.Fatal("cannot finalize intraday")
	}
}

func TestCostMatrixNullsWindowOnMissingTradingDay(t *testing.T) {
	path, _, store := offlineReviewDB(t)
	// Store 3 archived days with a gap on 2026-11-30 (a Monday trading day).
	for _, item := range []struct {
		day         string
		prev, close float64
	}{
		{"2026-11-26", 10, 11},
		{"2026-11-27", 11, 12.1},
		{"2026-12-01", 12.1, 13.31},
	} {
		raw, _ := json.Marshal([]market.TDXDailyRow{
			{Date: item.day, Market: "sh", Code: "600519", Name: "样本甲", PrevClose: item.prev, Open: item.close, High: item.close, Low: item.close, Close: item.close, Volume: 10000, AmountYuan: 10000 * item.close},
		})
		if err := (resolve.RawCache{Store: store}).Keep(t.Context(), "tdx.day", item.day, "rows", raw); err != nil {
			t.Fatal(err)
		}
	}
	clk := testkit.ResolveClock(testkit.At("2026-12-01 20:00"), testkit.Calendar{})
	p, err := (AnomalySource{HistoryDB: path}).costMatrixWithClock(resolve.WithOffline(t.Context()), clk, ReviewInput{
		Codes:   []string{"sh600519"},
		Anchors: []string{"2026-12-01"},
		Date:    "2026-12-01",
	})
	if err != nil {
		t.Fatal(err)
	}
	requireReviewPacket(t, p)
	rows := p.Data.CurrentState.(map[string]any)["rows"].([]map[string]any)
	if len(rows) != 1 {
		t.Fatalf("rows=%d", len(rows))
	}
	if rows[0]["pct_3d"] != nil || rows[0]["amount_3d"] != nil {
		t.Fatalf("missing trading day 2026-11-30 must null out pct_3d and amount_3d, got %+v", rows[0])
	}
	joinedGaps := strings.Join(p.Data.Gaps, " | ")
	if !strings.Contains(joinedGaps, "2026-11-30") {
		t.Fatalf("expected missing trading day 2026-11-30 in gaps, got %v", p.Data.Gaps)
	}
}

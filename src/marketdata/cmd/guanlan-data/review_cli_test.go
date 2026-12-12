package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/lhb"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/minute"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/quotes"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tidwall/gjson"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestReviewOutputFormatsAndGlobalOffline(t *testing.T) {
	for _, format := range []string{"json", "md", "csv"} {
		t.Run(format, func(t *testing.T) {
			var out, stderr bytes.Buffer
			if err := run(t.Context(), []string{"cost-matrix", "--codes", "invalid", "--offline", "--format", format}, &out, &stderr); err != nil {
				t.Fatal(err)
			}
			switch format {
			case "json":
				if err := contract.ValidatePacket(out.Bytes()); err != nil {
					t.Fatal(err)
				}
			case "md":
				if !strings.Contains(out.String(), "cost_matrix") {
					t.Fatal(out.String())
				}
			case "csv":
				if _, err := csv.NewReader(&out).ReadAll(); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
	var out, stderr bytes.Buffer
	if err := run(t.Context(), []string{"cost-matrix", "--format", "xml"}, &out, &stderr); err == nil || out.Len() != 0 {
		t.Fatalf("invalid format: %v %s", err, out.String())
	}
}

type reviewOfflineTransport struct{ calls *atomic.Int32 }

func (r reviewOfflineTransport) RoundTrip(*http.Request) (*http.Response, error) {
	r.calls.Add(1)
	return nil, fmt.Errorf("offline CLI must not request network")
}

func TestReviewCLIReadOnlySQLiteEndToEnd(t *testing.T) {
	root := t.TempDir()
	t.Setenv("GO_STOCK_ROOT_DIR", root)
	t.Setenv("WB_SNAPSHOT_CONFIG", filepath.Join(root, "missing-snapshot-link.json"))
	path := filepath.Join(root, "stock.db")
	dao, err := gorm.Open(sqlite.New(sqlite.Config{DriverName: "sqlite", DSN: path}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	db, err := dao.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	for _, statement := range []string{
		`CREATE TABLE stock_groups(id INTEGER PRIMARY KEY,name TEXT,deleted_at DATETIME)`,
		`CREATE TABLE group_stock_info(id INTEGER PRIMARY KEY,group_id INTEGER,stock_code TEXT,is_del INTEGER,deleted_at DATETIME)`,
		`CREATE TABLE followed_stock(stock_code TEXT,name TEXT,is_del INTEGER,deleted_at DATETIME)`,
		`CREATE TABLE telegraph_list(id INTEGER PRIMARY KEY,source_id TEXT,source TEXT,data_time TEXT,title TEXT,content TEXT,url TEXT,is_red INTEGER,deleted_at DATETIME)`,
		`CREATE TABLE stock_change_history(id INTEGER PRIMARY KEY,change_date TEXT,change_time TEXT,stock_code TEXT,stock_name TEXT,change_type INTEGER,type_name TEXT,volume INTEGER,price REAL,change_rate REAL,amount REAL,industry TEXT,concept TEXT)`,
		`INSERT INTO stock_groups VALUES(1,'算租与IDC暗线',NULL),(2,'华为·封装检测T1',NULL)`,
		`INSERT INTO followed_stock VALUES('sh600519','样本甲',0,NULL),('sz000001','样本乙',0,NULL),('sz000002','删除甲',1,NULL),('sz000003','删除乙',0,'2026-11-01')`,
		`INSERT INTO group_stock_info VALUES(1,1,'sh600519',0,NULL),(2,1,'sz000001',0,NULL),(3,1,'sz000002',0,NULL),(4,1,'sz000003',0,NULL),(5,2,'sh600519',0,NULL),(6,2,'sz000001',0,NULL),(7,2,'sz000004',1,NULL),(8,2,'sz000005',0,'2026-11-01')`,
		`INSERT INTO telegraph_list VALUES(1,'risk','财联社电报','2026-12-01 10:00:00+08:00','样本甲：未与华为合作/解除合同','风险完整原文','https://example.invalid/risk',0,NULL),(2,'ordinary','公司公告','2026-12-01 11:00:00+08:00','  样本甲：召开股东大会  ','  普通公告完整原文  ','https://example.invalid/ordinary',0,NULL),(3,'positive','公司公告','2026-12-01 12:00:00+08:00','样本乙：采购合同','催化完整原文','https://example.invalid/positive',0,NULL)`,
	} {
		if err := dao.Exec(statement).Error; err != nil {
			t.Fatal(err)
		}
	}
	for i, code := range []string{"sh600519", "sz000001", "sz000002"} {
		if err := dao.Exec(`INSERT INTO stock_change_history VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`, i+1, "2026-12-01", "10:05:00", code, "样本", 8201, "火箭发射", 100, 11, 10, 110000, "半导体", "").Error; err != nil {
			t.Fatal(err)
		}
	}
	store := resolve.NewGormStore(func() *gorm.DB { return dao })
	put := func(dataset, subject, day, basis string, value any) {
		t.Helper()
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		if err := store.Put(t.Context(), resolve.Record{Key: resolve.Key{Dataset: dataset, Subject: subject, Date: day}, Payload: raw, Basis: basis, Status: contract.StatusOK, Provider: "fixture", AsOf: day + " 15:00:00", FetchedAt: day + " 18:00:00", Finalized: true}); err != nil {
			t.Fatal(err)
		}
	}
	for _, day := range []string{"2026-11-26", "2026-11-27", "2026-11-30", "2026-12-01"} {
		bars := []market.TDXDailyRow{}
		for _, code := range []string{"sh600519", "sz000001"} {
			bars = append(bars, market.TDXDailyRow{Date: day, Market: code[:2], Code: code[2:], Name: "样本", Open: 10, High: 12, Low: 10, Close: 11, PrevClose: 10, Volume: 10000, AmountYuan: 110000})
		}
		raw, _ := json.Marshal(bars)
		if err := (resolve.RawCache{Store: store}).Keep(t.Context(), "tdx.day", day, "rows", raw); err != nil {
			t.Fatal(err)
		}
	}
	p64 := func(v float64) *float64 { return &v }
	put(quotes.DatasetID, "", "2026-12-01", quotes.Basis, market.MarketQuotes{AsOf: "2026-12-01 15:00:00", Universe: 1, Provider: quotes.SourceTencent, Rows: []market.MarketSnapshotRow{{Code: "sh600519", Name: "样本甲", AsOf: "2026-12-01 15:00:00", Price: p64(11), Open: p64(10), High: p64(12), Low: p64(10), PreClose: p64(10), ChangePct: p64(10), PE: p64(15), Volume: p64(100), Amount: p64(110000), Turnover: p64(2), TotalMV: p64(1e9), FloatMV: p64(5e8)}}})
	series := market.MinuteSeries{Code: "sh000001", PreClose: 10}
	bounds := market.TradingSessionBounds()
	for _, day := range []string{"2026-11-27", "2026-11-30", "2026-12-01"} {
		for m := bounds.Open; m <= bounds.Close; m++ {
			if m > bounds.MorningClose && m <= bounds.AfternoonOpen {
				continue
			}
			series.Rows = append(series.Rows, market.MinuteRow{Date: day, Time: fmt.Sprintf("%02d:%02d", m/60, m%60), Price: 11, Volume: p64(10), Amount: p64(11000)})
		}
	}
	put(minute.DatasetID, series.Code, "2026-12-01", minute.Basis, series)
	native, err := os.ReadFile("../../datasets/minute/testdata/tdx_history_002261_20261203.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := (resolve.RawCache{Store: store}).Keep(t.Context(), minute.SourceTDXHistory, "2026-12-03", "sz002261", native); err != nil {
		t.Fatal(err)
	}
	put(lhb.DatasetID, "", "2026-11-26", strings.TrimSuffix(lhb.Basis, "+code-v2"), lhb.DailySnapshot{Date: "2026-11-26", Provider: lhb.SourceEastmoney, Rows: []lhb.Row{{Code: "600519", Name: "样本甲", TradeDate: "2026-11-26", NetBuy: p64(60)}}})
	put("board.constituents", "BK0475", "2026-11-26", "eastmoney-bk-constituents-v1", market.BKConstituentsFetch{Code: "BK0475", Total: 1, State: contract.StatusOK, AsOf: "2026-11-26 15:00:00", Rows: []market.BKConstituentStock{{Code: "600519", Name: "样本甲", Price: 999}}})
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	useFixtureArchive(t, path)
	var calls atomic.Int32
	transport := reviewOfflineTransport{&calls}
	t.Cleanup(market.UseSourceGetter(func(context.Context, string, string) ([]byte, error) {
		calls.Add(1)
		return nil, fmt.Errorf("unexpected network")
	}, transport))
	oldTransport := http.DefaultClient.Transport
	http.DefaultClient.Transport = transport
	t.Cleanup(func() { http.DefaultClient.Transport = oldTransport })
	oldCalendar := market.TradingDayLookup
	market.TradingDayLookup = func(at time.Time) (bool, string, error) {
		return at.Weekday() != time.Saturday && at.Weekday() != time.Sunday, "", nil
	}
	t.Cleanup(func() { market.TradingDayLookup = oldCalendar; market.ClearCalendarFailure() })
	market.ClearCalendarFailure()
	cases := [][]string{
		{"anomaly-process", "--view", "board_resonance", "--date", "2026-12-01"},
		{"minute-sparks", "--code", "sh000001"},
		{"historical-bars", "--code", "sh000001", "--period", "5m", "--start-date", "2026-12-01", "--end-date", "2026-12-01"},
		{"history", "bars", "--code", "sz002261", "--period", "minute", "--from", "2026-12-03", "--to", "2026-12-03", "--time", "10:30"},
		{"lhb", "--date", "2026-11-26"},
		{"board-members", "--code", "BK0475"},
		{"cost-matrix", "--group", "华为·封装检测T1", "--anchors", "2026-11-27,2026-11-30,2026-12-01", "--date", "2026-12-01"},
		{"catalysts", "--group", "算租与IDC暗线", "--days", "7", "--date", "2026-12-01"},
		{"stock-screener", "--code", "sh600519", "--expr", "C > 0", "--date", "2026-12-01"},
	}
	for _, args := range cases {
		t.Run(args[0], func(t *testing.T) {
			var out, stderr bytes.Buffer
			if err := run(t.Context(), append(args, "--offline"), &out, &stderr); err != nil {
				t.Fatalf("%v: %s", err, &stderr)
			}
			if err := contract.ValidatePacket(out.Bytes()); err != nil {
				t.Fatal(err)
			}
			p := gjson.ParseBytes(out.Bytes())
			if args[0] == "historical-bars" {
				if p.Get("status").String() != contract.StatusUnavailable || p.Get("data").Type != gjson.Null || p.Get("errors.configuration").String() == "" {
					t.Fatalf("5m requires the frozen archive: %s", &out)
				}
				return
			}
			if p.Get("status").String() == contract.StatusUnavailable || !p.Get("data.current_state").IsObject() {
				t.Fatalf("no offline facts: %s", &out)
			}
			switch args[0] {
			case "history":
				if p.Get("data.current_state.rows.#").Int() != 60 || p.Get("data.current_state.rows.59.0").String() != "10:30:00" {
					t.Fatalf("missing native cutoff rows: %s", &out)
				}
				for _, format := range []string{"json", "md", "csv"} {
					out.Reset()
					render := append(append([]string{}, args...), "--offline", "--format", format, "--fields", "time,price")
					if err := run(t.Context(), render, &out, &stderr); err != nil {
						t.Fatal(err)
					}
					if !strings.Contains(out.String(), "10:30:00") || strings.Contains(out.String(), "10:31:00") {
						t.Fatalf("%s lost cutoff rows: %s", format, &out)
					}
					if format == "csv" {
						records, err := csv.NewReader(strings.NewReader(out.String())).ReadAll()
						if err != nil || len(records) != 62 {
							t.Fatalf("invalid 60-row CSV: %d records, %v", len(records), err)
						}
					}
				}
			case "cost-matrix":
				rows := p.Get("data.current_state.rows").Array()
				if len(rows) != 2 {
					t.Fatalf("active group: %s", &out)
				}
				for _, row := range rows {
					if row.Get("code").String() == "sz000001" && (!strings.Contains(row.Raw, `"total_mv":null`) || !strings.Contains(row.Raw, `"turnover":null`)) {
						t.Fatalf("invented quote: %s", row.Raw)
					}
				}
			case "catalysts":
				risk, ordinary := false, false
				for _, row := range p.Get("data.current_state.rows").Array() {
					if row.Get("source_id").String() == "risk" {
						risk = row.Get("risk_flags.#").Int() == 2
					}
					if row.Get("source_id").String() == "ordinary" {
						ordinary = row.Get("title").String() == "  样本甲：召开股东大会  " && row.Get("content").String() == "  普通公告完整原文  " && row.Get("source").String() == "公司公告" && row.Get("time").String() == "2026-12-01 11:00:00"
					}
				}
				if !risk || !ordinary {
					t.Fatalf("raw items or risk flags lost: %s", &out)
				}
			case "stock-screener":
				if p.Get("data.current_state.hits.0.vwap").Float() != 11 || p.Get("data.current_state.hits.0.total_mv").Float() != 1e9 {
					t.Fatalf("projection=%s", &out)
				}
			}
			if args[0] == "cost-matrix" || args[0] == "catalysts" {
				for _, format := range []string{"md", "csv"} {
					out.Reset()
					if err := run(t.Context(), append(append([]string{}, args...), "--offline", "--format", format), &out, &stderr); err != nil {
						t.Fatal(err)
					}
					if format == "csv" {
						if records, err := csv.NewReader(strings.NewReader(out.String())).ReadAll(); err != nil || len(records) < 4 {
							t.Fatalf("invalid full CSV: %v %s", err, &out)
						}
					}
					if args[0] == "catalysts" && (!strings.Contains(out.String(), "未与华为合作") || !strings.Contains(out.String(), "  样本甲：召开股东大会  ")) {
						t.Fatalf("%s lost raw items: %s", format, &out)
					}
				}
			}
		})
	}
	if calls.Load() != 0 {
		t.Fatalf("network calls=%d", calls.Load())
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if sha256.Sum256(before) != sha256.Sum256(after) {
		t.Fatal("CLI modified read-only database")
	}
}

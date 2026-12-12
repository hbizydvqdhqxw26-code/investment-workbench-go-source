package capability

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
)

// emBody 按东财 RPT_FUTU_NET_POSITION 的形状拼一份响应；rows 按交易日降序给出（与接口一致）。
func emBody(rows ...string) string {
	return `{"success":true,"message":"ok","result":{"data":[` + strings.Join(rows, ",") + `]}}`
}

func emRow(date string, net int64, basis string) string {
	return fmt.Sprintf(`{"TRADE_DATE":"%s 00:00:00","SETTLE_PRICE":3900.2,"TOTAL_LONG_POSITION":100,"LP_CHANGE_TOTAL":5,`+
		`"TOTAL_SHORT_POSITION":%d,"SP_CHANGE_TOTAL":-3,"NET_POSITION":%d,"CLOSE_PRICE":3910.5,"CLOSE_PRICE_CHANGE":0.4,"BASIS":%s}`,
		date, 100-net, net, basis)
}

// futuresArchiveDB 建一张与桌面 stock.db 相同列、相同唯一键的表（独立 archive.db 另有两列现货来源）。
func futuresArchiveDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "stock.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(`CREATE TABLE futures_position_daily (id INTEGER PRIMARY KEY, variety TEXT, contract TEXT, trade_date TEXT,
		source TEXT, settle_price REAL, long_position INTEGER, long_change INTEGER, short_position INTEGER, short_change INTEGER,
		net_position INTEGER, index_close REAL, index_change REAL, basis REAL, main_observed BOOLEAN,
		first_seen_at DATETIME, updated_at DATETIME);
		CREATE UNIQUE INDEX idx_futures_position_daily_key ON futures_position_daily(contract, trade_date)`); err != nil {
		t.Fatal(err)
	}
	return db
}

type archivedFutures struct {
	variety, firstSeen string
	main               bool
	net                sql.NullInt64
	indexClose, basis  sql.NullFloat64
}

func readArchivedFutures(t *testing.T, db *sql.DB, contract, date string) archivedFutures {
	t.Helper()
	var r archivedFutures
	if err := db.QueryRow(`SELECT variety, first_seen_at, main_observed, net_position, index_close, basis
		FROM futures_position_daily WHERE contract = ? AND trade_date = ?`, contract, date).
		Scan(&r.variety, &r.firstSeen, &r.main, &r.net, &r.indexClose, &r.basis); err != nil {
		t.Fatalf("%s %s: %v", contract, date, err)
	}
	return r
}

func onlyIF(contract string) func(context.Context, string) (string, error) {
	return func(_ context.Context, v string) (string, error) {
		if v == "IF" {
			return contract, nil
		}
		return "", errors.New("源未标主力")
	}
}

func parsedBody(body *string) func(context.Context, string, int) ([]market.FuturesNetPosition, error) {
	return func(_ context.Context, contract string, days int) ([]market.FuturesNetPosition, error) {
		if contract != "IF2612" || days != 30 {
			return nil, fmt.Errorf("意外的请求 %s %d", contract, days)
		}
		return market.ParseEastMoneyNetPosition(*body)
	}
}

func TestParseEastMoneyNetPositionKeepsMissingAsNil(t *testing.T) {
	body := emBody(emRow("2026-11-13", -20, "null"), emRow("2026-11-12", -10, "-12.5"))
	records, err := market.ParseEastMoneyNetPosition(body)
	if err != nil {
		t.Fatalf("解析失败：%v", err)
	}
	if len(records) != 2 || records[0].TradeDate != "2026-11-12" || records[1].TradeDate != "2026-11-13" {
		t.Fatalf("应按交易日升序返回两行，实际 %+v", records)
	}
	if records[0].Basis == nil || *records[0].Basis != -12.5 || records[1].Basis != nil {
		t.Fatalf("基差应原样保留，源给 null 不能变成 0：%+v", records)
	}
	for name, bad := range map[string]string{
		"不成功": `{"success":false,"message":"no"}`, "非 JSON": `<html>`, "坏日期": emBody(`{"TRADE_DATE":"bad","NET_POSITION":1}`),
	} {
		if _, err := market.ParseEastMoneyNetPosition(bad); err == nil {
			t.Errorf("%s 的响应应报错", name)
		}
	}
}

func TestArchiveFuturesPositionsUpsertsAndMarksMain(t *testing.T) {
	db := futuresArchiveDB(t)
	first := time.Date(2026, 11, 12, 20, 40, 0, 0, market.TradingLocation)
	body := emBody(emRow("2026-11-12", -10, "-12.5"), emRow("2026-11-11", -8, "-11"))
	res := archiveFuturesPositions(t.Context(), db, first, 30, onlyIF("if2612"), parsedBody(&body))
	if res.Rows["IF"] != 2 || res.Latest["IF"] != "2026-11-12" || res.Contract["IF"] != "IF2612" {
		t.Fatalf("IF 应写入 2 行，实际 %+v", res)
	}
	for _, v := range []string{"IH", "IC", "IM"} {
		if !strings.Contains(res.Errors[v], "主力合约") {
			t.Fatalf("%s 定位不到主力合约应报错且不归档，实际 %q", v, res.Errors[v])
		}
	}
	latest := readArchivedFutures(t, db, "IF2612", "2026-11-12")
	if latest.variety != "IF" || !latest.main || latest.net.Int64 != -10 {
		t.Fatalf("最新交易日行应标主力且净持仓 -10，实际 %+v", latest)
	}
	if older := readArchivedFutures(t, db, "IF2612", "2026-11-11"); older.main {
		t.Fatal("回补得到的旧日行不应声称当日为主力")
	}

	// 第二天：同一合约，新增 11-13；11-12 的值被修订，基差变成缺失。
	second := first.AddDate(0, 0, 1)
	body = emBody(emRow("2026-11-13", -15, "-9"), emRow("2026-11-12", -11, "null"), emRow("2026-11-11", -8, "-11"))
	res = archiveFuturesPositions(t.Context(), db, second, 30, onlyIF("IF2612"), parsedBody(&body))
	if res.Rows["IF"] != 3 {
		t.Fatalf("第二次应写入或更新 3 行，实际 %+v", res)
	}
	revised := readArchivedFutures(t, db, "IF2612", "2026-11-12")
	if !revised.main || revised.net.Int64 != -11 || revised.basis.Valid {
		t.Fatalf("主力标记不回退，数值以最新一次为准（净持仓 -11、基差缺失），实际 %+v", revised)
	}
	if revised.firstSeen != first.Format(time.RFC3339) {
		t.Fatalf("first_seen_at 应保留第一次取到的时刻，实际 %q", revised.firstSeen)
	}
	var count int
	if err := db.QueryRow(`SELECT count(*) FROM futures_position_daily`).Scan(&count); err != nil || count != 3 {
		t.Fatalf("同一合约同一交易日只应有一行，共应 3 行，实际 %d %v", count, err)
	}
}

func TestArchiveFuturesPositionsKeepsOtherVarietiesSpotAndReportsPerVariety(t *testing.T) {
	db := futuresArchiveDB(t)
	if _, err := db.Exec(`INSERT INTO futures_position_daily (variety, contract, trade_date, index_close, basis, first_seen_at)
		VALUES ('IM','IM2612','2026-11-12',5812.3,51.3,'2026-11-12T20:00:00+08:00')`); err != nil {
		t.Fatal(err)
	}
	contracts := map[string]string{"IF": "IF2612", "IH": "IH2612", "IC": "IC2612", "IM": "IM2612"}
	fetch := func(_ context.Context, contract string, _ int) ([]market.FuturesNetPosition, error) {
		switch contract {
		case "IH2612":
			return nil, errors.New("超时")
		case "IC2612":
			return nil, errors.New("东财没有返回数据")
		}
		return market.ParseEastMoneyNetPosition(emBody(emRow("2026-11-12", -1, "1")))
	}
	main := func(_ context.Context, v string) (string, error) { return contracts[v], nil }
	res := archiveFuturesPositions(t.Context(), db, time.Date(2026, 11, 12, 21, 0, 0, 0, market.TradingLocation), 10, main, fetch)
	if res.Rows["IF"] != 1 || res.Rows["IM"] != 1 {
		t.Fatalf("IF、IM 应各写 1 行，实际 %+v", res)
	}
	if !strings.Contains(res.Errors["IH"], "超时") || !strings.Contains(res.Errors["IC"], "没有返回数据") {
		t.Fatalf("IH、IC 应分别报取数失败与无数据，实际 %+v", res.Errors)
	}
	im := readArchivedFutures(t, db, "IM2612", "2026-11-12")
	if im.indexClose.Float64 != 5812.3 || im.basis.Float64 != 51.3 || im.net.Int64 != -1 || im.firstSeen != "2026-11-12T20:00:00+08:00" {
		t.Fatalf("IM 应更新持仓，保留已按中证1000补好的现货与基差，不写东财附带的沪深300：%+v", im)
	}
	if fresh := readArchivedFutures(t, db, "IF2612", "2026-11-12"); fresh.indexClose.Float64 != 3910.5 || fresh.basis.Float64 != 1 {
		t.Fatalf("IF 的现货就是沪深300，应写入：%+v", fresh)
	}
}

func TestArchiveFuturesPositionsRejectsMismatchedMainContract(t *testing.T) {
	db := futuresArchiveDB(t)
	main := func(context.Context, string) (string, error) { return "IF2612", nil }
	fetch := func(context.Context, string, int) ([]market.FuturesNetPosition, error) {
		return market.ParseEastMoneyNetPosition(emBody(emRow("2026-11-12", -1, "1")))
	}
	res := archiveFuturesPositions(t.Context(), db, time.Time{}, 10, main, fetch)
	if len(res.Rows) != 1 || res.Rows["IF"] != 1 || !strings.Contains(res.Errors["IH"], "与品种不符") {
		t.Fatalf("源把别的品种合约标成主力时不能归档：%+v", res)
	}
}

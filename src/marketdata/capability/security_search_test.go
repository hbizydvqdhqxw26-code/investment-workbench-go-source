package capability

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/universe"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/securitycatalog"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestSecuritySearchReadsSharedDirectoryWithoutWriting(t *testing.T) {
	path := filepath.Join(t.TempDir(), "stock.db")
	dao, err := gorm.Open(sqlite.New(sqlite.Config{DriverName: "sqlite", DSN: path}))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := dao.DB()
	if err != nil {
		t.Fatal(err)
	}
	if err := dao.AutoMigrate(&securitycatalog.StockBasic{}, &securitycatalog.IndexBasic{}, &securitycatalog.StockInfoHK{},
		&securitycatalog.StockInfoUS{}, &securitycatalog.AllStockInfo{}, &securitycatalog.FundBasic{}); err != nil {
		t.Fatal(err)
	}
	for _, row := range []any{
		&securitycatalog.StockBasic{TsCode: "000001.SZ", Name: "平安银行", Market: "SZ"},
		&securitycatalog.IndexBasic{TsCode: "000001.SH", Name: "上证指数", Market: "SSE"},
		&securitycatalog.StockInfoHK{Code: "00700.HK", Name: "腾讯控股"},
		&securitycatalog.FundBasic{Code: "513310", Name: "中韩半导体ETF"},
	} {
		if err := dao.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	source := AnomalySource{HistoryDB: path}
	for _, tc := range []struct{ query, want, status string }{
		{"sh000001", `"code":"sh000001"`, "ok"},
		{"sz000001", `"code":"sz000001"`, "ok"},
		{"腾讯", `"symbol":"hk00700"`, "ok"},
		{"513310.SH", `"code":"sh513310"`, "ok"},
		{"无此证券", `"current_state":[]`, "empty"},
	} {
		p := source.SecuritySearch(t.Context(), SecuritySearchInput{Query: tc.query})
		result, err := p.JSON()
		if err != nil || p.Status != tc.status || p.FetchedAt == nil || p.AsOf != nil || !bytes.Contains(result, []byte(tc.want)) {
			t.Fatalf("%s = %s, %v", tc.query, result, err)
		}
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("read-only security query changed the SQLite file: %v", err)
	}
}

// 没有本机证券目录（独立取数）：A 股查在线证券名单，指数查内置目录；名单取不到时给结构化缺口。
func TestSecuritySearchWithoutLocalCatalogUsesOnlineUniverse(t *testing.T) {
	clk := testkit.ResolveClock(testkit.At("2026-12-04 10:00"), testkit.Calendar{})
	list := []market.UniverseSecurity{{Code: "600519", Market: "sh", Name: "贵州茅台"}, {Code: "000001", Market: "sz", Name: "平安银行"}, {Code: "920001", Market: "bj"}}
	for i := 1000; i < 3000; i++ { // 名单要沪深京齐全、≥ 4000 只才算完整
		list = append(list, market.UniverseSecurity{Code: fmt.Sprintf("60%04d", i), Market: "sh"}, market.UniverseSecurity{Code: fmt.Sprintf("00%04d", i), Market: "sz"})
	}
	t.Cleanup(universe.Use(universe.NewResolver(clk, resolve.NewMemStore(), func(context.Context, string) ([]market.UniverseSecurity, error) {
		return list, nil
	})))
	for query, want := range map[string]string{"茅台": `"code":"sh600519"`, "000001.SZ": `"code":"sz000001"`, "上证指数": `"code":"sh000001"`} {
		packet := (AnomalySource{}).SecuritySearch(t.Context(), SecuritySearchInput{Query: query})
		body, err := packet.JSON()
		if err != nil || packet.Status != "ok" || !bytes.Contains(body, []byte(want)) {
			t.Fatalf("%s = %s, %v", query, body, err)
		}
	}
	// 名单只有代码没有名称（扶摇快照）：按名称查给缺口，按代码查照常。
	nameless := make([]market.UniverseSecurity, len(list))
	for i, item := range list {
		nameless[i] = market.UniverseSecurity{Code: item.Code, Market: item.Market, Name: item.Market + item.Code} // 扶摇缺名称时填代码
	}
	t.Cleanup(universe.Use(universe.NewResolver(clk, resolve.NewMemStore(), func(context.Context, string) ([]market.UniverseSecurity, error) {
		return nameless, nil
	})))
	if packet := (AnomalySource{}).SecuritySearch(t.Context(), SecuritySearchInput{Query: "茅台"}); packet.Status != "unavailable" ||
		!strings.Contains(packet.Errors["证券名单"], "不含证券名称") {
		t.Fatalf("无名称名单按名称查应给缺口而不是 empty: %+v", packet)
	}
	if packet := (AnomalySource{}).SecuritySearch(t.Context(), SecuritySearchInput{Query: "600519"}); packet.Status != "ok" {
		t.Fatalf("无名称名单按代码查应可用: %+v", packet)
	}
	t.Cleanup(universe.Use(universe.NewResolver(clk, resolve.NewMemStore(), func(context.Context, string) ([]market.UniverseSecurity, error) {
		return nil, errors.New("offline")
	})))
	if packet := (AnomalySource{}).SecuritySearch(t.Context(), SecuritySearchInput{Query: "茅台"}); packet.Status != "unavailable" || packet.Errors["证券名单"] == "" {
		t.Fatalf("名单取不到时应给缺口: %+v", packet)
	}
}

func TestSecuritySearchUsesKnownIndicesWhenIndexTableIsEmpty(t *testing.T) {
	path := filepath.Join(t.TempDir(), "stock.db")
	dao, err := gorm.Open(sqlite.New(sqlite.Config{DriverName: "sqlite", DSN: path}))
	if err != nil {
		t.Fatal(err)
	}
	if err := dao.AutoMigrate(&securitycatalog.StockBasic{}, &securitycatalog.IndexBasic{}, &securitycatalog.StockInfoHK{},
		&securitycatalog.StockInfoUS{}, &securitycatalog.AllStockInfo{}, &securitycatalog.FundBasic{}); err != nil {
		t.Fatal(err)
	}
	raw, err := dao.DB()
	if err != nil {
		t.Fatal(err)
	}
	if err := dao.Create(&securitycatalog.StockBasic{TsCode: "510760.SH", Name: "上证指数ETF国泰", Market: "SH"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{"上证指数", "sh000001"} {
		packet := (AnomalySource{HistoryDB: path}).SecuritySearch(t.Context(), SecuritySearchInput{Query: query, Limit: 1})
		body, err := packet.JSON()
		if err != nil || packet.Status != "ok" || !bytes.Contains(body, []byte(`"code":"sh000001"`)) || !bytes.Contains(body, []byte(`"name":"上证指数"`)) {
			t.Fatalf("%s = %s, %v", query, body, err)
		}
	}
}

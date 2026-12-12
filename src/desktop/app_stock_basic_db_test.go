package main

// 基础信息同步与全市场表安全替换测试：
//  1. CheckStockBaseInfo 仅走本机通达信增量 upsert（a + hkus），不发旧 go-stock HTTP 请求、不清空已有表；
//  2. replaceStockTable 插入失败事务回滚、旧表 ≥1000 触发 50% 骤降守卫、小表放行、整表替换生效；
//  3. collectAllStocks 分页拼接：任一页为空/非 2xx 整批作废，且汇总真实响应字节数与 code。

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"go-stock/backend/data"
	"go-stock/backend/db"
	"go-stock/backend/models"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

func stockBasicTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "stock-basic-test.db")
	previous := db.Dao
	conn, err := gorm.Open(sqlite.New(sqlite.Config{DriverName: "sqlite", DSN: path}),
		&gorm.Config{Logger: gormlogger.Default.LogMode(gormlogger.Silent)})
	if err != nil {
		t.Fatalf("打开测试库失败：%v", err)
	}
	if err := conn.AutoMigrate(&data.StockBasic{}, &models.StockInfoHK{}, &models.StockInfoUS{}, &models.AllStockInfo{}); err != nil {
		t.Fatalf("建表失败：%v", err)
	}
	db.Dao = conn
	t.Cleanup(func() {
		if sqlDB, err := conn.DB(); err == nil {
			_ = sqlDB.Close()
		}
		db.Dao = previous
	})
	return conn
}

type calledRecord struct {
	mu  sync.Mutex
	got []string
}

func (c *calledRecord) add(name string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.got = append(c.got, name)
}

func (c *calledRecord) snapshot() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.got...)
}

func (c *calledRecord) waitFor(n int, timeout time.Duration) []string {
	deadline := time.Now().Add(timeout)
	for {
		got := c.snapshot()
		if len(got) >= n || time.Now().After(deadline) {
			return got
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func seedBasics(t *testing.T, conn *gorm.DB) map[string][]string {
	t.Helper()
	if err := conn.CreateInBatches(&[]data.StockBasic{
		{TsCode: "000001.SZ", Symbol: "000001", Name: "平安银行", Origin: data.OriginJSON},
		{TsCode: "600000.SH", Symbol: "600000", Name: "浦发银行", Origin: data.OriginJSON},
	}, 10).Error; err != nil {
		t.Fatalf("种子 stock_basic 失败：%v", err)
	}
	if err := conn.CreateInBatches(&[]models.StockInfoHK{
		{Code: "00700", Name: "腾讯控股", Origin: data.OriginJSON},
		{Code: "09988", Name: "阿里巴巴-W", Origin: data.OriginJSON},
	}, 10).Error; err != nil {
		t.Fatalf("种子 stock_base_info_hk 失败：%v", err)
	}
	if err := conn.CreateInBatches(&[]models.StockInfoUS{
		{Code: "AAPL", Name: "Apple Inc.", Origin: data.OriginJSON},
		{Code: "MSFT", Name: "Microsoft Corp.", Origin: data.OriginJSON},
	}, 10).Error; err != nil {
		t.Fatalf("种子 stock_base_info_us 失败：%v", err)
	}
	return snapshotBasics(t, conn)
}

func snapshotBasics(t *testing.T, conn *gorm.DB) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	var basic []data.StockBasic
	if err := conn.Order("id").Find(&basic).Error; err != nil {
		t.Fatalf("读 stock_basic 失败：%v", err)
	}
	for _, r := range basic {
		out["stock_basic"] = append(out["stock_basic"], r.TsCode+"|"+r.Name)
	}
	var hk []models.StockInfoHK
	if err := conn.Order("id").Find(&hk).Error; err != nil {
		t.Fatalf("读 stock_base_info_hk 失败：%v", err)
	}
	for _, r := range hk {
		out["stock_base_info_hk"] = append(out["stock_base_info_hk"], r.Code+"|"+r.Name)
	}
	var us []models.StockInfoUS
	if err := conn.Order("id").Find(&us).Error; err != nil {
		t.Fatalf("读 stock_base_info_us 失败：%v", err)
	}
	for _, r := range us {
		out["stock_base_info_us"] = append(out["stock_base_info_us"], r.Code+"|"+r.Name)
	}
	return out
}

func assertSnapshot(t *testing.T, conn *gorm.DB, want map[string][]string) {
	t.Helper()
	got := snapshotBasics(t, conn)
	for table, rows := range want {
		gotRows := got[table]
		if len(gotRows) != len(rows) {
			t.Fatalf("%s 行数变了：想 %d 行 %v，实际 %d 行 %v", table, len(rows), rows, len(gotRows), gotRows)
		}
		for i := range rows {
			if gotRows[i] != rows[i] {
				t.Fatalf("%s 第 %d 行变了：想 %q，实际 %q", table, i+1, rows[i], gotRows[i])
			}
		}
	}
}

// 自主运行：CheckStockBaseInfo 不请求旧 go-stock fork HTTP，直接触发通达信增量校准且保留老用户表数据。
func TestCheckStockBaseInfoUsesLocalTdxSyncWithoutClearingTables(t *testing.T) {
	conn := stockBasicTestDB(t)
	before := seedBasics(t, conn)

	oldA, oldHKUS := tdxSyncAStock, tdxSyncHKUSStock
	called := &calledRecord{}
	tdxSyncAStock = func(*App) { called.add("a") }
	tdxSyncHKUSStock = func(*App) { called.add("hkus") }
	t.Cleanup(func() {
		tdxSyncAStock, tdxSyncHKUSStock = oldA, oldHKUS
	})

	(&App{}).CheckStockBaseInfo(context.Background())

	assertSnapshot(t, conn, before)
	got := called.waitFor(2, 2*time.Second)
	if len(got) != 2 {
		t.Fatalf("应触发通达信增量校准（a + hkus 各一次），实际 %v", got)
	}
}

// 插入失败（主键冲突）：Delete 必须一起回滚，旧数据一行不少。
func TestReplaceStockTableRollsBackOnInsertError(t *testing.T) {
	conn := stockBasicTestDB(t)
	before := seedBasics(t, conn)

	rows := []data.StockBasic{
		{TsCode: "000001.SZ", Name: "重复主键一"},
		{TsCode: "000002.SZ", Name: "重复主键二"},
	}
	rows[0].ID = 1
	rows[1].ID = 1

	if err := replaceStockTable("stock_basic", sourceMeta{URL: "测试用例"}, rows); err == nil {
		t.Fatal("主键冲突时应返回错误")
	}
	assertSnapshot(t, conn, before)
}

// 条数骤降：旧 5000 行时，新 2500 行（正好一半）放行，2499 行拒绝。
func TestReplaceStockTableRejectsShrunkRows(t *testing.T) {
	cases := []struct {
		name    string
		newRows int
		ok      bool
	}{
		{"正好一半放行", 2500, true},
		{"少一行拒绝", 2499, false},
		{"只剩一成拒绝", 500, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			conn := stockBasicTestDB(t)
			old := make([]data.StockBasic, 5000)
			for i := range old {
				old[i] = data.StockBasic{TsCode: fmt.Sprintf("%06d.SZ", i), Name: "旧数据"}
			}
			if err := conn.CreateInBatches(&old, 500).Error; err != nil {
				t.Fatalf("造旧数据失败：%v", err)
			}
			before := snapshotBasics(t, conn)

			rows := make([]data.StockBasic, c.newRows)
			for i := range rows {
				rows[i] = data.StockBasic{TsCode: fmt.Sprintf("%06d.SH", i), Name: "新数据"}
			}
			err := replaceStockTable("stock_basic", sourceMeta{URL: "测试源", BodyBytes: 12345, Code: "0"}, rows)

			if c.ok {
				if err != nil {
					t.Fatalf("应放行，实际拒绝：%v", err)
				}
				got := snapshotBasics(t, conn)["stock_basic"]
				if len(got) != c.newRows {
					t.Fatalf("应替换成 %d 行，实际 %d 行", c.newRows, len(got))
				}
				return
			}
			if err == nil {
				t.Fatal("条数骤降应拒绝替换")
			}
			assertSnapshot(t, conn, before)
		})
	}
}

// 小表不触发骤降门槛：旧 999 行 → 新 1 行照常替换。
func TestReplaceStockTableShrinkGuardSkipsSmallTables(t *testing.T) {
	conn := stockBasicTestDB(t)
	old := make([]data.StockBasic, 999)
	for i := range old {
		old[i] = data.StockBasic{TsCode: fmt.Sprintf("%06d.SZ", i), Name: "旧数据"}
	}
	if err := conn.CreateInBatches(&old, 500).Error; err != nil {
		t.Fatalf("造旧数据失败：%v", err)
	}
	if err := replaceStockTable("stock_basic", sourceMeta{URL: "测试源"}, []data.StockBasic{{TsCode: "000001.SZ", Name: "新数据"}}); err != nil {
		t.Fatalf("小表不该被骤降门槛挡住：%v", err)
	}
	if got := snapshotBasics(t, conn)["stock_basic"]; len(got) != 1 {
		t.Fatalf("应替换成 1 行，实际 %d 行", len(got))
	}
}

// 分页拼接：第一页满、第二页空 = 取数失败，不能只拿第一页替换整表。
func TestCollectAllStocksRejectsTruncatedPages(t *testing.T) {
	pageSize := 2
	full := func() *models.AllStocksResp {
		resp := &models.AllStocksResp{}
		resp.Result.Data = []models.StockInfo{
			{SECUCODE: "000001.SZ"}, {SECUCODE: "600000.SH"},
		}
		return resp
	}
	empty := &models.AllStocksResp{}

	cases := []struct {
		name  string
		fetch func(page int) *models.AllStocksResp
		ok    bool
		want  int
	}{
		{"两页都满、第二页后收工", func(page int) *models.AllStocksResp { return full() }, true, 4},
		{"第二页为空即失败", func(page int) *models.AllStocksResp {
			if page == 2 {
				return empty
			}
			return full()
		}, false, 0},
		{"第一页为空即失败", func(int) *models.AllStocksResp { return empty }, false, 0},
		{"第一页不足一页就收工", func(page int) *models.AllStocksResp {
			resp := &models.AllStocksResp{}
			resp.Result.Data = []models.StockInfo{{SECUCODE: "000001.SZ"}}
			return resp
		}, true, 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, _, err := collectAllStocks(pageSize, c.fetch)
			if c.ok && err != nil {
				t.Fatalf("应成功，实际 %v", err)
			}
			if !c.ok && err == nil {
				t.Fatalf("应失败，实际得到 %d 条：%s", len(got), fmt.Sprint(got))
			}
			if c.ok && len(got) != c.want {
				t.Fatalf("条数不对：想 %d，实际 %d", c.want, len(got))
			}
		})
	}
}

// 取数过程要把每页的传输信息带出来：字节数相加、code 按页记、页数进来源名。
func TestCollectAllStocksCarriesResponseMeta(t *testing.T) {
	pageSize := 2
	page := func(code, bytes, status int) *models.AllStocksResp {
		resp := &models.AllStocksResp{Code: code, BodyBytes: bytes, HTTPStatus: status}
		resp.Result.Data = []models.StockInfo{{SECUCODE: "000001.SZ"}, {SECUCODE: "600000.SH"}}
		return resp
	}
	got, meta, err := collectAllStocks(pageSize, func(p int) *models.AllStocksResp {
		if p == 1 {
			return page(0, 900000, 200)
		}
		return page(0, 334567, 200)
	})
	if err != nil {
		t.Fatalf("两页都正常时应成功：%v", err)
	}
	if len(got) != 4 {
		t.Fatalf("条数不对：%d", len(got))
	}
	if meta.URL != "eastmoney xuangu 1..2 页" {
		t.Fatalf("来源名不对：%q", meta.URL)
	}
	if meta.BodyBytes != 900000+334567 {
		t.Fatalf("字节数应逐页相加，实际 %d", meta.BodyBytes)
	}
	if meta.Code != "0/0" {
		t.Fatalf("code 应按页记下，实际 %q", meta.Code)
	}

	if _, _, err := collectAllStocks(pageSize, func(p int) *models.AllStocksResp {
		return page(0, 1200, 502)
	}); err == nil || !strings.Contains(err.Error(), "HTTP 502") {
		t.Fatalf("非 2xx 应报 HTTP 状态，实际：%v", err)
	}
}

// 条数骤降被拒绝时，日志/错误里的响应信息必须是真实取数得到的，不能是 0 字节、空 code。
func TestAllStockInfoShrinkRefusalCarriesRealResponse(t *testing.T) {
	conn := stockBasicTestDB(t)
	old := make([]models.AllStockInfo, 5000)
	for i := range old {
		old[i] = models.AllStockInfo{SECUCODE: fmt.Sprintf("%06d.SZ", i), SECURITYNAMEABBR: "旧数据"}
	}
	if err := conn.CreateInBatches(&old, 500).Error; err != nil {
		t.Fatalf("造旧数据失败：%v", err)
	}
	before := snapshotBasics(t, conn)

	_, meta, err := collectAllStocks(2, func(page int) *models.AllStocksResp {
		resp := &models.AllStocksResp{Code: 0, BodyBytes: 812345, HTTPStatus: 200}
		if page == 1 {
			resp.Result.Data = []models.StockInfo{{SECUCODE: "000001.SZ"}, {SECUCODE: "600000.SH"}}
			return resp
		}
		resp.BodyBytes = 2345
		resp.Result.Data = []models.StockInfo{{SECUCODE: "000002.SZ"}}
		return resp
	})
	if err != nil {
		t.Fatalf("取数应成功：%v", err)
	}
	if meta.BodyBytes != 812345+2345 {
		t.Fatalf("汇总字节数不对：%d", meta.BodyBytes)
	}

	rows := make([]models.AllStockInfo, 2499)
	for i := range rows {
		rows[i] = models.AllStockInfo{SECUCODE: fmt.Sprintf("%06d.SH", i), SECURITYNAMEABBR: "新数据"}
	}
	err = replaceStockTable("all_stock_info", meta, rows)
	if err == nil {
		t.Fatal("旧 5000 行 → 新 2499 行应拒绝替换")
	}
	msg := err.Error()
	if strings.Contains(msg, "响应 0 字节") || strings.Contains(msg, `code=""`) {
		t.Fatalf("拒绝日志里的响应信息仍是空 meta：%s", msg)
	}
	for _, want := range []string{"响应 814690 字节", `code="0/0"`, "eastmoney xuangu 1..2 页"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("拒绝信息缺 %q：%s", want, msg)
		}
	}
	assertSnapshot(t, conn, before)
}

// 整表替换（all_stock_info）：删除必须真的执行，不撞上 GORM 的 AllowGlobalUpdate=false。
func TestReplaceStockTableReplacesWholeTable(t *testing.T) {
	conn := stockBasicTestDB(t)
	old := []models.AllStockInfo{
		{SECUCODE: "000001.SZ", SECURITYNAMEABBR: "旧一"},
		{SECUCODE: "600000.SH", SECURITYNAMEABBR: "旧二"},
		{SECUCODE: "300750.SZ", SECURITYNAMEABBR: "旧三"},
	}
	if err := conn.CreateInBatches(&old, 10).Error; err != nil {
		t.Fatalf("造 all_stock_info 旧行失败：%v", err)
	}

	rows := []models.AllStockInfo{
		{SECUCODE: "000001.SZ", SECURITYNAMEABBR: "新一"},
		{SECUCODE: "600000.SH", SECURITYNAMEABBR: "新二"},
	}
	if err := replaceStockTable("all_stock_info", sourceMeta{URL: "测试源", BodyBytes: 1024, Code: "0"}, rows); err != nil {
		t.Fatalf("整表替换应成功：%v", err)
	}

	var got []models.AllStockInfo
	if err := conn.Order("id").Find(&got).Error; err != nil {
		t.Fatalf("读 all_stock_info 失败：%v", err)
	}
	if len(got) != len(rows) {
		t.Fatalf("应替换成 %d 行，实际 %d 行", len(rows), len(got))
	}
	for i := range rows {
		if got[i].SECUCODE != rows[i].SECUCODE || got[i].SECURITYNAMEABBR != rows[i].SECURITYNAMEABBR {
			t.Fatalf("第 %d 行不对：想 %q，实际 %q", i+1, rows[i].SECUCODE+"|"+rows[i].SECURITYNAMEABBR,
				got[i].SECUCODE+"|"+got[i].SECURITYNAMEABBR)
		}
	}
}

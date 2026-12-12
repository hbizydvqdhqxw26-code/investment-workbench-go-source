package data

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/pools"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market/egress"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
)

func TestOnlineMetricsPETTMAndTHSPagination(t *testing.T) {
	pages := 0
	t.Cleanup(egress.UseTransport(marketTestTransport(func(req *http.Request) (*http.Response, error) {
		var body string
		switch req.URL.Host {
		case "push2.eastmoney.com":
			fields := "," + req.URL.Query().Get("fields") + ","
			if !strings.Contains(fields, ",f115,") || !strings.Contains(fields, ",f23,") || strings.Contains(fields, ",f9,") {
				t.Fatalf("wrong valuation request: %s", req.URL)
			}
			body = `{"data":{"diff":[{"f12":"603580","f9":801.96,"f114":175.18,"f115":203.57,"f23":5.1},{"f12":"000001","f9":4.57,"f114":5.60,"f23":0.5}]}}`
		case "data.10jqka.com.cn":
			pages++
			q := req.URL.Query()
			page, _ := strconv.Atoi(q.Get("page"))
			if page != pages || q.Get("limit") != "100" || q.Get("date") != "20261130" {
				t.Fatalf("unexpected THS request: %s", req.URL)
			}
			var rows []string
			// 构造 221 行边界，复现 W1 所报总数超过 200 的截断；不冒充真实股票名单。
			for i := (page - 1) * 100; i < min(page*100, 221); i++ {
				rows = append(rows, fmt.Sprintf(`{"code":"%06d"}`, 600000+i))
			}
			body = `{"status_code":0,"data":{"date":"20261130","page":{"total":221},"info":[` + strings.Join(rows, ",") + `]}}`
		default:
			t.Fatalf("unexpected endpoint: %s", req.URL)
		}
		return &http.Response{StatusCode: 200, Request: req, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})))
	api := &OnlineMetricsApi{}
	byCode := map[string]*OnlineMetrics{"603580": {}, "000001": {}}
	api.fillBatchQuoteChunk(byCode, []string{"603580", "000001"})
	if byCode["603580"].PE == nil || *byCode["603580"].PE != 203.57 || byCode["000001"].PE != nil || byCode["000001"].PB == nil || *byCode["000001"].PB != 0.5 {
		t.Fatalf("PE kinds mixed: %+v %+v", byCode["603580"], byCode["000001"])
	}
	rows, err := market.FetchTHSLimitUpRows(t.Context(), market.SourceJSONGet, "20261130")
	if err != nil || pages != 3 || len(rows) != 221 || rows[220].Get("code").String() != "600220" {
		t.Fatalf("truncated THS rows=%d pages=%d err=%v", len(rows), pages, err)
	}
}

func TestOnlineMetricsReadsSharedPoolSnapshot(t *testing.T) {
	const day = "2026-11-30"
	clock := testkit.ResolveClock(testkit.At(day+" 20:00"), testkit.Calendar{})
	store := resolve.NewMemStore()
	t.Cleanup(sources.Use(store))
	t.Cleanup(pools.Use(pools.NewResolver(clock, func(_ context.Context, url, _ string) ([]byte, error) {
		t.Errorf("finalized snapshot unexpectedly requested %s", url)
		return nil, resolve.ErrNotCached
	}, 0)))
	count, breaks, previous, fund := 2, 3, 4, 1e6
	snap := market.PoolSnapshot{Date: "20261130",
		ZT:  []market.PoolStock{{Code: "sh600220", BoardCount: &count, SealFund: &fund, FirstSeal: "09:25:00", LastSeal: "14:00:00", BoardType: "一字板", Reason: "样本"}},
		ZB:  []market.PoolStock{{Code: "sz000001", SealBreaks: &breaks}},
		DT:  []market.PoolStock{{Code: "sz000002"}},
		YZT: []market.PoolStock{{Code: "sh600220", PrevBoard: &previous}},
	}
	body, err := json.Marshal(snap)
	if err != nil {
		t.Fatal(err)
	}
	rec := resolve.Record{Key: resolve.Key{Dataset: pools.DatasetID, Date: day}, Payload: body,
		Basis: pools.Basis, Status: contract.StatusOK, Provider: pools.SourceTHSTDX, Finalized: true}
	if err := store.Put(t.Context(), rec); err != nil {
		t.Fatal(err)
	}
	byCode := map[string]*OnlineMetrics{"600220": {}, "000001": {}, "000002": {}, "000003": {}}
	NewOnlineMetricsApi().fillPools(byCode, day)
	zt := byCode["600220"]
	if zt.BoardCount == nil || *zt.BoardCount != count || zt.SealFund == nil || *zt.SealFund != fund ||
		zt.SealFirst == nil || *zt.SealFirst != "09:25:00" || zt.SealLast == nil || *zt.SealLast != "14:00:00" ||
		zt.Yizi == nil || !*zt.Yizi || zt.LimitReason == nil || *zt.LimitReason != "样本" ||
		zt.ZTYesterday == nil || !*zt.ZTYesterday || zt.PrevBoard == nil || *zt.PrevBoard != previous {
		t.Fatalf("自选表未保留涨停和昨涨停字段: %+v", zt)
	}
	zb, dt, absent := byCode["000001"], byCode["000002"], byCode["000003"]
	if zb.SealBreaks == nil || *zb.SealBreaks != breaks || dt.Damian == nil || !*dt.Damian ||
		absent.BoardCount != nil || absent.ZTYesterday != nil || absent.Damian != nil {
		t.Fatalf("四池成员匹配错误: zb=%+v dt=%+v absent=%+v", zb, dt, absent)
	}
}

// 涨跌停口径回归：对齐 trading/tsys/l2_metrics/marks.py。
// 反例来源（2026-11-05 实测）：
//   - 主板 ST 2026-07-06 起 5%→10%：全窗口 243 个股票日判定不同，绝大多数是 5% 口径下的假炸板
//   - 北交所涨停价向下取整：920096 20261020 等 4 个股票日
//   - 302 号段是创业板：302132 中航成飞两个假炸板日
func TestOMLimitPct(t *testing.T) {
	cases := []struct {
		code, name, date string
		want             int64
	}{
		{"600187", "*ST国中", "2026-07-03", 5},  // 切换日前主板 ST 5%
		{"600187", "*ST国中", "2026-07-06", 10}, // 切换日起 10%
		{"600187", "*ST国中", "2026-11-04", 10},
		{"600187", "国中水务", "2026-11-04", 10},  // 非 ST 主板
		{"300750", "*ST宁德", "2026-11-04", 20}, // 创业板 ST 仍是 20%
		{"688017", "绿的谐波", "2026-11-04", 20},
		{"302132", "中航成飞", "2026-11-04", 20}, // 302 是创业板新号段
		{"920982", "锦波生物", "2026-11-04", 30},
		{"000001", "平安银行", "", 10},
	}
	for _, c := range cases {
		if got := omLimitPct(c.code, c.name, c.date); got != c.want {
			t.Errorf("omLimitPct(%s,%s,%s)=%d want %d", c.code, c.name, c.date, got, c.want)
		}
	}
}

func TestOMLimitPrice(t *testing.T) {
	cases := []struct {
		preClose float64
		pct      int64
		want     float64
	}{
		{1.15, 10, 1.27},   // 1.265 HALF_UP；float 银行家舍入会得 1.26
		{1.90, 5, 2.00},    // 1.995 → 2.00，float 得 1.99
		{27.52, 30, 35.77}, // 北交所向下取整：35.776 → 35.77（HALF_UP 是 35.78）
		{12.49, 30, 16.23}, // 16.237 → 16.23
		{13.72, 30, 17.83}, // 17.836 → 17.83
	}
	for _, c := range cases {
		if got := omLimitPrice(c.preClose, c.pct); got != c.want {
			t.Errorf("omLimitPrice(%v,%d)=%v want %v", c.preClose, c.pct, got, c.want)
		}
	}
}

func TestOMNoLimitBars(t *testing.T) {
	cases := []struct {
		code, listDate string
		want           int
	}{
		{"920982", "2024-06-01", 1},
		{"600187", "2020-01-01", 1}, // 主板注册制前上市：首日无限制
		{"600187", "2024-01-01", 5}, // 主板注册制后：首 5 日无限制
		{"300750", "2018-06-11", 5},
		{"688017", "2020-08-28", 5},
	}
	for _, c := range cases {
		if got := omNoLimitBars(c.code, c.listDate); got != c.want {
			t.Errorf("omNoLimitBars(%s,%s)=%d want %d", c.code, c.listDate, got, c.want)
		}
	}
}

// 主板 ST：5% 口径下 000056 20261015 收 5.1% 未到 10% 停板，会被算成炸板；10% 口径下不算。
func TestFillLimitStatsSTSwitch(t *testing.T) {
	rows := []omKlineRow{
		{Date: "2026-10-13", Close: 10.00, High: 10.00, Change: 0.00},
		{Date: "2026-10-14", Close: 10.00, High: 10.00, Change: 0.00},
		{Date: "2026-10-15", Close: 10.51, High: 10.60, Change: 0.51}, // +5.1%，高 10.60 < 11.00
		{Date: "2026-10-16", Close: 11.00, High: 11.00, Change: 0.49}, // 10% 涨停（10.51×1.1=11.561→11.56？不，见下）
	}
	m := &OnlineMetrics{Code: "000056", ListDate: "2010-01-01"}
	fillLimitStats(m, rows, "ST南华", "", nil)
	if m.ZT20 == nil || m.ZB20 == nil {
		t.Fatal("ZT20/ZB20 未写入")
	}
	// 10-15：昨收 10.00，10% 停板 11.00，高 10.60 没够到 → 不算炸板
	// 10-16：昨收 10.51，10% 停板 11.56，收 11.00 高 11.00 → 也不是停板
	if *m.ZB20 != 0 {
		t.Errorf("10%% 口径下不该有炸板，got ZB20=%d", *m.ZB20)
	}
	if *m.ZT20 != 0 {
		t.Errorf("构造数据里没有涨停，got ZT20=%d", *m.ZT20)
	}

	// 同一批数据按 5% 口径（切换日前）应判出炸板与涨停
	m2 := &OnlineMetrics{Code: "000056", ListDate: "2010-01-01"}
	old := rows
	old[1].Date, old[2].Date, old[3].Date = "2026-07-01", "2026-07-02", "2026-07-03"
	fillLimitStats(m2, old, "ST南华", "", nil)
	// 07-02：昨收 10.00，5% 停板 10.50，收 10.51 高于停板（不可能发生，但正好验证不误判涨停）
	// 这里只验证 5% 与 10% 的分支确实不同：停板价不同 → 高 10.60 在 5% 口径下够到 10.50 → 炸板
	if *m2.ZB20 == 0 {
		t.Errorf("5%% 口径下 07-02 应算炸板，got ZB20=%d", *m2.ZB20)
	}
}

// 北交所向下取整：920096 20261020 昨收 27.52 收 35.77 = 向下取整停板价，算涨停。
func TestFillLimitStatsBSE(t *testing.T) {
	rows := []omKlineRow{
		{Date: "2026-10-17", Close: 27.52, High: 27.52, Change: 0},
		{Date: "2026-10-20", Close: 35.77, High: 35.77, Change: 8.25},
	}
	m := &OnlineMetrics{Code: "920096", ListDate: "2024-01-01"}
	fillLimitStats(m, rows, "锦波生物", "", nil)
	if m.ZT20 == nil || *m.ZT20 != 1 {
		t.Fatalf("920096 20261020 应算涨停，got %v", m.ZT20)
	}
}

// 停牌是缺行：002388 新亚制程 停牌 10-08～10-21，最后 20 根 K 线会把 9 月的 3 个涨停算进来。
// 按市场交易日窗口（since=2026-10-08）应只数窗口内的。
func TestFillLimitStatsSuspensionWindow(t *testing.T) {
	rows := []omKlineRow{
		{Date: "2026-09-16", Close: 6.60, High: 6.60, Change: 0.60}, // 涨停
		{Date: "2026-09-21", Close: 7.26, High: 7.26, Change: 0.66}, // 涨停
		{Date: "2026-09-30", Close: 7.99, High: 7.99, Change: 0.73}, // 涨停
	}
	for _, d := range []string{"2026-10-22", "2026-10-23", "2026-10-26", "2026-10-27", "2026-10-28",
		"2026-10-29", "2026-10-30", "2026-11-02", "2026-11-03", "2026-11-04"} {
		rows = append(rows, omKlineRow{Date: d, Close: 7.99, High: 8.00, Change: 0})
	}
	all := &OnlineMetrics{Code: "002388", ListDate: "2010-01-01"}
	fillLimitStats(all, rows, "新亚制程", "", nil)
	if *all.ZT20 != 3 {
		t.Errorf("不传窗口时按最后 20 根应数到 3 个涨停，got %d", *all.ZT20)
	}
	win := &OnlineMetrics{Code: "002388", ListDate: "2010-01-01"}
	fillLimitStats(win, rows, "新亚制程", "2026-10-08", nil)
	if *win.ZT20 != 0 || *win.ZB20 != 0 {
		t.Errorf("按交易日窗口 2026-10-08 起应 0 涨停 0 炸板，got %d/%d", *win.ZT20, *win.ZB20)
	}
}

// 退市整理（简称带「退」）：002731 萃华退 20261028 收 0.28 / 昨收 0.25 是无涨跌幅首日，
// 不该算成涨停；与 marks.py 的 is_delist 一致，整段不统计。
func TestFillLimitStatsDelist(t *testing.T) {
	rows := []omKlineRow{
		{Date: "2026-10-27", Close: 0.25, High: 0.25, Change: 0},
		{Date: "2026-10-28", Close: 0.28, High: 0.28, Change: 0.03},
	}
	m := &OnlineMetrics{Code: "002731", ListDate: "2014-11-04"}
	fillLimitStats(m, rows, "萃华退", "", nil)
	if m.ZT20 != nil {
		t.Errorf("退市整理股应留空，got ZT20=%d", *m.ZT20)
	}
}

// 除权日：002560 通达股份 2026-05-13（10派1元转4股）。
// 东财 fqt=0 的涨跌额是「收盘 − 未除权前收盘」：12.90 − (−3.60) = 16.50，停板价会算成 18.15；
// 交易所除权后昨收是 11.73，停板价 12.90，收盘 12.90 是真涨停（limit_events.is_zt=True）。
func TestOMExRightsPrev(t *testing.T) {
	raw := []omKlineRow{
		{Date: "2026-05-12", Close: 16.50, High: 16.50, Change: 1.50},
		{Date: "2026-05-13", Close: 12.90, High: 12.90, Change: -3.60},
		{Date: "2026-05-14", Close: 12.95, High: 13.10, Change: 0.05},
	}
	qfq := []omKlineRow{
		{Date: "2026-05-12", Close: 11.73},
		{Date: "2026-05-13", Close: 12.90},
		{Date: "2026-05-14", Close: 12.95},
	}
	alt := omExRightsPrev(qfq, raw)
	if v, ok := alt["2026-05-13"]; !ok || v != 11.73 {
		t.Fatalf("2026-05-13 应换算出昨收 11.73，got %v ok=%v", v, ok)
	}
	if _, ok := alt["2026-05-12"]; ok {
		t.Errorf("普通日不该被改：%v", alt)
	}
	m := &OnlineMetrics{Code: "002560", ListDate: "2010-01-01"}
	fillLimitStats(m, raw, "通达股份", "2026-05-01", alt)
	// 05-12 已经是涨停（15.00→16.50），换成交易所昨收后 05-13（11.73→12.90）也算一个
	if *m.ZT20 != 2 {
		t.Errorf("002560 05-12、05-13 应各算一个涨停，got ZT20=%d", *m.ZT20)
	}
	// 不传除权换算时是旧行为：停板价 18.15，判不出涨停
	m2 := &OnlineMetrics{Code: "002560", ListDate: "2010-01-01"}
	fillLimitStats(m2, raw, "通达股份", "2026-05-01", nil)
	if *m2.ZT20 != 1 {
		t.Errorf("旧口径应漏掉 05-13，只数到 05-12 一个，got ZT20=%d", *m2.ZT20)
	}
}

// 002245 蔚蓝锂芯 2026-05-21：交易所昨收 18.09、停板 19.90、最高 19.90、收盘 18.55 → 炸板。
func TestOMExRightsPrevZhaBan(t *testing.T) {
	raw := []omKlineRow{
		{Date: "2026-05-20", Close: 26.88, High: 26.88, Change: 0},
		{Date: "2026-05-21", Close: 18.55, High: 19.90, Change: -8.33},
	}
	qfq := []omKlineRow{{Date: "2026-05-20", Close: 18.09}, {Date: "2026-05-21", Close: 18.55}}
	m := &OnlineMetrics{Code: "002245", ListDate: "2010-01-01"}
	fillLimitStats(m, raw, "蔚蓝锂芯", "2026-05-01", omExRightsPrev(qfq, raw))
	if *m.ZB20 != 1 || *m.ZT20 != 0 {
		t.Errorf("002245 2026-05-21 应为炸板，got ZT20=%d ZB20=%d", *m.ZT20, *m.ZB20)
	}
}

// 窗口内一根可判定的 K 线都没有（长期停牌）：留空，不写 0。
// 002388 停牌一个多月、拉到的最末一根还在窗口之前，这时「20 日 0 涨停」是假话。
func TestFillLimitStatsLongSuspensionBlank(t *testing.T) {
	rows := []omKlineRow{
		{Date: "2026-09-01", Close: 10.00, High: 10.00, Change: 0},
		{Date: "2026-09-02", Close: 11.00, High: 11.00, Change: 1.00}, // 窗口外的一次涨停
	}
	m := &OnlineMetrics{Code: "002388", ListDate: "2010-01-01"}
	fillLimitStats(m, rows, "新亚制程", "2026-10-08", nil)
	if m.ZT20 != nil || m.ZB20 != nil {
		t.Errorf("窗口内无交易日应留空，got ZT20=%v ZB20=%v", m.ZT20, m.ZB20)
	}
}

package market

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"

	"github.com/tidwall/gjson"
)

// poolPushUT 东财 push2ex 四池接口的公开 ut 参数。
const poolPushUT = "7eea3edcaed734bea9cbfc24409ed989"

// 东财四池 + 同花顺涨停原因在线抓取的唯一实现（datasets/pools 的东财 Provider 使用）。

// JSONGetter 读一个公开行情 JSON 接口；生产用 SourceJSONGet，测试注入假数据。
type JSONGetter func(ctx context.Context, endpoint, referer string) ([]byte, error)

var eastmoneyPoolDefs = []struct{ kind, endpoint, sort string }{
	{"ZT", "getTopicZTPool", "fbt:asc"},
	{"ZB", "getTopicZBPool", "fbt:asc"},
	{"DT", "getTopicDTPool", "fund:asc"},
	{"YZT", "getYesterdayZTPool", "zs:desc"},
}

const (
	THSDataCenterBase = "https://data.10jqka.com.cn/dataapi/limit_up/"
	thsReferer        = "https://data.10jqka.com.cn/limit_up/"
	thsLimitUpFields  = "199112,10,9001,330323,330324,330325,9002,330329,133971,133970,1968584,3475914,9003,9004"
	// THSPageSize 同花顺数据中心单页上限：limit 超过 100 直接回空（150/200/300 都试过）。
	THSPageSize = 100
	thsMaxPages = 10
)

func fetchEastmoneyPool(ctx context.Context, get JSONGetter, endpoint, sort, ymd string) ([]gjson.Result, string, error) {
	url := "https://push2ex.eastmoney.com/" + endpoint + "?ut=" + poolPushUT +
		"&dpt=wz.ztzt&Pageindex=0&pagesize=10000&sort=" + sort + "&date=" + ymd
	var lastErr error
	// 同一个池偶发回空 body：每池一次重试。
	for attempt := 0; attempt < 2; attempt++ {
		body, err := get(ctx, url, omRef)
		if err == nil {
			rows, qdate, perr := ParsePoolRows(body)
			if perr == nil {
				return rows, PoolDate(qdate), nil
			}
			err = perr
		}
		lastErr = err
		if ctx.Err() != nil {
			break
		}
	}
	return nil, "", lastErr
}

// FetchTHSPoolPages 拉同花顺数据中心某个端点（limit_up_pool / open_limit_pool / lower_limit_pool）的全部分页。
// status_code≠0 表示非交易日或超出约 240 个交易日的可回溯窗口。
func FetchTHSPoolPages(ctx context.Context, get JSONGetter, endpoint, ymd, extra string) ([]gjson.Result, error) {
	var out []gjson.Result
	for page := 1; page <= thsMaxPages; page++ {
		url := fmt.Sprintf("%s%s?page=%d&limit=%d&date=%s%s", THSDataCenterBase, endpoint, page, THSPageSize, ymd, extra)
		body, err := get(ctx, url, thsReferer)
		if err != nil {
			return nil, err
		}
		if code := gjson.GetBytes(body, "status_code"); !code.Exists() || code.Int() != 0 {
			return nil, fmt.Errorf("同花顺 %s status_code=%s %s", endpoint, code.String(), gjson.GetBytes(body, "status_msg").String())
		}
		data := gjson.GetBytes(body, "data")
		if d := PoolDate(data.Get("date").String()); d != "" && d != ymd {
			return nil, fmt.Errorf("同花顺 %s 返回日期 %s 与请求 %s 不符", endpoint, d, ymd)
		}
		info := data.Get("info")
		if !info.IsArray() {
			return nil, fmt.Errorf("同花顺 %s 响应没有 info", endpoint)
		}
		rows := info.Array()
		for _, row := range rows {
			if !row.IsObject() || row.Get("code").String() == "" {
				return nil, fmt.Errorf("同花顺 %s 有缺少证券代码的行", endpoint)
			}
		}
		out = append(out, rows...)
		total := data.Get("page.total")
		if (total.Exists() && len(out) >= int(total.Int())) || len(rows) < THSPageSize || len(rows) == 0 {
			return out, nil
		}
	}
	return nil, fmt.Errorf("同花顺 %s 超过 %d 页仍未取完", endpoint, thsMaxPages)
}

// FetchTHSLimitUpRows 同花顺涨停池（含涨停原因、板型、封板成功率）。
func FetchTHSLimitUpRows(ctx context.Context, get JSONGetter, ymd string) ([]gjson.Result, error) {
	return FetchTHSPoolPages(ctx, get, "limit_up_pool", ymd,
		"&field="+thsLimitUpFields+"&filter=HS,GEM2STAR&order_field=330324&order_type=0")
}

// FetchPoolsForDate 东财 push2ex 四池 + 同花顺涨停原因。ymd = YYYYMMDD 且须是交易日（调用方用交易日历确认）。
// 总是返回快照（每个池的失败写在 Errors）；四个池都取不到时另返回 error。
// 东财对没有数据的日期会兜底返回更早交易日（qdate < ymd），这种池按失败处理，绝不当成请求日的数据。
func FetchPoolsForDate(ctx context.Context, get JSONGetter, ymd string, now time.Time) (PoolSnapshot, error) {
	today := now.In(TradingLocation).Format("20060102")
	snap := PoolSnapshot{Date: ymd, Layer: "live", Provider: ProviderEastmoney, Errors: map[string]string{},
		FetchedAt: now.In(TradingLocation).Format(contract.AsOfDateTimeLayout)}
	type fetched struct {
		kind  string
		rows  []gjson.Result
		qdate string
		err   error
	}
	ch := make(chan fetched, len(eastmoneyPoolDefs))
	for _, def := range eastmoneyPoolDefs {
		go func() {
			rows, qdate, err := fetchEastmoneyPool(ctx, get, def.endpoint, def.sort, ymd)
			ch <- fetched{def.kind, rows, qdate, err}
		}()
	}
	// 同花顺涨停原因走独立域名（data.10jqka.com.cn），不占东财 push2ex 节流槽；
	// 必须与东财四池从 t=0 并行发起，避免等 4 池串行节流耗掉大半预算后才起请求触发 context deadline exceeded。
	type thsFetched struct {
		rows []gjson.Result
		err  error
	}
	thsCtx, cancelTHS := context.WithCancel(ctx)
	defer cancelTHS()
	thsCh := make(chan thsFetched, 1)
	go func() {
		rows, err := FetchTHSLimitUpRows(thsCtx, get, ymd)
		thsCh <- thsFetched{rows: rows, err: err}
	}()

	byKind := map[string][]gjson.Result{}
	for range eastmoneyPoolDefs {
		f := <-ch
		switch {
		case f.err != nil:
			snap.Errors[f.kind] = f.err.Error()
		case f.qdate == "" || f.qdate > today:
			snap.Errors[f.kind] = "东财未返回有效交易日"
		case f.qdate < ymd:
			snap.Errors[f.kind] = "东财回退到更早交易日 " + f.qdate
		default:
			byKind[f.kind] = f.rows
		}
	}
	if len(byKind) == 0 {
		errs := fmt.Errorf("东财四池均不可用：%v", snap.Errors)
		FillPoolSnapshot(&snap, byKind, nil)
		return snap, errs
	}
	var ths []gjson.Result
	if _, ok := byKind["ZT"]; ok {
		tr := <-thsCh
		if tr.err != nil {
			snap.Errors["THS"] = tr.err.Error()
		} else {
			ths = tr.rows
			snap.Provider = ProviderBoth
		}
	}
	FillPoolSnapshot(&snap, byKind, ths)
	return snap, nil
}

// 四池来源名。
const (
	ProviderEastmoney = "eastmoney-push2ex"
	providerTHS       = "ths-limit_up_pool"
	ProviderBoth      = ProviderEastmoney + "+" + providerTHS
)

// ParsePoolRows 解析东财 push2ex 单个池的返回：rc / tc / qdate / pool 逐项校验。
func ParsePoolRows(body []byte) ([]gjson.Result, string, error) {
	if rc := gjson.GetBytes(body, "rc"); rc.Exists() && (rc.Type != gjson.Number || rc.Int() != 0) {
		return nil, "", fmt.Errorf("东财响应 rc=%s", rc.String())
	}
	data := gjson.GetBytes(body, "data")
	if !data.IsObject() {
		return nil, "", fmt.Errorf("返回没有 data")
	}
	pool := data.Get("pool")
	tc := data.Get("tc")
	qdate := data.Get("qdate").String()
	if !pool.IsArray() && (pool.Type != gjson.Null || tc.Type != gjson.Number || tc.Int() != 0) {
		return nil, "", fmt.Errorf("返回没有 pool")
	}
	rows := pool.Array()
	if tc.Exists() && (tc.Type != gjson.Number || tc.Int() != int64(len(rows))) {
		return nil, "", fmt.Errorf("东财 tc 与返回池行数不符")
	}
	for _, row := range rows {
		if !row.IsObject() || row.Get("c").String() == "" {
			return nil, "", fmt.Errorf("东财池有缺少证券代码的行")
		}
	}
	return rows, qdate, nil
}

// PoolDate 任意写法的日期 → YYYYMMDD；解析不了返回空串。
func PoolDate(raw string) string {
	day, ok := contract.NormalizeAsOf(raw, "", "")
	if !ok || len(day) != len(contract.AsOfDateLayout) {
		return ""
	}
	return strings.ReplaceAll(day, "-", "")
}

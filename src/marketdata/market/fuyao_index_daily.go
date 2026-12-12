package market

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const FuyaoIndexDailyPath = "/api/a-share-index/prices/historical"
const fuyaoStockDailyPath = "/api/a-share/prices/historical"
const fuyaoIndexDailyHost = "https://fuyao.aicubes.cn"
const fuyaoIndexDailyResponseLimit = 2 << 20

type FuyaoIndexBar struct {
	Date                     string
	Open, High, Low, Close   float64
	VolumeShares, AmountYuan *float64
}

// FuyaoRoute 区分扶摇日线接口：三者的可查区间规则不同。
type FuyaoRoute int

const (
	FuyaoStockDay FuyaoRoute = iota
	FuyaoIndexDay
	FuyaoETFDay
)

// FuyaoDailyRange 把「要 count 根、截至 last」换成扶摇日线的起止日期（扶摇只接受起止日期，不接受根数）：
// 起点 = last 往前 count×2+45 个自然日；个股按接口时长上限截在 last 往前 10 年，
// 指数与 ETF 的可查窗口按上海当天 today 往前 5 年，ETF 另有 5 年时长上限。截完没有区间时 ok=false。
// 日 K 与指数日线共用这一段，不各写一套。
func FuyaoDailyRange(route FuyaoRoute, count int, last, today time.Time) (first time.Time, ok bool) {
	first = last.AddDate(0, 0, -(count*2 + 45))
	boundary := last.AddDate(-10, 0, 1)
	if route != FuyaoStockDay {
		boundary = today.AddDate(-5, 0, 0)
	}
	if earliest := last.AddDate(-5, 0, 1); route == FuyaoETFDay && earliest.After(boundary) {
		boundary = earliest
	}
	if first.Before(boundary) {
		first = boundary
	}
	return first, !first.After(last)
}

func fuyaoIndexSymbol(symbol string) (string, bool) {
	if board, ok := contract.ParseTHSBoardCode(symbol); ok {
		return board, true
	}
	if len(symbol) != 8 || symbol[:2] != "sh" && symbol[:2] != "sz" && symbol[:2] != "bj" {
		return "", false
	}
	for _, digit := range symbol[2:] {
		if digit < '0' || digit > '9' {
			return "", false
		}
	}
	return symbol[2:] + "." + strings.ToUpper(symbol[:2]), true
}

// FetchFuyaoIndexDailyRaw 只取原始返回（不含 Key），供原始数据缓存保存；解析见 ParseFuyaoIndexDaily。
func FetchFuyaoIndexDailyRaw(ctx context.Context, client *http.Client, host, key, symbol string, first, last time.Time) ([]byte, error) {
	return fetchFuyaoDayRaw(ctx, client, host, key, symbol, FuyaoIndexDailyPath, "", first, last)
}

func fetchFuyaoDayRaw(ctx context.Context, client *http.Client, host, key, symbol, endpoint, adjust string, first, last time.Time) ([]byte, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return nil, fmt.Errorf("未配置扶摇 Key")
	}
	fuyaoSymbol, ok := fuyaoIndexSymbol(symbol)
	if !ok || first.After(last) {
		return nil, fmt.Errorf("扶摇指数代码或日期区间无效")
	}
	if host == "" {
		host = fuyaoIndexDailyHost
	}
	if client == nil {
		client = marketSourceClient.GetClient()
	}
	transport := client.Transport
	if transport == nil {
		transport = http.DefaultTransport
	}
	params := url.Values{
		"thscode":  {fuyaoSymbol},
		"interval": {"1d"},
		"start":    {strconv.FormatInt(first.UnixMilli(), 10)},
		"end":      {strconv.FormatInt(last.AddDate(0, 0, 1).Add(-time.Millisecond).UnixMilli(), 10)},
	}
	if adjust != "" {
		params.Set("adjust", adjust)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, host+endpoint+"?"+params.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-API-Key", key)
	// A credentialed request must not follow redirects.
	resp, err := transport.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("扶摇指数日线 HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, fuyaoIndexDailyResponseLimit+1))
	if err != nil {
		return nil, err
	}
	if len(body) > fuyaoIndexDailyResponseLimit {
		return nil, fmt.Errorf("扶摇指数日线响应超过上限")
	}
	return body, nil
}

// ParseFuyaoIndexDaily 解析扶摇指数日线原始返回，只保留 [first, last] 内的交易日。
func ParseFuyaoIndexDaily(body []byte, symbol string, first, last time.Time) ([]FuyaoIndexBar, error) {
	return parseFuyaoDay(body, symbol, "null", first, last)
}

func parseFuyaoDay(body []byte, symbol, adjust string, first, last time.Time) ([]FuyaoIndexBar, error) {
	fuyaoSymbol, ok := fuyaoIndexSymbol(symbol)
	if !ok || first.After(last) {
		return nil, fmt.Errorf("扶摇指数代码或日期区间无效")
	}
	var reply struct {
		Code *int
		Data struct {
			Symbol   string          `json:"thscode"`
			Interval string          `json:"interval"`
			Adjust   json.RawMessage `json:"adjust"`
			Item     []struct {
				Date   int64        `json:"date_ms"`
				Open   json.Number  `json:"open_price"`
				High   json.Number  `json:"high_price"`
				Low    json.Number  `json:"low_price"`
				Close  json.Number  `json:"close_price"`
				Volume *json.Number `json:"volume"`
				Amount *json.Number `json:"turnover"`
			} `json:"item"`
		}
	}
	if err := json.Unmarshal(body, &reply); err != nil {
		return nil, err
	}
	if reply.Code == nil || *reply.Code != 0 ||
		reply.Data.Symbol != "" && reply.Data.Symbol != fuyaoSymbol ||
		reply.Data.Interval != "" && reply.Data.Interval != "1d" ||
		string(reply.Data.Adjust) != adjust {
		return nil, fmt.Errorf("扶摇指数日线代码、周期或复权口径不匹配")
	}
	if reply.Data.Item == nil {
		return nil, fmt.Errorf("扶摇指数 %s 响应缺少 item 字段", symbol)
	}
	upper, lower := last.In(TradingLocation).Format(time.DateOnly), first.In(TradingLocation).Format(time.DateOnly)
	bars := make([]FuyaoIndexBar, 0, len(reply.Data.Item))
	previous := ""
	for _, row := range reply.Data.Item {
		stamp := time.UnixMilli(row.Date).In(TradingLocation)
		day := stamp.Format(time.DateOnly)
		open, e1 := row.Open.Float64()
		high, e2 := row.High.Float64()
		low, e3 := row.Low.Float64()
		close, e4 := row.Close.Float64()
		if row.Date <= 0 || day < lower || day > upper || day <= previous ||
			stamp.Weekday() == time.Saturday || stamp.Weekday() == time.Sunday ||
			e1 != nil || e2 != nil || e3 != nil || e4 != nil ||
			!positiveFuyaoPrice(open) || !positiveFuyaoPrice(high) || !positiveFuyaoPrice(low) || !positiveFuyaoPrice(close) ||
			high < math.Max(open, close) || low > math.Min(open, close) {
			return nil, fmt.Errorf("扶摇指数 %s 日线日期或价格无效", day)
		}
		bars = append(bars, FuyaoIndexBar{
			Date: day, Open: open, High: high, Low: low, Close: close,
			VolumeShares: fuyaoIndexQuantity(row.Volume), AmountYuan: fuyaoIndexQuantity(row.Amount),
		})
		previous = day
	}
	return bars, nil
}

// FetchFuyaoDailyRaw uses the existing index/stock endpoints in unadjusted
// mode. Fuyao reports volume in shares and amount in yuan.
func FetchFuyaoDailyRaw(ctx context.Context, code string, first, last time.Time) ([]DailyRawBar, error) {
	_, kind, valid := contract.ClassifyCode(code)
	_, nativeBoard := contract.ParseTHSBoardCode(code)
	if !valid || kind != contract.KindStock && kind != contract.KindIndex && !nativeBoard {
		return nil, fmt.Errorf("扶摇未复权日线不支持 %s", code)
	}
	route, adjust, expect := FuyaoIndexDailyPath, "", "null"
	if kind == contract.KindStock {
		route, adjust, expect = fuyaoStockDailyPath, "none", `"none"`
	}
	raw, err := fetchFuyaoDayRaw(ctx, nil, "", ProviderAPIKey(ProviderKeyFuyao), code, route, adjust, first, last)
	if err != nil {
		return nil, err
	}
	rows, err := parseFuyaoDay(raw, code, expect, first, last)
	if err != nil {
		return nil, err
	}
	out := make([]DailyRawBar, len(rows))
	for i, row := range rows {
		out[i] = DailyRawBar{Date: row.Date, Open: row.Open, High: row.High, Low: row.Low, Close: row.Close, AmountYuan: row.AmountYuan}
		if row.VolumeShares != nil {
			hands := *row.VolumeShares / 100
			out[i].VolumeHands = &hands
		}
	}
	return out, nil
}

func positiveFuyaoPrice(value float64) bool {
	return value > 0 && !math.IsInf(value, 0)
}

func fuyaoIndexQuantity(raw *json.Number) *float64 {
	if raw == nil {
		return nil
	}
	value, err := raw.Float64()
	if err != nil || !(value >= 0) || math.IsInf(value, 0) {
		return nil
	}
	return &value
}

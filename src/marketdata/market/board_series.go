package market

import (
	"context"
	"fmt"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"net/url"
	"strings"
	"time"

	"github.com/tidwall/gjson"
)

var boardTrendCache boardCache[BoardTrend]
var boardDailyCache boardCache[[]BoardDailyBar]

type BoardTrend struct {
	Date     string        `json:"date"`
	PreClose float64       `json:"pre_close"`
	Points   []MinutePoint `json:"points"`
}

type BoardDailyBar struct {
	Date      string `json:"date"`
	Amount    string `json:"amount"`
	ChangePct string `json:"change_pct"`
}

// FetchBKBoardMinutes 直接读取东财板块 1 分钟 K 线（不叠本地二次缓存，由 datasets/minute 解析器统一管理缓存与定稿）。
// lmt=250 覆盖全日 240/241 根分钟线而不截断首根，同时保留东财 klt=1 原始量（手）与额（元）。
func FetchBKBoardMinutes(ctx context.Context, code string, _ int) (MinuteSeries, error) {
	code, ok := contract.NormalizeBoardCode(code)
	if !ok {
		return MinuteSeries{}, fmt.Errorf("板块代码无效")
	}
	body, err := recordedFetch(ctx, "minute.bk", code, func(ctx context.Context) ([]byte, error) {
		return sourceJSONGet(ctx, boardKlineURL(code, "1", 250), omRef)
	})
	if err != nil {
		return MinuteSeries{}, err
	}
	return parseBKBoardMinutes(code, body)
}

func parseBKBoardMinutes(code string, body []byte) (MinuteSeries, error) {
	data := gjson.GetBytes(body, "data")
	previous := QuoteNumber(data.Get("preKPrice"))
	if previous == nil || *previous <= 0 {
		return MinuteSeries{}, fmt.Errorf("东财板块一分钟 K 缺少昨收")
	}
	series := MinuteSeries{Code: code, PreClose: *previous}
	var currentDate string
	for _, item := range data.Get("klines").Array() {
		cols := strings.Split(item.String(), ",")
		if len(cols) < 3 {
			continue
		}
		date, clock := mtDate(cols[0]), mtHHMM(cols[0])
		if _, err := time.Parse(time.DateOnly, date); err != nil || !minuteClock.MatchString(clock) {
			continue
		}
		if currentDate != "" && date != currentDate {
			if len(series.Rows) == 0 || date < currentDate || !mtAtMarketClose(series.Rows[len(series.Rows)-1].Time) {
				return MinuteSeries{}, fmt.Errorf("东财板块一分钟 K 跨交易日，缺少对应的前日收盘")
			}
			series.PreClose = series.Rows[len(series.Rows)-1].Price
			series.Rows = nil
		}
		currentDate = date
		price := QuoteNumber(gjson.Result{Type: gjson.String, Str: cols[2]})
		if price == nil || *price <= 0 {
			continue
		}
		row := MinuteRow{Date: date, Time: clock, Price: *price}
		if len(cols) >= 6 {
			if vol := minuteNumber(cols[5]); vol != nil && *vol >= 0 {
				row.Volume = vol
			}
		}
		if len(cols) >= 7 {
			if amt := minuteNumber(cols[6]); amt != nil && *amt >= 0 {
				row.Amount = amt
			}
		}
		series.Rows = append(series.Rows, row)
	}
	if len(series.Rows) == 0 {
		return MinuteSeries{}, fmt.Errorf("东财板块一分钟 K 没有有效价格")
	}
	return series, nil
}

func GetBoardTrend(code string) (BoardTrend, error) {
	code, ok := contract.NormalizeBoardCode(code)
	if !ok {
		return BoardTrend{}, fmt.Errorf("板块代码无效")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	return localBoardTrend(ctx, code)
}

func localBoardTrend(ctx context.Context, code string) (BoardTrend, error) {
	if cached, ok := boardTrendCache.get(code); ok {
		return cached, nil
	}
	body, err := marketJSONGet(ctx, boardKlineURL(code, "1", 240), omRef)
	if err != nil {
		return BoardTrend{}, err
	}
	trend, err := parseBoardTrend(body)
	if err == nil {
		boardTrendCache.set(code, trend, 25*time.Second)
	}
	return trend, err
}

func parseBoardTrend(body []byte) (BoardTrend, error) {
	data := gjson.GetBytes(body, "data")
	previous := QuoteNumber(data.Get("preKPrice"))
	if previous == nil || *previous <= 0 {
		return BoardTrend{}, fmt.Errorf("东财板块一分钟 K 缺少昨收")
	}
	result := BoardTrend{PreClose: *previous}
	valid := false
	for _, row := range data.Get("klines").Array() {
		cols := strings.Split(row.String(), ",")
		if len(cols) < 3 {
			continue
		}
		date, clock := mtDate(cols[0]), mtHHMM(cols[0])
		if _, err := time.Parse(time.DateOnly, date); err != nil || !minuteClock.MatchString(clock) {
			continue
		}
		if result.Date != "" && date != result.Date {
			last := result.Points[len(result.Points)-1]
			if date < result.Date || !mtAtMarketClose(last.Time) || last.Price == nil {
				return BoardTrend{}, fmt.Errorf("东财板块一分钟 K 跨交易日，缺少对应的前日收盘")
			}
			result.PreClose = *last.Price
			result.Points = nil
			valid = false
		}
		result.Date = date
		price := QuoteNumber(gjson.Result{Type: gjson.String, Str: cols[2]})
		if price != nil && *price > 0 {
			valid = true
		} else {
			price = nil
		}
		result.Points = append(result.Points, MinutePoint{Time: clock, Price: price})
	}
	if !valid {
		return BoardTrend{}, fmt.Errorf("东财板块一分钟 K 没有有效价格")
	}
	return result, nil
}

func GetBoardDaily(code string, limit int) ([]BoardDailyBar, error) {
	code, ok := contract.NormalizeBoardCode(code)
	if !ok {
		return nil, fmt.Errorf("板块代码无效")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	limit = max(1, min(limit, 60))
	return localBoardDaily(ctx, code, limit)
}

func boardKlineURL(code, interval string, limit int) string {
	q := url.Values{
		"secid": {"90." + code}, "klt": {interval}, "fqt": {"0"}, "end": {"20500101"}, "lmt": {fmt.Sprint(limit)},
		"fields1": {"f1,f2,f3,f4,f5,f6"}, "fields2": {"f51,f52,f53,f54,f55,f56,f57,f58,f59"},
	}
	return "https://push2his.eastmoney.com/api/qt/stock/kline/get?" + q.Encode()
}

func localBoardDaily(ctx context.Context, code string, limit int) ([]BoardDailyBar, error) {
	key := fmt.Sprintf("%s:%d", code, limit)
	if cached, ok := boardDailyCache.get(key); ok {
		return cached, nil
	}
	body, err := marketJSONGet(ctx, boardKlineURL(code, "101", limit), omRef)
	if err != nil {
		return nil, err
	}
	rows := parseBoardDaily(body)
	if len(rows) == 0 {
		return nil, fmt.Errorf("东财未返回有效板块日 K")
	}
	boardDailyCache.set(key, rows, 2*time.Minute)
	return rows, nil
}

func parseBoardDaily(body []byte) []BoardDailyBar {
	var out []BoardDailyBar
	for _, row := range gjson.GetBytes(body, "data.klines").Array() {
		cols := strings.Split(row.String(), ",")
		if len(cols) < 9 {
			continue
		}
		if _, err := time.Parse(time.DateOnly, cols[0]); err != nil {
			continue
		}
		out = append(out, BoardDailyBar{Date: cols[0], Amount: cols[6], ChangePct: cols[8]})
	}
	return out
}

package market

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-resty/resty/v2"
)

const (
	tickFlowURL              = "https://api.tickflow.org/v1/klines/batch"
	tickFlowFreeURL          = "https://free-api.tickflow.org/v1/klines/batch"
	tickFlowMinuteRowsPerDay = 241
	tickFlowResponseLimit    = 2 << 20
)

// FetchTickFlowIndexMinutes reads native, unadjusted tickflow_klines ("1m").
// tradingDays starts at the requested session and proceeds towards older days.
// The endpoint returns bar amount in yuan and volume in hands.
func FetchTickFlowIndexMinutes(ctx context.Context, code string, tradingDays []string) (MinuteSeries, error) {
	if _, index := msIndexNames[code]; !index && code != ShenzhenCompositeCode {
		return MinuteSeries{}, fmt.Errorf("TickFlow 指数分时不支持 %s", code)
	}
	if len(tradingDays) < 2 {
		return MinuteSeries{}, fmt.Errorf("TickFlow 指数分时缺少交易日范围")
	}
	day, err := time.ParseInLocation(time.DateOnly, tradingDays[0], TradingLocation)
	if err != nil {
		return MinuteSeries{}, err
	}
	close := TradingSessionBounds().Close
	end := time.Date(day.Year(), day.Month(), day.Day(), close/60, close%60, 0, 0, TradingLocation)
	params := url.Values{
		"symbols":  {tickFlowSymbol(code)},
		"period":   {"1m"},
		"adjust":   {"none"},
		"count":    {strconv.Itoa(tickFlowMinuteRowsPerDay * len(tradingDays))},
		"end_time": {strconv.FormatInt(end.UnixMilli(), 10)},
	}
	rawKey := params.Encode()
	body, err := recordedFetch(ctx, "minute.tickflow", rawKey, func(ctx context.Context) ([]byte, error) {
		key := ProviderAPIKey(ProviderKeyTickFlow)
		if key == "" {
			return nil, fmt.Errorf("未配置 TickFlow Key")
		}
		body, _, err := readTickFlow(ctx, marketSourceClient, tickFlowURL, rawKey, key, "TickFlow 指数分时")
		return body, err
	})
	if err != nil {
		return MinuteSeries{}, err
	}
	return parseTickFlowIndexMinutes(body, code, tradingDays)
}

func tickFlowSymbol(code string) string {
	return code[2:] + "." + strings.ToUpper(code[:2])
}

// readTickFlow sends the credential, when given, only to the configured endpoint. RoundTrip cannot follow redirects.
func readTickFlow(ctx context.Context, client *resty.Client, endpoint, query, key, label string) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"?"+query, nil)
	if err != nil {
		return nil, 0, err
	}
	if key != "" {
		req.Header.Set("X-API-Key", key)
	}
	transport := client.GetClient().Transport
	if transport == nil {
		transport = http.DefaultTransport
	}
	resp, err := transport.RoundTrip(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, resp.StatusCode, fmt.Errorf("%s HTTP %d", label, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, tickFlowResponseLimit+1))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	if len(body) > tickFlowResponseLimit {
		return nil, resp.StatusCode, fmt.Errorf("%s 响应超过上限", label)
	}
	return body, resp.StatusCode, nil
}

func parseTickFlowIndexMinutes(body []byte, code string, tradingDays []string) (MinuteSeries, error) {
	var reply struct {
		Data map[string]struct {
			Timestamp []int64    `json:"timestamp"`
			Close     []float64  `json:"close"`
			Volume    []*float64 `json:"volume"`
			Amount    []*float64 `json:"amount"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &reply); err != nil {
		return MinuteSeries{}, fmt.Errorf("TickFlow 指数分时格式异常: %w", err)
	}
	columns := reply.Data[tickFlowSymbol(code)]
	n := len(columns.Timestamp)
	if n == 0 || len(columns.Close) != n {
		return MinuteSeries{}, fmt.Errorf("TickFlow 未返回 %s 对齐的分时时间与价格", code)
	}
	out := MinuteSeries{Code: code}
	first, last := tradingDays[len(tradingDays)-1], tradingDays[0]
	var previous int64
	for i, stamp := range columns.Timestamp {
		at := time.UnixMilli(stamp).In(TradingLocation)
		day := at.Format(time.DateOnly)
		if day < first {
			continue // The count is in bars, so an intraday request can reach an extra older session.
		}
		if !slices.Contains(tradingDays, day) {
			return MinuteSeries{}, fmt.Errorf("TickFlow %s 指数分时返回了范围外的日期 %s", code, day)
		}
		if stamp <= previous || stamp%int64(time.Minute/time.Millisecond) != 0 || columns.Close[i] <= 0 {
			continue
		}
		previous = stamp
		row := MinuteRow{Date: day, Time: at.Format("15:04"), Price: columns.Close[i]}
		if len(columns.Volume) == n && columns.Volume[i] != nil && *columns.Volume[i] >= 0 {
			row.Volume = columns.Volume[i]
		}
		if len(columns.Amount) == n && columns.Amount[i] != nil && *columns.Amount[i] >= 0 {
			row.Amount = columns.Amount[i]
		}
		out.Rows = append(out.Rows, row)
	}
	if day := out.LatestDay(); day != last {
		return MinuteSeries{}, fmt.Errorf("TickFlow %s 指数分时最新日期 %s，不是请求的 %s", code, day, last)
	}
	out.PreClose, _ = MinuteDayClosePrice(out.DayRows(tradingDays[1]))
	return out, nil
}

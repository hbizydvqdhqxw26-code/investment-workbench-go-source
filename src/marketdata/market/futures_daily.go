package market

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"
)

var futuresSeriesCode = regexp.MustCompile(`^[A-Z]{1,2}(0|[0-9]{2}(0[1-9]|1[0-2]))$`)

type FuturesDailyBar struct {
	Date  string  `json:"date"`
	Open  float64 `json:"open"`
	High  float64 `json:"high"`
	Low   float64 `json:"low"`
	Close float64 `json:"close"`
}

const FuturesDailySource = "新浪财经"

func ReadFuturesDaily(ctx context.Context, code string, client *http.Client) ([]FuturesDailyBar, error) {
	if !futuresSeriesCode.MatchString(code) {
		return nil, fmt.Errorf("期货代码无效：%q", code)
	}
	if client == nil {
		base := *marketSourceClient.GetClient()
		base.Timeout = 0
		client = &base
	}
	ctx, cancel := context.WithTimeout(ctx, 13*time.Second)
	defer cancel()
	endpoint := "https://stock2.finance.sina.com.cn/futures/api/jsonp.php/var%20_" + code +
		"=/InnerFuturesNewService.getDailyKLine?symbol=" + code
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Referer", "https://finance.sina.com.cn/")
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("读取新浪期货日 K：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("新浪期货日 K 返回 HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	return decodeFuturesDaily(code, raw)
}

func decodeFuturesDaily(code string, raw []byte) ([]FuturesDailyBar, error) {
	content := strings.TrimSpace(string(bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))))
	if strings.HasPrefix(content, "/*") {
		_, rest, closed := strings.Cut(content, "*/")
		if closed {
			content = strings.TrimSpace(rest)
		}
	}
	body, matched := strings.CutPrefix(content, "var _"+code+"=(")
	body, closed := strings.CutSuffix(strings.TrimSuffix(body, ";"), ")")
	if !matched || !closed {
		return nil, fmt.Errorf("新浪期货日 K 回包无法确认代码 %s", code)
	}
	var rows []struct {
		Date  string      `json:"d"`
		Open  json.Number `json:"o"`
		High  json.Number `json:"h"`
		Low   json.Number `json:"l"`
		Close json.Number `json:"c"`
	}
	if err := json.Unmarshal([]byte(body), &rows); err != nil {
		return nil, fmt.Errorf("解析期货 %s 的日 K：%w", code, err)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Date < rows[j].Date })
	const chartBars = 250
	if len(rows) > chartBars {
		rows = rows[len(rows)-chartBars:]
	}
	bars := make([]FuturesDailyBar, 0, len(rows))
	seen := make(map[string]bool, len(rows))
	for _, row := range rows {
		_, dateErr := time.Parse(time.DateOnly, row.Date)
		o, openErr := row.Open.Float64()
		h, highErr := row.High.Float64()
		l, lowErr := row.Low.Float64()
		c, closeErr := row.Close.Float64()
		if dateErr != nil || seen[row.Date] || openErr != nil || highErr != nil || lowErr != nil || closeErr != nil ||
			l <= 0 || l > min(o, c) || h < max(o, c) {
			return nil, fmt.Errorf("期货 %s 的日 K 含无效或重复记录：%q", code, row.Date)
		}
		seen[row.Date] = true
		bars = append(bars, FuturesDailyBar{Date: row.Date, Open: o, High: h, Low: l, Close: c})
	}
	return bars, nil
}

package data

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/logger"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/screener"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/go-resty/resty/v2"
)

type SinaKLineApi struct {
	client *resty.Client
	config *SettingConfig
}

type SinaKLineItem struct {
	Day    string `json:"day"`
	Open   string `json:"open"`
	High   string `json:"high"`
	Low    string `json:"low"`
	Close  string `json:"close"`
	Volume string `json:"volume"`
}

func NewSinaKLineApi(config *SettingConfig) *SinaKLineApi {
	return &SinaKLineApi{
		client: kLineHTTPClient(),
		config: config,
	}
}

func sinaScaleFromKlt(klt string) string {
	switch klt {
	case "1":
		return "1"
	case "5":
		return "5"
	case "15":
		return "15"
	case "30":
		return "30"
	case "60":
		return "60"
	case "101":
		return "240"
	case "102":
		return "1200"
	default:
		return ""
	}
}

func (s *SinaKLineApi) GetKLineData(stockCode, klt string, limit int) *[]KLineData {
	return s.getKLineDataContext(context.Background(), stockCode, klt, limit, false)
}

func (s *SinaKLineApi) getKLineDataContext(ctx context.Context, stockCode, klt string, limit int, activity bool) *[]KLineData {
	scale := sinaScaleFromKlt(klt)
	if scale == "" {
		logger.SugaredLogger.Warnf("SinaKLine: unsupported klt %s", klt)
		return nil
	}
	if limit <= 0 {
		limit = 500
	}
	if limit > 1023 {
		limit = 1023
	}
	quoteInput := strings.TrimSpace(stockCode)
	if strings.HasSuffix(strings.ToUpper(quoteInput), ".SS") {
		quoteInput = quoteInput[:len(quoteInput)-3] + ".SH"
	}
	symbol, _ := contract.NormalizeQuoteCode(quoteInput)
	if symbol == "" {
		logger.SugaredLogger.Errorf("SinaKLine: invalid stock code: %s", stockCode)
		return nil
	}

	ts := time.Now().UnixMilli()
	callback := fmt.Sprintf("callback_%d", ts)
	baseURL := "https://quotes.sina.cn/cn/api/jsonp_v2.php/" + callback + "/CN_MarketDataService.getKLineData"
	params := url.Values{}
	params.Set("symbol", symbol)
	params.Set("scale", scale)
	params.Set("ma", "no")
	params.Set("datalen", fmt.Sprintf("%d", limit))
	reqURL := fmt.Sprintf("%s?%s", baseURL, params.Encode())

	ctx, cancel := kLineRequestContext(ctx, s.config)
	defer cancel()
	req := s.client.R().SetContext(ctx)
	req.SetHeader("User-Agent", getRandomUA())
	req.SetHeader("Accept", "*/*")
	req.SetHeader("Referer", "https://finance.sina.com.cn")
	req.SetHeader("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")

	resp, err := req.Get(reqURL)
	if err != nil {
		logger.SugaredLogger.Errorf("SinaKLine HTTP error: %v", err)
		return nil
	}
	if resp.StatusCode() != 200 {
		logger.SugaredLogger.Errorf("SinaKLine HTTP %d", resp.StatusCode())
		return nil
	}

	body := string(resp.Body())
	items := s.parseJSONPResponse(body)
	if items == nil {
		return nil
	}

	converted := s.convertToKLineData(items, klt)
	if activity {
		for i, item := range items {
			converted[i].Volume = kLineActivityField(item.Volume)
		}
	}

	if klt == "101" || klt == "102" || klt == "103" {
		if activity {
			converted = s.appendTodayKLineContext(ctx, converted, stockCode, klt, time.Now().In(market.TradingLocation))
		} else {
			converted = s.appendTodayKLine(converted, stockCode, klt, time.Now().In(market.TradingLocation))
		}
	}

	return &converted
}

var jsonpArrayStartRe = regexp.MustCompile(`\[\s*(?:\{|\])`)

func (s *SinaKLineApi) parseJSONPResponse(body string) []SinaKLineItem {
	var items []SinaKLineItem
	trimmed := strings.TrimSpace(body)

	startLoc := jsonpArrayStartRe.FindStringIndex(trimmed)
	if len(startLoc) == 2 {
		jsonStart := startLoc[0]
		lastBracket := strings.LastIndex(trimmed, "]")
		if lastBracket < jsonStart {
			logger.SugaredLogger.Errorf("SinaKLine: no closing ] found, body prefix: %s", truncateStr(trimmed, 200))
			return nil
		}
		jsonStr := trimmed[jsonStart : lastBracket+1]
		if err := json.Unmarshal([]byte(jsonStr), &items); err != nil {
			logger.SugaredLogger.Errorf("SinaKLine JSONP parse error: %v, jsonStr len=%d, body prefix: %s", err, len(jsonStr), truncateStr(trimmed, 200))
			return nil
		}
		return items
	}

	if err := json.Unmarshal([]byte(trimmed), &items); err != nil {
		logger.SugaredLogger.Errorf("SinaKLine JSON parse error: %v, body prefix: %s", err, truncateStr(trimmed, 200))
		return nil
	}
	return items
}

func truncateStr(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "..."
}

func (s *SinaKLineApi) appendTodayKLine(data []KLineData, stockCode, klt string, now time.Time) []KLineData {
	return s.appendTodayKLineContext(context.Background(), data, stockCode, klt, now)
}

func (s *SinaKLineApi) appendTodayKLineContext(ctx context.Context, data []KLineData, stockCode, klt string, now time.Time) []KLineData {
	if len(data) == 0 {
		return data
	}

	todayStr := now.Format("2006-01-02")

	lastDay := data[len(data)-1].Day
	if len(lastDay) >= 10 && lastDay[:10] == todayStr {
		return data
	}

	hour, minute := now.Hour(), now.Minute()
	if now.Weekday() == time.Saturday || now.Weekday() == time.Sunday {
		return data
	}
	if hour < 9 || (hour == 9 && minute < 30) {
		return data
	}

	quoteInput := strings.TrimSpace(stockCode)
	if strings.HasSuffix(strings.ToUpper(quoteInput), ".SS") {
		quoteInput = quoteInput[:len(quoteInput)-3] + ".SH"
	}
	symbol, ok := contract.NormalizeQuoteCode(quoteInput)
	if !ok {
		return data
	}
	sinaCode := symbol
	if strings.HasPrefix(sinaCode, "bj") {
		sinaCode = "sb" + sinaCode[2:]
	}

	url := fmt.Sprintf("http://hq.sinajs.cn/rn=%d&list=%s", now.UnixMilli(), sinaCode)
	resp, err := s.client.R().
		SetContext(ctx).
		SetHeader("Host", "hq.sinajs.cn").
		SetHeader("Referer", "https://finance.sina.com.cn/").
		SetHeader("User-Agent", getRandomUA()).
		Get(url)
	if err != nil {
		logger.SugaredLogger.Warnf("SinaKLine appendTodayKLine hq error: %v", err)
		return data
	}

	body := GB18030ToUTF8(resp.Body())
	parts := strings.SplitN(body, "\"", 3)
	if len(parts) < 2 {
		return data
	}
	fields := strings.Split(parts[1], ",")
	if len(fields) < 32 {
		return data
	}

	openPrice := strings.TrimSpace(fields[1])
	prevClose := strings.TrimSpace(fields[2])
	curPrice := strings.TrimSpace(fields[3])
	highPrice := strings.TrimSpace(fields[4])
	lowPrice := strings.TrimSpace(fields[5])
	volume := strings.TrimSpace(fields[8])
	amount := strings.TrimSpace(fields[9])
	tradeDate := strings.TrimSpace(fields[30])

	if tradeDate != todayStr {
		return data
	}

	curPriceF, _ := strconv.ParseFloat(curPrice, 64)
	prevCloseF, _ := strconv.ParseFloat(prevClose, 64)
	openF, _ := strconv.ParseFloat(openPrice, 64)
	highF, _ := strconv.ParseFloat(highPrice, 64)
	lowF, _ := strconv.ParseFloat(lowPrice, 64)

	if curPriceF <= 0 || openF <= 0 {
		return data
	}

	day := todayStr
	if klt == "102" {
		_, isoWeek := now.ISOWeek()
		day = fmt.Sprintf("%s-W%02d", now.Format("2006"), isoWeek)
	} else if klt == "103" {
		day = now.Format("2006-01")
	}

	todayKd := KLineData{
		Day:   day,
		Open:  fmt.Sprintf("%.2f", openF),
		Close: fmt.Sprintf("%.2f", curPriceF),
		High:  fmt.Sprintf("%.2f", highF),
		Low:   fmt.Sprintf("%.2f", lowF),
		// Both Sina endpoints report volume in shares. The consumer converts to lots.
		Volume: volume,
		Amount: amount,
	}
	if prevCloseF > 0 {
		todayKd.ChangePercent = fmt.Sprintf("%.2f", (curPriceF-prevCloseF)/prevCloseF*100)
		todayKd.ChangeValue = fmt.Sprintf("%.2f", curPriceF-prevCloseF)
		todayKd.Amplitude = fmt.Sprintf("%.2f", (highF-lowF)/prevCloseF*100)
	}

	if klt == "101" {
		return append(data, todayKd)
	}

	if klt == "102" || klt == "103" {
		lastDayStr := data[len(data)-1].Day
		samePeriod := false
		if klt == "102" {
			samePeriod = lastDayStr == day
		} else if klt == "103" {
			samePeriod = len(lastDayStr) >= 7 && lastDayStr[:7] == day[:7]
		}
		if samePeriod {
			data[len(data)-1] = todayKd
		} else {
			data = append(data, todayKd)
		}
	}

	return data
}

func (s *SinaKLineApi) convertToKLineData(items []SinaKLineItem, klt string) []KLineData {
	result := make([]KLineData, 0, len(items))
	for i, item := range items {
		kd := KLineData{
			Day:    item.Day,
			Open:   safeStr(item.Open),
			Close:  safeStr(item.Close),
			High:   safeStr(item.High),
			Low:    safeStr(item.Low),
			Volume: safeStr(item.Volume),
		}
		if i > 0 {
			prevClose, _ := parseFloatToFloat(items[i-1].Close)
			curClose, _ := parseFloatToFloat(item.Close)
			curHigh, _ := parseFloatToFloat(item.High)
			curLow, _ := parseFloatToFloat(item.Low)
			if prevClose > 0 {
				kd.ChangePercent = fmt.Sprintf("%.2f", (curClose-prevClose)/prevClose*100)
				kd.ChangeValue = fmt.Sprintf("%.2f", curClose-prevClose)
			}
			if prevClose > 0 {
				kd.Amplitude = fmt.Sprintf("%.2f", (curHigh-curLow)/prevClose*100)
			}
		}
		result = append(result, kd)
	}
	return result
}

func safeStr(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || s == "-" || s == "null" {
		return "0"
	}
	return s
}

type TencentKLineApi struct {
	client *resty.Client
	config *SettingConfig
}

type TencentKLineResponse struct {
	Code int    `json:"code"`
	Msg  string `json:"msg"`
	Data map[string]struct {
		Day      [][]json.RawMessage `json:"day,omitempty"`
		Week     [][]json.RawMessage `json:"week,omitempty"`
		Month    [][]json.RawMessage `json:"month,omitempty"`
		Qfqday   [][]json.RawMessage `json:"qfqday,omitempty"`
		Qfqweek  [][]json.RawMessage `json:"qfqweek,omitempty"`
		Qfqmonth [][]json.RawMessage `json:"qfqmonth,omitempty"`
	} `json:"data"`
}

const tencentKLineEndpoint = "https://web.ifzq.gtimg.cn/appstock/app/fqkline/get"

func NewTencentKLineApi(config *SettingConfig) *TencentKLineApi {
	return &TencentKLineApi{
		client: kLineHTTPClient(),
		config: config,
	}
}

func tencentPeriodFromKlt(klt string) string {
	switch klt {
	case "101":
		return "day"
	case "102":
		return "week"
	case "103":
		return "month"
	default:
		return ""
	}
}

func (t *TencentKLineApi) GetKLineData(stockCode, klt string, limit int) *[]KLineData {
	result := t.getKLineResult(stockCode, klt, limit)
	if result == nil {
		return nil
	}
	return result.Data
}

func (t *TencentKLineApi) getKLineResult(stockCode, klt string, limit int) *KLineSourceResult {
	return t.getKLineResultContext(context.Background(), stockCode, klt, limit, false)
}

func (t *TencentKLineApi) getKLineResultContext(ctx context.Context, stockCode, klt string, limit int, activity bool) *KLineSourceResult {
	period := tencentPeriodFromKlt(klt)
	if period == "" {
		logger.SugaredLogger.Warnf("TencentKLine: unsupported klt %s (only day/week/month)", klt)
		return nil
	}
	if limit <= 0 {
		limit = 500
	}
	if limit > 800 {
		limit = 800
	}
	quoteInput := strings.TrimSpace(stockCode)
	if strings.HasSuffix(strings.ToUpper(quoteInput), ".SS") {
		quoteInput = quoteInput[:len(quoteInput)-3] + ".SH"
	}
	symbol, _ := contract.NormalizeQuoteCode(quoteInput)
	// Tencent uses us<TICKER>; contract's desktop/Sina quote form is gb_<ticker>.
	if ticker, us := strings.CutPrefix(symbol, "gb_"); us {
		symbol = "us" + strings.ToUpper(ticker)
	}
	if symbol == "" {
		logger.SugaredLogger.Errorf("TencentKLine: invalid stock code: %s", stockCode)
		return nil
	}

	varName := fmt.Sprintf("kline_%sqfq", period)
	param := fmt.Sprintf("%s,%s,,,%d,qfq", symbol, period, limit)
	params := url.Values{}
	params.Set("_var", varName)
	params.Set("param", param)
	reqURL := tencentKLineEndpoint + "?" + params.Encode()

	ctx, cancel := kLineRequestContext(ctx, t.config)
	defer cancel()
	req := t.client.R().SetContext(ctx)
	req.SetHeader("User-Agent", getRandomUA())
	req.SetHeader("Accept", "*/*")
	req.SetHeader("Referer", "https://gu.qq.com")

	resp, err := req.Get(reqURL)
	if err != nil {
		logger.SugaredLogger.Errorf("TencentKLine HTTP error: %v", err)
		return nil
	}
	if resp.StatusCode() != 200 {
		logger.SugaredLogger.Errorf("TencentKLine HTTP %d", resp.StatusCode())
		return nil
	}

	body := string(resp.Body())
	jsonStr := t.stripVarPrefix(body, varName)
	if jsonStr == "" {
		logger.SugaredLogger.Errorf("TencentKLine: failed to strip var prefix, body prefix: %s", truncateStr(body, 200))
		return nil
	}
	if activity {
		result, err := t.decodeActivityDay([]byte(jsonStr), symbol)
		if err != nil {
			logger.SugaredLogger.Errorf("TencentKLine daily activity parse error: %v", err)
		}
		return result
	}

	var tResp TencentKLineResponse
	if err := json.Unmarshal([]byte(jsonStr), &tResp); err != nil {
		logger.SugaredLogger.Errorf("TencentKLine JSON parse error: %v", err)
		return nil
	}
	if tResp.Code != 0 {
		logger.SugaredLogger.Errorf("TencentKLine API error: code=%d msg=%s", tResp.Code, tResp.Msg)
		return nil
	}

	return t.extractKLineData(&tResp, symbol, period)
}

func (t *TencentKLineApi) stripVarPrefix(body, varName string) string {
	trimmed := strings.TrimSpace(body)
	prefix := varName + "="
	if strings.HasPrefix(trimmed, prefix) {
		return strings.TrimSuffix(strings.TrimPrefix(trimmed, prefix), ";")
	}
	return trimmed
}

func (t *TencentKLineApi) extractKLineData(tResp *TencentKLineResponse, symbol, period string) *KLineSourceResult {
	stock, ok := tResp.Data[symbol]
	if !ok {
		return nil
	}
	var adjusted, unadjusted [][]json.RawMessage
	switch period {
	case "day":
		adjusted, unadjusted = stock.Qfqday, stock.Day
	case "week":
		adjusted, unadjusted = stock.Qfqweek, stock.Week
	case "month":
		adjusted, unadjusted = stock.Qfqmonth, stock.Month
	}
	// Reuse the existing six-column parser (also used by the activity path).
	decode := func(raw [][]json.RawMessage) tencentStockDayRows {
		body, err := json.Marshal(raw)
		if err != nil {
			return nil
		}
		var rows tencentStockDayRows
		if err := rows.UnmarshalJSON(body); err != nil {
			return nil
		}
		return rows
	}
	result := t.selectKLineRows(decode(adjusted), decode(unadjusted))
	if result != nil {
		for i := range *result.Data {
			bar := &(*result.Data)[i]
			bar.VolumeUnit = "hands"
			if strings.HasPrefix(symbol, "sh688") || strings.HasPrefix(symbol, "sh689") {
				if volume, ok := kLineNonnegative(bar.Volume); ok {
					bar.Volume = strconv.FormatFloat(volume/100, 'f', -1, 64)
				}
			}
		}
	}
	return result
}

func (t *TencentKLineApi) selectKLineRows(adjusted, unadjusted [][]string) *KLineSourceResult {
	rows := adjusted
	adjustment := "qfq"
	if len(rows) == 0 && unadjusted != nil {
		rows = unadjusted
		adjustment = "none"
	}
	if rows == nil {
		return nil
	}
	converted := t.convertRowsToKLineData(rows)
	if len(rows) > 0 && len(converted) == 0 {
		return nil
	}
	return &KLineSourceResult{Data: &converted, Source: "tencent", Adjustment: adjustment}
}

func (t *TencentKLineApi) convertRowsToKLineData(rows [][]string) []KLineData {
	result := make([]KLineData, 0, len(rows))
	for _, row := range rows {
		if len(row) < 6 {
			continue
		}
		kd := KLineData{
			Day:    row[0],
			Open:   safeStr(row[1]),
			Close:  safeStr(row[2]),
			High:   safeStr(row[3]),
			Low:    safeStr(row[4]),
			Volume: safeStr(row[5]),
			Amount: "",
		}
		if len(result) > 0 {
			prevClose, _ := parseFloatToFloat(result[len(result)-1].Close)
			curClose, _ := parseFloatToFloat(row[2])
			curHigh, _ := parseFloatToFloat(row[3])
			curLow, _ := parseFloatToFloat(row[4])
			if prevClose > 0 {
				kd.ChangePercent = fmt.Sprintf("%.2f", (curClose-prevClose)/prevClose*100)
				kd.ChangeValue = fmt.Sprintf("%.2f", curClose-prevClose)
				kd.Amplitude = fmt.Sprintf("%.2f", (curHigh-curLow)/prevClose*100)
			}
		}
		result = append(result, kd)
	}
	return result
}

type KLineSourceResult struct {
	Data               *[]KLineData                  `json:"data"`
	Name               string                        `json:"name,omitempty"`
	Source             string                        `json:"source"`
	Adjustment         string                        `json:"adjustment,omitempty"`
	Status             string                        `json:"status,omitempty"`
	Issues             []contract.Issue              `json:"issues,omitempty"`
	Note               string                        `json:"note,omitempty"`
	Cached             bool                          `json:"cached,omitempty"`
	Stale              bool                          `json:"stale,omitempty"`
	Provisional        bool                          `json:"provisional,omitempty"`
	FetchedAt          string                        `json:"fetchedAt,omitempty"`
	HistoryExhausted   bool                          `json:"historyExhausted,omitempty"`
	OriginalQFQ        bool                          `json:"originalQfq,omitempty"`
	ProviderQFQ        bool                          `json:"providerQfq,omitempty"`
	ProviderQFQSince   string                        `json:"providerQfqSince,omitempty"`
	ProviderQFQThrough string                        `json:"providerQfqThrough,omitempty"`
	SourceIndicators   []screener.SourceIndicatorRow `json:"sourceIndicators,omitempty"`
}

// eastMoneyAdjustFromFlag 将前端复权标识转为东方财富 API 的 fqt 参数值。
// "qfq"→"1"(前复权)、"hfq"→"2"(后复权)、"none"/"0"→"0"(不复权)；
// 空串或无法识别时返回空串，保留 EastMoney API 默认行为（兼容旧调用方）。
func eastMoneyAdjustFromFlag(adjustFlag string) string {
	switch strings.ToLower(strings.TrimSpace(adjustFlag)) {
	case "qfq":
		return "1"
	case "hfq":
		return "2"
	case "none", "0":
		return "0"
	default:
		return ""
	}
}

// FetchKLineWithFallback 按 MAC、东财、新浪、腾讯、通达信的优先顺序读取可用周期。
// adjustFlag 可选，控制复权类型："qfq"前复权、"hfq"后复权、"none"/"0"不复权；
// 未传时各数据源保持原有默认行为（A股 MAC/通达信默认前复权，港股默认不复权，EastMoney 走 API 默认）。
// 注意：adjustFlag 对新浪/腾讯都不生效，但两家的口径不同——
// 新浪请求只有 symbol/scale/ma/datalen，不带任何复权参数，返回的是**不复权**价
// （2026-11-08 实测 sh600519 2025-10-28 收盘 1445.000，与东财 fqt=0 一致、与 fqt=1 的 1393.02 不同）；
// 腾讯日周月请求固定带 qfq，按源回包 Adjustment 记录；原生分钟明确不复权。
// 港美股 ExKLine2 协议不支持复权，同样是不复权。
func FetchKLineWithFallback(stockCode, _ string, klt string, limit int, end string, adjustFlag ...string) *KLineSourceResult {
	return fetchKLineWithFallbackContext(context.Background(), stockCode, klt, limit, end, false, adjustFlag...)
}

func fetchKLineWithFallbackContext(ctx context.Context, stockCode, klt string, limit int, end string, activity bool, adjustFlag ...string) *KLineSourceResult {
	flag := adjustFlagFromVariadic(adjustFlag...)
	end = strings.TrimSpace(end)
	if board, ok := contract.NormalizeBoardCode(strings.TrimPrefix(strings.TrimSpace(stockCode), "90.")); ok {
		result := fetchFromEastMoneyContext(ctx, board, klt, limit, end, flag, activity)
		PopulateKLineSourceIndicators(result, stockCode, klt, false)
		return result
	}
	through := end
	if day, err := time.Parse(time.DateOnly, end); err == nil {
		through = day.AddDate(0, 0, -1).Format(time.DateOnly)
	}
	if result, handled := SharedDailyKLine(ctx, stockCode, klt, limit, flag, through, ""); handled {
		return result
	}
	// 分页标记：end 非空表示图表向左拖动「取更早历史」。
	// MAC 通过 GetMACKLineDataBefore 深取后按 end 过滤，具备日期分页能力；
	// 新浪/腾讯/通达信不支持 end（会原样返回最新一段，合并后 added=0），分页请求不走它们。
	paged := end != ""
	minute := market.IsKLineMinutePeriod(klt)
	if minute {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 14*time.Second)
		defer cancel()
	}
	_, bounded := ctx.Deadline()
	macSlots, tdxSlots := minuteMACSlots, minuteTDXSlots
	macBudget, eastBudget, sinaBudget, tencentBudget, tdxBudget :=
		5*time.Second, 2*time.Second, 2500*time.Millisecond, 3500*time.Millisecond, time.Second
	if activity {
		macSlots, tdxSlots = activityMACSlots, activityTDXSlots
		// 缓存或官方下载失败后，保留足够时间依序尝试所有旧来源。
		macBudget, eastBudget, sinaBudget, tencentBudget, tdxBudget =
			1400*time.Millisecond, 1200*time.Millisecond, 1100*time.Millisecond, time.Second, 500*time.Millisecond
	}
	source := func(timeout time.Duration, fetch func(context.Context) *KLineSourceResult) func() *KLineSourceResult {
		if !bounded {
			return func() *KLineSourceResult { return fetch(ctx) }
		}
		return withinKLineBudget(ctx, timeout, fetch)
	}
	sources := []func() *KLineSourceResult{
		source(macBudget, func(ctx context.Context) *KLineSourceResult {
			if bounded {
				return guardedMinuteSDK(ctx, macSlots, func() *KLineSourceResult { return fetchFromMACContext(ctx, stockCode, klt, limit, end, flag) })
			}
			return fetchFromMACWithTimeout(stockCode, klt, limit, end, 5*time.Second, flag)
		}),
		source(eastBudget, func(ctx context.Context) *KLineSourceResult {
			return fetchFromEastMoneyContext(ctx, stockCode, klt, limit, end, flag, activity)
		}),
	}
	// 分页只有 MAC 和东财支持 end。港美股、中证和海外指数也只用这两条来源。
	if !paged && !IsHKStockCode(stockCode) && !IsUSStockCode(stockCode) && !IsCSIIndexCode(stockCode) && !IsGlobalIndexCode(stockCode) {
		if sinaScaleFromKlt(klt) != "" {
			sources = append(sources, source(sinaBudget, func(ctx context.Context) *KLineSourceResult {
				return fetchFromSinaContext(ctx, stockCode, klt, limit, activity)
			}))
		}
		if minute {
			if code, ok := contract.NormalizeCode(stockCode); ok && (strings.HasPrefix(code, "sh") || strings.HasPrefix(code, "sz")) {
				sources = append(sources, source(tencentBudget, func(ctx context.Context) *KLineSourceResult { return fetchFromTencentMinute(ctx, code, klt, limit) }))
			}
		} else if tencentPeriodFromKlt(klt) != "" {
			sources = append(sources, source(tencentBudget, func(ctx context.Context) *KLineSourceResult {
				if !activity {
					return fetchFromTencent(stockCode, klt, limit)
				}
				return NewTencentKLineApi(kLineSourceConfig(ctx)).getKLineResultContext(ctx, stockCode, klt, limit, true)
			}))
		}
		sources = append(sources, source(tdxBudget, func(ctx context.Context) *KLineSourceResult {
			if bounded {
				return guardedMinuteSDK(ctx, tdxSlots, func() *KLineSourceResult { return fetchFromTdxContext(ctx, stockCode, klt, limit, flag) })
			}
			return fetchFromTdx(stockCode, klt, limit, flag)
		}))
	}
	if minute || klt == "104" || klt == "106" {
		for i, fetch := range sources {
			sources[i] = func() *KLineSourceResult {
				result := fetch()
				if result != nil && result.Data != nil && !(minute && result.Source == "tencent") && !hasKLinePeriodIdentity(*result.Data, klt) {
					logger.SugaredLogger.Warnf("K 线周期时间不匹配: code=%s klt=%s source=%s", stockCode, klt, result.Source)
					return nil
				}
				if minute && result != nil && result.Adjustment == "" {
					result.Adjustment = "unknown"
				}
				return result
			}
		}
	}
	result := fetchKLineSources(sources, klt)
	if result == nil {
		logger.SugaredLogger.Warnf("K 线数据源均不可用: code=%s klt=%s end=%s", stockCode, klt, end)
	} else {
		PopulateKLineSourceIndicators(result, stockCode, klt, false)
	}
	return result
}

func withinKLineBudget(parent context.Context, budget time.Duration, fetch func(context.Context) *KLineSourceResult) func() *KLineSourceResult {
	return func() *KLineSourceResult {
		if parent.Err() != nil {
			return nil
		}
		ctx, cancel := context.WithTimeout(parent, budget)
		defer cancel()
		result := fetch(ctx)
		if ctx.Err() != nil {
			return nil
		}
		return result
	}
}

// The TDX SDK has no cancellable request. Timed-out calls keep their slots until they actually finish.
var minuteMACSlots, minuteTDXSlots = make(chan struct{}, 1), make(chan struct{}, 1)
var activityMACSlots, activityTDXSlots = make(chan struct{}, 1), make(chan struct{}, 1)

func guardedMinuteSDK(ctx context.Context, slots chan struct{}, fetch func() *KLineSourceResult) *KLineSourceResult {
	if ctx.Err() != nil {
		return nil
	}
	select {
	case slots <- struct{}{}:
	default:
		return nil
	}
	result := make(chan *KLineSourceResult, 1)
	go func() {
		defer func() { <-slots }()
		if ctx.Err() != nil {
			return
		}
		result <- fetch()
	}()
	select {
	case got := <-result:
		return got
	case <-ctx.Done():
		return nil
	}
}

// An upstream may answer an unsupported native period with a valid but different series.
func hasKLinePeriodIdentity(rows []KLineData, klt string) bool {
	if market.IsKLineMinutePeriod(klt) {
		stamps := make([]string, 0, len(rows))
		for _, row := range rows {
			stamps = append(stamps, row.Day)
		}
		return market.HasKLineMinuteIdentity(stamps, klt)
	}
	var previousKey string
	for _, row := range rows {
		stamp, ok := contract.NormalizeAsOf(row.Day, "", "")
		if !ok {
			return false
		}
		key := stamp[:4]
		if klt == "104" {
			month, _ := strconv.Atoi(stamp[5:7])
			key = fmt.Sprintf("%s-%d", key, (month-1)/3+1)
		}
		if key <= previousKey {
			return false
		}
		previousKey = key
	}
	return true
}

// 继续查找有行情的来源。全程只有有效空包时保留第一个来源，全程失败时返回 nil。
func fetchKLineSources(sources []func() *KLineSourceResult, klt ...string) *KLineSourceResult {
	var empty *KLineSourceResult
	period := "101"
	if len(klt) > 0 && klt[0] != "" {
		period = klt[0]
	}
	for _, fetch := range sources {
		result := fetch()
		if result == nil || result.Data == nil {
			continue
		}
		if len(*result.Data) > 0 {
			fillVolumeRatio(result.Data, period, time.Now())
			return result
		}
		if empty == nil {
			empty = result
		}
	}
	return empty
}

// fillVolumeRatio 只比较五个完整交易日；分钟和当日尚未收盘的日线不造量比。
func fillVolumeRatio(data *[]KLineData, klt string, now time.Time) {
	if data == nil || klt != "101" || len(*data) < 6 {
		return
	}
	list := *data
	localNow := now.In(TradingLocation)
	today := localNow.Format(time.DateOnly)
	for i := 5; i < len(list); i++ {
		if list[i].VolumeRatio != "" {
			continue
		}
		day, ok := contract.NormalizeAsOf(list[i].Day, "", "")
		if !ok {
			continue
		}
		day = day[:len(time.DateOnly)]
		if day > today || day == today && localNow.Hour()*60+localNow.Minute() < market.MinuteAfternoonClose {
			continue
		}
		curVol, err := strconv.ParseFloat(list[i].Volume, 64)
		if err != nil || curVol <= 0 {
			continue
		}
		var sum float64
		validDays := 0
		for j := i - 5; j < i; j++ {
			v, err := strconv.ParseFloat(list[j].Volume, 64)
			if err == nil && v > 0 {
				sum += v
				validDays++
			}
		}
		if validDays == 5 {
			avg := sum / 5
			if avg > 0 {
				list[i].VolumeRatio = fmt.Sprintf("%.2f", curVol/avg)
			}
		}
	}
}

func fetchFromEastMoneyContext(ctx context.Context, stockCode, klt string, limit int, end string, adjustFlag string, activity bool) *KLineSourceResult {
	api := NewEastMoneyKLineApi(kLineSourceConfig(ctx))
	emAdjust := eastMoneyAdjustFromFlag(adjustFlag)
	data := api.getKLineDataBeforeContext(ctx, stockCode, klt, emAdjust, limit, end, activity)
	return &KLineSourceResult{Data: data, Source: "eastmoney"}
}

func fetchFromSina(stockCode, klt string, limit int) *KLineSourceResult {
	return fetchFromSinaContext(context.Background(), stockCode, klt, limit, false)
}

func fetchFromSinaContext(ctx context.Context, stockCode, klt string, limit int, activity bool) *KLineSourceResult {
	api := NewSinaKLineApi(kLineSourceConfig(ctx))
	data := api.getKLineDataContext(ctx, stockCode, klt, limit, activity)
	result := &KLineSourceResult{Data: data, Source: "sina"}
	if market.IsKLineMinutePeriod(klt) {
		result.Adjustment = "none"
	}
	return result
}

// Source deadlines already control HTTP. Skip legacy settings and browser discovery on bounded calls.
func kLineSourceConfig(ctx context.Context) *SettingConfig {
	if _, bounded := ctx.Deadline(); bounded {
		return nil
	}
	return GetSettingConfig()
}

func fetchFromTencent(stockCode, klt string, limit int) *KLineSourceResult {
	api := NewTencentKLineApi(GetSettingConfig())
	return api.getKLineResult(stockCode, klt, limit)
}

func fetchFromTencentMinute(ctx context.Context, stockCode, klt string, limit int) *KLineSourceResult {
	bars, err := market.TencentMinuteRaw(ctx, stockCode, klt, limit)
	if err != nil {
		logger.SugaredLogger.Warnf("腾讯分钟线不可用: code=%s klt=%s: %v", stockCode, klt, err)
		return nil
	}
	rows := make([]KLineData, 0, len(bars))
	decimal := func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
	for i, b := range bars {
		row := KLineData{Day: b.Time, Open: decimal(b.Open), Close: decimal(b.Close), High: decimal(b.High), Low: decimal(b.Low)}
		if b.VolumeHands != nil {
			row.Volume = decimal(*b.VolumeHands)
		}
		// mkline supplies no turnover amount. Neither the trailing fields nor price times volume are amounts.
		if i > 0 {
			previous := bars[i-1].Close
			row.ChangePercent = fmt.Sprintf("%.2f", (b.Close/previous-1)*100)
			row.ChangeValue = decimal(b.Close - previous)
		}
		rows = append(rows, row)
	}
	return &KLineSourceResult{Data: &rows, Source: "tencent", Adjustment: "none"}
}

func fetchFromTdx(stockCode, klt string, limit int, adjustFlag string) *KLineSourceResult {
	return fetchFromTdxContext(context.Background(), stockCode, klt, limit, adjustFlag)
}

func fetchFromTdxContext(ctx context.Context, stockCode, klt string, limit int, adjustFlag string) *KLineSourceResult {
	api := NewTdxKLineApi()
	data := api.getKLineDataContext(ctx, stockCode, klt, limit, adjustFlag)
	return &KLineSourceResult{Data: data, Source: "tdx"}
}

func fetchFromMAC(stockCode, klt string, limit int, end string, adjustFlag string) *KLineSourceResult {
	return fetchFromMACContext(context.Background(), stockCode, klt, limit, end, adjustFlag)
}

func fetchFromMACContext(ctx context.Context, stockCode, klt string, limit int, end string, adjustFlag string) *KLineSourceResult {
	api := NewTdxKLineApi()
	var data *[]KLineData
	if strings.TrimSpace(end) == "" {
		data = api.getMACKLineDataContext(ctx, stockCode, klt, limit, adjustFlag)
	} else {
		data = api.getMACKLineDataBeforeContext(ctx, stockCode, klt, limit, end, adjustFlag)
	}
	return &KLineSourceResult{Data: data, Source: "tdx-mac"}
}

func fetchFromMACWithTimeout(stockCode, klt string, limit int, end string, timeout time.Duration, adjustFlag string) *KLineSourceResult {
	type result struct {
		rs *KLineSourceResult
		ok bool
	}
	ch := make(chan result, 1)
	go func() {
		rs := fetchFromMAC(stockCode, klt, limit, end, adjustFlag)
		ch <- result{rs: rs, ok: true}
	}()

	select {
	case r := <-ch:
		return r.rs
	case <-time.After(timeout):
		logger.SugaredLogger.Warnf("fetchFromMAC 超时 (%v)，降级到下一个数据源: code=%s klt=%s", timeout, stockCode, klt)
		return nil
	}
}

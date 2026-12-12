package data

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/logger"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"io"
	"math/rand"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/duke-git/lancet/v2/convertor"
	"github.com/duke-git/lancet/v2/validator"
	"github.com/go-resty/resty/v2"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market/egress"
	uaFake "github.com/lib4u/fake-useragent"
)

// trends2HostIdx 上次成功的 trends2 域名索引（0=push2his 1=push2delay）。
// push2his 被限流期间（高频轮询易触发，表现为 EOF）直接从兜底域开始，避免每次请求都先撞墙
var trends2HostIdx = &market.Trends2HostIndex

// 模拟 Windows 上 Chrome 从 quote.eastmoney.com 请求 push2his 行情接口（与 DevTools Network 常见字段对齐）。
// 不显式设置 Accept-Encoding：由 net/http 默认协商 gzip 并自动解压；若声明 br/zstd 而 Transport 不解压会导致乱码/失败。
// getRandomUA 随机返回一个 User-Agent（使用 fake-useragent 库）
func getRandomUA() string {
	ua, _ := uaFake.New()
	if ua != nil {
		randomUA := ua.Filter().Platform("desktop").Get()
		//logger.SugaredLogger.Infof("User-Agent: %s", randomUA)
		return randomUA
	}
	// 如果库获取失败，返回备用 UA
	return "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
}

// Enhanced headers with more realistic browser characteristics
func setEastMoneyKlineBrowserHeaders(r *resty.Request, referer string) {
	r.SetHeader("User-Agent", getRandomUA())
	r.SetHeader("Accept", "*/*")
	r.SetHeader("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
	r.SetHeader("Connection", "keep-alive")
	r.SetHeader("Referer", referer)
}

// fetchKLineJSONBytesByHTTP 每次调用均发起真实 GET，不缓存 K 线响应；cookieHeader 仅来自 chromedp 缓存或当次刷新。
// 由于 Transport 设置了 DisableCompression=true，需要手动处理 gzip 解压。
func (receiver *EastMoneyKLineApi) fetchKLineJSONBytesByHTTP(ctx context.Context, reqURL string) ([]byte, error) {
	ctx, cancel := kLineRequestContext(ctx, receiver.config)
	defer cancel()
	req := receiver.client.R().SetContext(ctx)
	setEastMoneyKlineBrowserHeaders(req, "https://quote.eastmoney.com")
	// 使用缓存的 Cookie，pageURL 参数传空字符串由函数内部使用默认值
	//cookieHeader, err := FetchEastMoneyCookiesViaChromedp("", time.Second*5, reqURL)
	//if err != nil {
	//	logger.SugaredLogger.Errorf("FetchEastMoneyCookiesViaChromedp error: %v", err)
	//}
	//if err == nil {
	//	//logger.SugaredLogger.Infof("Cookie: %s", cookieHeader)
	//	req.SetHeader("Cookie", cookieHeader)
	//}

	resp, err := req.Get(reqURL)
	if err != nil {
		logger.SugaredLogger.Errorf("HTTP error: %v", err)
		return nil, err
	}
	if resp.StatusCode() != 200 {
		b := resp.Body()
		if len(b) > 500 {
			b = b[:500]
		}
		return nil, fmt.Errorf("HTTP %d: %q", resp.StatusCode(), string(b))
	}

	// 读取响应体
	rawBody := resp.Body()

	// 检查 Content-Encoding 并处理 gzip 压缩
	contentEncoding := resp.Header().Get("Content-Encoding")
	if strings.ToLower(contentEncoding) == "gzip" {
		reader, err := gzip.NewReader(bytes.NewReader(rawBody))
		if err != nil {
			return nil, fmt.Errorf("gzip.NewReader error: %w", err)
		}
		defer reader.Close()
		decompressed, err := io.ReadAll(reader)
		if err != nil {
			return nil, fmt.Errorf("gzip decompress error: %w", err)
		}
		return decompressed, nil
	}

	return rawBody, nil
}

// @Author spark
// @Date 2026/3/15
// @Desc 东方财富 K 线数据 API 工具

// EastMoneyKLineApi 东方财富 K 线 API 结构体
type EastMoneyKLineApi struct {
	client *resty.Client
	config *SettingConfig
}

// KLineType K 线类型枚举
type KLineType string

const (
	KLineType1Min     KLineType = "1"   // 1 分钟
	KLineType5Min     KLineType = "5"   // 5 分钟
	KLineType15Min    KLineType = "15"  // 15 分钟
	KLineType30Min    KLineType = "30"  // 30 分钟
	KLineType60Min    KLineType = "60"  // 60 分钟
	KLineType120Min   KLineType = "120" // 120 分钟
	KLineTypeDay      KLineType = "101" // 日 K
	KLineTypeWeek     KLineType = "102" // 周 K
	KLineTypeMonth    KLineType = "103" // 月 K
	KLineTypeQuarter  KLineType = "104" // 季 K
	KLineTypeHalfYear KLineType = "105" // 半年 K
	KLineTypeYear     KLineType = "106" // 年 K
)

// EastMoneyKLineResponse 东方财富 K 线响应结构
type EastMoneyKLineResponse struct {
	Rc      int    `json:"rc"` // 接口实际返回 rc，成功为 0
	Version string `json:"version"`
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		ID       int      `json:"id"`
		Klines   []string `json:"klines"` // K 线数据数组，逗号分隔的字符串
		Name     string   `json:"name"`
		Code     string   `json:"code"`
		Market   any      `json:"market"`
		Period   string   `json:"period"`
		Pair     int      `json:"pair"`
		PrePrice string   `json:"prePrice"`
	} `json:"data"`
}

// CallAuctionData 竞价数据结构
type CallAuctionData struct {
	Time         string // 时间 (HH:MM:SS)
	Price        string // 撮合价格
	Volume       string // 撮合数量 (手)
	Amount       string // 撮合金额 (元)
	ChangeNum    string // 增减量
	ChangeRatio  string // 增减比例 (%)
	MatchedVol   string // 匹配量
	UnmatchedVol string // 未匹配量
	AskPrice1    string // 卖一价
	AskVol1      string // 卖一量
	BidPrice1    string // 买一价
	BidVol1      string // 买一量
}

// NewEastMoneyKLineApi 创建东方财富 K 线 API 实例
func NewEastMoneyKLineApi(config *SettingConfig) *EastMoneyKLineApi {

	//// 配置强制 IPv4 优先的 Transport，解决 IPv6 连接问题
	//dialer := &net.Dialer{
	//	Timeout:       10 * time.Second,
	//	KeepAlive:     30 * time.Second,
	//	DualStack:     false, // 禁用双栈
	//	FallbackDelay: -1,    // 禁用 Happy Eyeballs
	//}
	//
	//client.SetTransport(&http.Transport{
	//	DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
	//		// 强制只使用 IPv4
	//		host, port, err := net.SplitHostPort(addr)
	//		if err != nil {
	//			return nil, err
	//		}
	//		// 解析 A 记录（IPv4）
	//		ips, err := net.DefaultResolver.LookupIP(ctx, "ip4", host)
	//		if err != nil {
	//			return nil, err
	//		}
	//		if len(ips) == 0 {
	//			return nil, fmt.Errorf("no IPv4 address found for %s", host)
	//		}
	//		ipv4 := ips[0].String()
	//		return dialer.DialContext(ctx, "tcp4", net.JoinHostPort(ipv4, port))
	//	},
	//	TLSClientConfig: &tls.Config{
	//		MinVersion: tls.VersionTLS12,
	//		ServerName: "push2his.eastmoney.com",
	//	},
	//	DisableCompression:  true, // 禁用自动压缩，手动处理 gzip
	//	MaxIdleConns:        100,
	//	MaxIdleConnsPerHost: 10,
	//	IdleConnTimeout:     90 * time.Second,
	//	ForceAttemptHTTP2:   false, // 强制使用 HTTP/1.1
	//})
	//
	return &EastMoneyKLineApi{
		client: kLineHTTPClient(),
		config: config,
	}
}

// K-line calls share the configured connection pool, rather than a client whose timeout other callers mutate.
var kLineHTTPClient = sync.OnceValue(func() *resty.Client {
	return resty.NewWithClient(&http.Client{Transport: egress.Transport()})
})

func kLineRequestContext(ctx context.Context, config *SettingConfig) (context.Context, context.CancelFunc) {
	if _, bounded := ctx.Deadline(); bounded || config == nil || config.Settings == nil || config.CrawlTimeOut <= 0 {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, time.Duration(config.CrawlTimeOut)*time.Second)
}

// GetKLineData 获取 K 线数据（最新一段，等价于 end=20500101）
func (receiver *EastMoneyKLineApi) GetKLineData(stockCode, kLineType, adjustFlag string, days int) *[]KLineData {
	return receiver.GetKLineDataBefore(stockCode, kLineType, adjustFlag, days, "20500101")
}

// GetKLineDataBefore 获取 end 时间点之前的 limit 根 K 线。
// end 为空或 "20500101" 表示取到最新；否则为东方财富格式：日/周等为 YYYYMMDD，分钟线多为 YYYYMMDDHHmmss（与 f51 字段一致即可）。
func (receiver *EastMoneyKLineApi) GetKLineDataBefore(stockCode, kLineType, adjustFlag string, limit int, end string) *[]KLineData {
	return receiver.getKLineDataBeforeContext(context.Background(), stockCode, kLineType, adjustFlag, limit, end, false)
}

func (receiver *EastMoneyKLineApi) getKLineDataBeforeContext(ctx context.Context, stockCode, kLineType, adjustFlag string, limit int, end string, activity bool) *[]KLineData {
	// 转换股票代码格式
	secid := eastmoneyKLineSecID(stockCode)
	if secid == "" {
		logger.SugaredLogger.Errorf("invalid stock code: %s", stockCode)
		return nil
	}

	if limit <= 0 {
		return nil
	}
	if strings.TrimSpace(end) == "" {
		end = "20500101"
	}

	// 构建 fields 参数
	fields := "f51,f52,f53,f54,f55,f56,f57,f58,f59,f60,f61,f116"
	if adjustFlag != "" {
		fields = "f51,f52,f53,f54,f55,f56,f57,f58,f59,f60,f61,f116,f113,f114,f115"
	}

	// 构建 URL
	baseURL := "https://push2his.eastmoney.com/api/qt/stock/kline/get"
	params := url.Values{}
	params.Set("secid", secid)
	params.Set("klt", kLineType)
	params.Set("fqt", adjustFlag)
	params.Set("end", end)
	params.Set("lmt", convertor.ToString(limit))
	params.Set("fields1", "f1,f2,f3,f4,f5,f6")
	params.Set("fields2", fields)
	params.Set("wbp2u", "|0|0|0|web")
	params.Set("_", fmt.Sprintf("%d", time.Now().UnixMilli()))

	reqURL := fmt.Sprintf("%s?%s", baseURL, params.Encode())

	//logger.SugaredLogger.Infof("GetKLineDataBefore url: %s", reqURL)

	if receiver.config != nil && strings.TrimSpace(receiver.config.BrowserPath) == "" {
		logger.SugaredLogger.Infof("东财 K 线未配置 BrowserPath，HTTP 请求不带 chromedp cookie")
	}

	var body []byte
	var fetchErr error
	body, fetchErr = receiver.fetchKLineJSONBytesByHTTP(ctx, reqURL)

	if fetchErr != nil {
		logger.SugaredLogger.Errorf("GetKLineData error: %v", fetchErr)
		return nil
	}
	var response EastMoneyKLineResponse
	err := json.Unmarshal(body, &response)
	if err != nil {
		preview := body
		if len(preview) > 400 {
			preview = preview[:400]
		}
		logger.SugaredLogger.Errorf("json.Unmarshal error: %v body_prefix=%q", err, string(preview))
		return nil
	}

	if response.Rc != 0 {
		logger.SugaredLogger.Errorf("API error: rc=%d code=%d message=%s", response.Rc, response.Code, response.Message)
		return nil
	}
	if response.Code != 0 {
		logger.SugaredLogger.Errorf("API error: code=%d, message=%s", response.Code, response.Message)
		return nil
	}

	if response.Data.Klines == nil {
		logger.SugaredLogger.Warnf("东财 K 线响应缺少 klines: %s", secid)
		return nil
	}
	if activity {
		requestedMarket, requestedCode, _ := strings.Cut(secid, ".")
		if (response.Data.Code != "" && response.Data.Code != requestedCode) ||
			(response.Data.Market != nil && fmt.Sprint(response.Data.Market) != requestedMarket) {
			logger.SugaredLogger.Warnf("东财日线回包证券标识与请求不符: %s", secid)
			return nil
		}
	}

	kLines := make([]KLineData, 0, len(response.Data.Klines))
	for _, klineStr := range response.Data.Klines {
		kline := receiver.parseKLine(klineStr, adjustFlag, activity)
		if kline != nil {
			kLines = append(kLines, *kline)
		}
	}
	if len(response.Data.Klines) > 0 && len(kLines) == 0 {
		return nil
	}
	return &kLines
}

// GetMinuteKLine 获取分时 K 线数据 (1 分钟、5 分钟等)
func (receiver *EastMoneyKLineApi) GetMinuteKLine(stockCode string, minuteType KLineType, days int) *[]KLineData {
	return receiver.GetKLineData(stockCode, string(minuteType), "", days)
}

// GetDayKLine 获取日 K 线数据
func (receiver *EastMoneyKLineApi) GetDayKLine(stockCode string, days int) *[]KLineData {
	return receiver.GetKLineData(stockCode, "101", "", days)
}

// GetWeekKLine 获取周 K 线数据
func (receiver *EastMoneyKLineApi) GetWeekKLine(stockCode string, weeks int) *[]KLineData {
	return receiver.GetKLineData(stockCode, "102", "", weeks)
}

// GetAdjustedKLine 获取复权 K 线数据
// adjustType: qfq=前复权，hfq=后复权
func (receiver *EastMoneyKLineApi) GetAdjustedKLine(stockCode, adjustType string, days int) *[]KLineData {
	return receiver.GetKLineData(stockCode, "101", adjustType, days)
}

// eastmoneyKLineSecID adds source-only index identifiers to contract's security formats.
// No security number segments are inferred here.
func eastmoneyKLineSecID(raw string) string {
	if secid := contract.EastmoneySecID(raw); secid != "" {
		return secid
	}
	upper := strings.ToUpper(strings.TrimSpace(raw))
	if code, ok := strings.CutSuffix(upper, ".SS"); ok {
		return contract.EastmoneySecID(code + ".SH")
	}
	if code, ok := strings.CutSuffix(upper, ".CSI"); ok && len(code) == 6 && validator.IsNumberStr(code) {
		return "90." + code
	}
	if board, ok := strings.CutSuffix(upper, ".BK"); ok {
		return contract.EastmoneySecID(board)
	}
	// Secid callers already supply Eastmoney's market number, including index
	// IDs such as 0.399001 which cannot be inferred from a bare security code.
	if market, code, ok := strings.Cut(upper, "."); ok && validator.IsNumberStr(market) && code != "" {
		return upper
	}
	return ""
}

func (receiver *EastMoneyKLineApi) parseKLine(klineStr, adjustFlag string, activity bool) *KLineData {
	//logger.SugaredLogger.Debugf("parseKLine: %s", klineStr)
	parts := strings.Split(klineStr, ",")
	if len(parts) < 11 {
		logger.SugaredLogger.Warnf("invalid kline format: %s", klineStr)
		return nil
	}

	kline := &KLineData{
		Day:           parts[0],                       // 日期
		Open:          receiver.parseFloat(parts[1]),  // 开盘价
		Close:         receiver.parseFloat(parts[2]),  // 收盘价
		High:          receiver.parseFloat(parts[3]),  // 最高价
		Low:           receiver.parseFloat(parts[4]),  // 最低价
		Volume:        receiver.parseFloat(parts[5]),  // 成交量 (手)
		Amount:        receiver.parseFloat(parts[6]),  // 成交额 (元)
		Amplitude:     receiver.parseFloat(parts[7]),  // 振幅 (%)
		ChangePercent: receiver.parseFloat(parts[8]),  // 涨跌幅 (%)
		ChangeValue:   receiver.parseFloat(parts[9]),  // 涨跌额 (元)
		TurnoverRate:  receiver.parseFloat(parts[10]), // 换手率 (%)
	}
	if activity {
		kline.Volume = kLineActivityField(parts[5])
		kline.Amount = kLineActivityField(parts[6])
		kline.TurnoverRate = kLineActivityField(parts[10])
	}

	// 如果有复权数据，解析额外字段
	if adjustFlag != "" && len(parts) >= 14 {
		// f113: 前复权开盘价
		// f114: 前复权收盘价
		// f115: 前复权最高价
		// f116: 前复权最低价
		// 这些字段可以根据需要使用
	}

	return kline
}

// parseFloat 安全转换浮点数字符串
func (receiver *EastMoneyKLineApi) parseFloat(s string) string {
	if s == "" || s == "-" || s == "null" {
		return "0"
	}
	return s
}

// GetBatchKLineData 批量获取多只股票的 K 线数据
func (receiver *EastMoneyKLineApi) GetBatchKLineData(stockCodes []string, kLineType string, days int) map[string]*[]KLineData {
	result := make(map[string]*[]KLineData)

	for i, stockCode := range stockCodes {
		kLines := receiver.GetKLineData(stockCode, kLineType, "", days)
		result[stockCode] = kLines

		// 使用更智能的延迟策略
		if i < len(stockCodes)-1 { // 最后一个不需要延迟
			// 随机延迟 200-800ms，模拟人类操作
			delay := 200 + rand.Intn(600)
			time.Sleep(time.Duration(delay) * time.Millisecond)
		}
	}

	return result
}

// GetLatestKLine 获取最新一条 K 线数据
func (receiver *EastMoneyKLineApi) GetLatestKLine(stockCode string, kLineType string) *KLineData {
	kLines := receiver.GetKLineData(stockCode, kLineType, "", 1)
	if kLines != nil && len(*kLines) > 0 {
		return &(*kLines)[0]
	}
	return nil
}

// GlobalIndexTrendItem 海外指数分时数据点
type GlobalIndexTrendItem struct {
	Time     string  `json:"time"`     // 时间 "2026-08-19 08:00"
	Price    float64 `json:"price"`    // 最新价
	AvgPrice float64 `json:"avgPrice"` // 均价
	Volume   float64 `json:"volume"`   // 成交量(手)
	Amount   float64 `json:"amount"`   // 成交额
}

// GlobalIndexTrendResult 海外指数分时走势返回
type GlobalIndexTrendResult struct {
	Code     string                 `json:"code"`     // 东财代码，如 KS11
	Name     string                 `json:"name"`     // 名称，如 韩国KOSPI
	PreClose float64                `json:"preClose"` // 昨收
	Date     string                 `json:"date"`     // 数据日期 YYYY-MM-DD
	Items    []GlobalIndexTrendItem `json:"items"`    // 分时数据
}

// GetGlobalIndexTrend 获取海外指数当日实时分时走势（东方财富 trends2 接口）
// stockCode 形如 "100.KS11"（韩国KOSPI），亦支持 "100.HSI"（恒生）、"177.000660"（SK海力士）等
// 域名策略：push2his 主域被限流（表现为连接被掐 EOF，应用内高频轮询易触发）时切 push2delay 兜底域，
// 两域接口路径与响应格式完全一致；每域重试 2 次
func (receiver *EastMoneyKLineApi) GetGlobalIndexTrend(stockCode string) *GlobalIndexTrendResult {
	secid := eastmoneyKLineSecID(stockCode)
	if secid == "" {
		logger.SugaredLogger.Errorf("GetGlobalIndexTrend: invalid stock code: %s", stockCode)
		return nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// trends2 接口：fields2 中 f51=时间 f52=开 f53=最新价 f54=高 f55=低 f56=成交量 f57=成交额 f58=均价
	params := url.Values{}
	params.Set("secid", secid)
	params.Set("fields1", "f1,f2,f3,f4,f5,f6,f7,f8,f9,f10,f11,f12,f13")
	params.Set("fields2", "f51,f52,f53,f54,f55,f56,f57,f58")
	params.Set("iscr", "0")
	params.Set("ndays", "1")

	// 东财偶发 EOF（连接被服务端中断）；主域限流时换兜底域重试。
	// 从上次成功的域名开始（限流期间省去每次先撞主域的无效重试）
	hosts := []string{"https://push2his.eastmoney.com", "https://push2delay.eastmoney.com"}
	startIdx := int(trends2HostIdx.Load())
	var body []byte
	var err error
breakHost:
	for i := 0; i < len(hosts); i++ {
		hostIdx := (startIdx + i) % len(hosts)
		for attempt := 1; attempt <= 2; attempt++ {
			if ctx.Err() != nil {
				break breakHost
			}
			params.Set("_", fmt.Sprintf("%d", time.Now().UnixMilli()))
			reqURL := fmt.Sprintf("%s/api/qt/stock/trends2/get?%s", hosts[hostIdx], params.Encode())
			body, err = receiver.fetchKLineJSONBytesByHTTP(ctx, reqURL)
			if err == nil {
				trends2HostIdx.Store(int32(hostIdx))
				break breakHost
			}
			logger.SugaredLogger.Warnf("GetGlobalIndexTrend %s attempt %d failed: %v", hosts[hostIdx], attempt, err)
			select {
			case <-time.After(500 * time.Millisecond):
			case <-ctx.Done():
				break breakHost
			}
		}
	}
	if err != nil {
		logger.SugaredLogger.Errorf("GetGlobalIndexTrend error: %v", err)
		return nil
	}

	var response struct {
		Rc   int    `json:"rc"`
		Code int    `json:"code"`
		Msg  string `json:"message"`
		Data *struct {
			Code     string   `json:"code"`
			Name     string   `json:"name"`
			PreClose float64  `json:"preClose"`
			Trends   []string `json:"trends"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &response); err != nil {
		preview := body
		if len(preview) > 400 {
			preview = preview[:400]
		}
		logger.SugaredLogger.Errorf("GetGlobalIndexTrend unmarshal error: %v body_prefix=%q", err, string(preview))
		return nil
	}
	if response.Rc != 0 || response.Code != 0 || response.Data == nil {
		logger.SugaredLogger.Errorf("GetGlobalIndexTrend api error: rc=%d code=%d message=%s", response.Rc, response.Code, response.Msg)
		return nil
	}

	result := &GlobalIndexTrendResult{
		Code:     response.Data.Code,
		Name:     response.Data.Name,
		PreClose: response.Data.PreClose,
		Items:    make([]GlobalIndexTrendItem, 0, len(response.Data.Trends)),
	}
	for _, t := range response.Data.Trends {
		parts := strings.Split(t, ",")
		if len(parts) < 8 {
			continue
		}
		price, _ := parseFloatToFloat(parts[2])
		avgPrice, _ := parseFloatToFloat(parts[7])
		volume, _ := parseFloatToFloat(parts[5])
		amount, _ := parseFloatToFloat(parts[6])
		item := GlobalIndexTrendItem{
			Time:     parts[0],
			Price:    price,
			AvgPrice: avgPrice,
			Volume:   volume,
			Amount:   amount,
		}
		if result.Date == "" && len(parts[0]) >= 10 {
			result.Date = parts[0][:10]
		}
		result.Items = append(result.Items, item)
	}
	return result
}

// GetKLineWithMA 获取带均线的 K 线数据，支持任意周期的简单移动平均（SMA，以收盘价计算）。
// maPeriods 为均线周期，如 5,10,20,60,120；若未传则默认 5,10,20,60。
func (receiver *EastMoneyKLineApi) GetKLineWithMA(stockCode string, kLineType string, days int, maPeriods ...int) (*[]KLineData, error) {
	periods := maPeriods
	if len(periods) == 0 {
		periods = []int{5, 10, 20, 60}
	}
	maxPeriod := getMaxPeriod(periods)
	fetchDays := days + maxPeriod
	if fetchDays < 1 {
		fetchDays = maxPeriod + 60
	}
	full := receiver.GetKLineData(stockCode, kLineType, "", fetchDays)
	if full == nil || len(*full) == 0 {
		return full, nil
	}
	total := len(*full)
	// 收盘价序列（完整长度，用于计算均线）
	closes := make([]float64, total)
	for i, k := range *full {
		v, _ := parseFloatToFloat(k.Close)
		closes[i] = v
	}
	// 只返回最后 days 条
	if total > days {
		*full = (*full)[total-days:]
		total = len(*full)
	}
	offset := len(closes) - total // 截取后在 closes 中的起始下标
	// 对每个周期计算 SMA，并写回每条 K 线的 MA
	for _, p := range periods {
		if p <= 0 {
			continue
		}
		for i := 0; i < total; i++ {
			idx := offset + i
			ma := computeSMA(closes, idx, p)
			if ma < 0 {
				continue
			}
			if (*full)[i].MA == nil {
				(*full)[i].MA = make(map[string]string)
			}
			(*full)[i].MA[fmt.Sprintf("%d", p)] = fmt.Sprintf("%.4f", ma)
		}
	}
	return full, nil
}

// computeSMA 计算 closes 从 idx 往前 period 根的收盘价简单移动平均；不足 period 根返回 -1。
func computeSMA(closes []float64, idx, period int) float64 {
	start := idx - period + 1
	if start < 0 {
		return -1
	}
	sum := 0.0
	for j := start; j <= idx; j++ {
		sum += closes[j]
	}
	return sum / float64(period)
}

// parseFloatToFloat 将 K 线价格字符串转为 float64
func parseFloatToFloat(s string) (float64, error) {
	s = strings.TrimSpace(s)
	if s == "" || s == "-" || s == "null" {
		return 0, nil
	}
	var f float64
	_, err := fmt.Sscanf(s, "%f", &f)
	return f, err
}

func getMaxPeriod(periods []int) int {
	max := 0
	for _, p := range periods {
		if p > max {
			max = p
		}
	}
	return max
}

// AggregateKLineEveryN 将连续 n 根 1 分钟 K 线合并为一根（用于东方财富无原生 10 分钟周期时）。
// 假定 src 已按时间正序排列。
func AggregateKLineEveryN(src *[]KLineData, n int) *[]KLineData {
	if src == nil || n < 2 {
		return src
	}
	arr := *src
	if len(arr) == 0 {
		return src
	}
	out := make([]KLineData, 0, len(arr)/n+1)
	for i := 0; i < len(arr); {
		end := i + n
		if end > len(arr) {
			end = len(arr)
		}
		chunk := arr[i:end]
		first := chunk[0]
		last := chunk[len(chunk)-1]
		highF := -1e18
		lowF := 1e18
		volSum := 0.0
		amtSum := 0.0
		for _, c := range chunk {
			h, _ := parseFloatToFloat(c.High)
			l, _ := parseFloatToFloat(c.Low)
			v, _ := parseFloatToFloat(c.Volume)
			a, _ := parseFloatToFloat(c.Amount)
			if h > highF {
				highF = h
			}
			if l < lowF {
				lowF = l
			}
			volSum += v
			amtSum += a
		}
		openS := first.Open
		closeS := last.Close
		highS := fmt.Sprintf("%.4f", highF)
		lowS := fmt.Sprintf("%.4f", lowF)
		if highF <= -1e17 {
			highS = first.High
		}
		if lowF >= 1e17 {
			lowS = first.Low
		}
		out = append(out, KLineData{
			Day:           last.Day,
			Open:          openS,
			Close:         closeS,
			High:          highS,
			Low:           lowS,
			Volume:        fmt.Sprintf("%.0f", volSum),
			Amount:        fmt.Sprintf("%.2f", amtSum),
			ChangePercent: last.ChangePercent,
			ChangeValue:   last.ChangeValue,
			TurnoverRate:  last.TurnoverRate,
			Amplitude:     last.Amplitude,
		})
		i = end
		if len(chunk) < n {
			break
		}
	}
	return &out
}

// ValidateStockCode 验证股票代码是否有效
func (receiver *EastMoneyKLineApi) ValidateStockCode(stockCode string) bool {
	secid := eastmoneyKLineSecID(stockCode)
	return secid != ""
}

// init 函数添加随机数种子初始化
func init() {
	rand.Seed(time.Now().UnixNano())
}

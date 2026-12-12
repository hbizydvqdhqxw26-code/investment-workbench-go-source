package data

import (
	"encoding/json"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market/egress"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"

	"os"
	"testing"
	"testing/synctest"
	"time"

	"github.com/go-resty/resty/v2"
	"go.uber.org/zap"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/logger"
	"go-stock/backend/testsupport"
	"go-stock/backend/util"
)

func TestKLineClientsShareQuotesGateAndLeaveHistoryUnpaced(t *testing.T) {
	if got := kLineHTTPClient().GetClient().Transport; got != egress.Transport() {
		t.Fatalf("K-line transport = %T, want the market egress transport", got)
	}
	savedHost := trends2HostIdx.Swap(0)
	t.Cleanup(func() { trends2HostIdx.Store(savedHost) })
	previousLogger := logger.SugaredLogger
	logger.SugaredLogger = zap.NewNop().Sugar()
	t.Cleanup(func() { logger.SugaredLogger = previousLogger })

	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		var mu sync.Mutex
		dispatches := make(map[string][]time.Duration)
		transport := egress.Paced(marketTestTransport(func(req *http.Request) (*http.Response, error) {
			host := req.URL.Hostname()
			mu.Lock()
			dispatches[host] = append(dispatches[host], time.Since(start))
			mu.Unlock()
			status, body := http.StatusOK, "{}"
			switch host {
			case "push2his.eastmoney.com":
				status = http.StatusBadGateway
			case "push2delay.eastmoney.com":
				body = `{"data":{"code":"NDX","trends":["2026-11-19 09:30,1,2,3,4,5,6,7"]}}`
			case "quotes.sina.cn":
				body = `[{"day":"2026-11-19 09:30:00","open":"1","high":"2","low":"1","close":"2","volume":"5"}]`
			}
			return &http.Response{StatusCode: status, Request: req, Body: io.NopCloser(strings.NewReader(body))}, nil
		}))
		defer egress.UseTransport(transport)()

		quoteClient := &http.Client{Transport: egress.Transport()}
		quote, err := quoteClient.Get("https://push2.eastmoney.com/quotes")
		if err != nil {
			t.Fatal(err)
		}
		defer quote.Body.Close()

		sina := NewSinaKLineApi(nil)
		for range 2 {
			if rows := sina.GetKLineData("sh600000", "5", 1); rows == nil || len(*rows) != 1 {
				t.Fatalf("Sina response = %v", rows)
			}
		}

		trend := make(chan *GlobalIndexTrendResult, 1)
		go func() { trend <- NewEastMoneyKLineApi(nil).GetGlobalIndexTrend("100.NDX") }()

		time.Sleep(1500 * time.Millisecond)
		synctest.Wait()
		mu.Lock()
		hisDispatches := slices.Clone(dispatches["push2his.eastmoney.com"])
		sinaDispatches := slices.Clone(dispatches["quotes.sina.cn"])
		delayLen := len(dispatches["push2delay.eastmoney.com"])
		mu.Unlock()
		if !slices.Equal(hisDispatches, []time.Duration{0, 500 * time.Millisecond}) ||
			!slices.Equal(sinaDispatches, []time.Duration{0, 0}) ||
			delayLen != 0 {
			t.Errorf("while the quotes body is open: push2his=%v sina=%v push2delay=%d", hisDispatches, sinaDispatches, delayLen)
		}
		if err := quote.Body.Close(); err != nil {
			t.Fatal(err)
		}
		if result := <-trend; result == nil || result.Code != "NDX" || len(result.Items) != 1 {
			t.Fatalf("global index fallback = %+v", result)
		}
		resp, err := quoteClient.Get("https://push2.eastmoney.com/quotes")
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		mu.Lock()
		delayDispatches := slices.Clone(dispatches["push2delay.eastmoney.com"])
		quoteDispatches := slices.Clone(dispatches["push2.eastmoney.com"])
		mu.Unlock()
		if !slices.Equal(delayDispatches, []time.Duration{1500 * time.Millisecond}) ||
			!slices.Equal(quoteDispatches, []time.Duration{0, 2700 * time.Millisecond}) {
			t.Fatalf("shared quotes pacing: push2delay=%v push2=%v", delayDispatches, quoteDispatches)
		}
		t.Logf("dispatches=%v", map[string][]time.Duration{
			"push2.eastmoney.com":      quoteDispatches,
			"push2delay.eastmoney.com": delayDispatches,
			"push2his.eastmoney.com":   hisDispatches,
			"quotes.sina.cn":           sinaDispatches,
		})
	})
}

// @Author spark
// @Date 2026/3/15
// @Desc 东方财富 K 线数据 API 测试

func TestEastMoneyKLineApi_GetDayKLine(t *testing.T) {
	testsupport.RequireNetworkDB(t)

	config := GetSettingConfig()
	api := NewEastMoneyKLineApi(config)

	// 测试获取日 K 线数据
	stockCode := "601857.SH"
	kLines := api.GetDayKLine(stockCode, 30)

	if kLines == nil {
		t.Fatal("K 线源未返回数据")
	}
	logger.SugaredLogger.Infof("获取到 %d 条日 K 线数据", len(*kLines))

	if len(*kLines) == 0 {
		t.Error("获取日 K 线数据失败")
		return
	}

	//Day           string `json:"day" md:"时间/日期"`
	//Open          string `json:"open" md:"开盘价"`
	//Close         string `json:"close" md:"收盘价"`
	//High          string `json:"high" md:"最高价"`
	//Low           string `json:"low" md:"最低价"`
	//Volume        string `json:"volume" md:"成交量"`
	//Amount        string `json:"amount" md:"成交额"`
	//ChangePercent string `json:"changePercent" md:"涨跌幅"`
	//ChangeValue   string `json:"changeValue" md:"涨跌额"`
	//Amplitude     string `json:"amplitude" md:"振幅"`
	//TurnoverRate  string `json:"turnoverRate" md:"换手率"`

	// 打印前 5 条数据
	for i := 0; i < len(*kLines) && i < 5; i++ {
		kline := (*kLines)[i]
		logger.SugaredLogger.Infof("第%d天 - 日期：%s, 开盘:%s, 收盘:%s, 最高:%s, 最低:%s, 成交量:%s 成交额：%s 振幅:%s 涨跌幅:%s 涨跌额:%s 换手率:%s",
			i+1, kline.Day, kline.Open, kline.Close, kline.High, kline.Low, kline.Volume, kline.Amount, kline.Amplitude, kline.ChangePercent, kline.ChangeValue, kline.TurnoverRate)
	}
}

func TestEastMoneyKLineApi_GetGlobalIndexTrend(t *testing.T) {
	testsupport.RequireNetworkDB(t)

	config := GetSettingConfig()
	api := NewEastMoneyKLineApi(config)

	// 测试获取韩国KOSPI当日分时走势
	result := api.GetGlobalIndexTrend("100.KS11")
	if result == nil {
		t.Error("获取韩国KOSPI分时数据失败")
		return
	}
	logger.SugaredLogger.Infof("名称:%s 昨收:%.2f 日期:%s 分时点数:%d",
		result.Name, result.PreClose, result.Date, len(result.Items))
	if len(result.Items) == 0 {
		t.Error("韩国KOSPI分时数据为空")
		return
	}
	first := result.Items[0]
	last := result.Items[len(result.Items)-1]
	logger.SugaredLogger.Infof("首点: %s 价:%.2f 均价:%.2f | 末点: %s 价:%.2f 均价:%.2f",
		first.Time, first.Price, first.AvgPrice, last.Time, last.Price, last.AvgPrice)
	if last.Price <= 0 {
		t.Error("韩国KOSPI最新价无效")
	}
}

func TestEastMoneyKLineApi_GetWeekKLine(t *testing.T) {
	testsupport.RequireNetworkDB(t)

	config := GetSettingConfig()
	api := NewEastMoneyKLineApi(config)

	// 测试获取周 K 线数据
	stockCode := "600519.SH" // 贵州茅台
	kLines := api.GetWeekKLine(stockCode, 10)

	if kLines == nil {
		t.Fatal("K 线源未返回数据")
	}
	logger.SugaredLogger.Infof("获取到 %d 条周 K 线数据", len(*kLines))

	if len(*kLines) == 0 {
		t.Error("获取周 K 线数据失败")
		return
	}

	// 打印前 3 条数据
	for i := 0; i < len(*kLines) && i < 3; i++ {
		kline := (*kLines)[i]
		logger.SugaredLogger.Infof("第%d周 - 日期：%s, 开盘:%s, 收盘:%s, 最高:%s, 最低:%s, 成交量:%s 成交额：%s 振幅:%s 涨跌幅:%s 涨跌额:%s 换手率:%s",
			i+1, kline.Day, kline.Open, kline.Close, kline.High, kline.Low, kline.Volume, kline.Amount, kline.Amplitude, kline.ChangePercent, kline.ChangeValue, kline.TurnoverRate)
	}

}

func TestEastMoneyKLineApi_GetAdjustedKLine(t *testing.T) {
	testsupport.RequireNetworkDB(t)

	config := GetSettingConfig()
	api := NewEastMoneyKLineApi(config)

	// 测试获取前复权 K 线数据
	stockCode := "300750.SZ" // 宁德时代
	kLines := api.GetAdjustedKLine(stockCode, "qfq", 30)

	if kLines == nil {
		t.Fatal("K 线源未返回数据")
	}
	logger.SugaredLogger.Infof("获取到 %d 条前复权日 K 线数据", len(*kLines))

	if len(*kLines) == 0 {
		t.Error("获取前复权 K 线数据失败")
		return
	}

	// 打印前 3 条数据
	for i := 0; i < len(*kLines) && i < 3; i++ {
		kline := (*kLines)[i]
		logger.SugaredLogger.Infof("第%d天 - 日期：%s, 开盘:%s, 收盘:%s, 最高:%s, 最低:%s",
			i+1, kline.Day, kline.Open, kline.Close, kline.High, kline.Low)
	}
}

func TestEastMoneyKLineApi_GetMinuteKLine(t *testing.T) {
	testsupport.RequireNetworkDB(t)

	config := GetSettingConfig()
	api := NewEastMoneyKLineApi(config)

	// 测试获取 5 分钟 K 线数据
	stockCode := "000001.SZ" // 平安银行
	kLines := api.GetMinuteKLine(stockCode, KLineType1Min, 10)

	if kLines == nil {
		t.Fatal("K 线源未返回数据")
	}
	logger.SugaredLogger.Infof("获取到 %d 条 5 分钟 K 线数据", len(*kLines))

	if len(*kLines) == 0 {
		t.Error("获取 5 分钟 K 线数据失败")
		return
	}

	// 打印前 5 条数据
	for i := 0; i < len(*kLines) && i < 5; i++ {
		kline := (*kLines)[i]
		logger.SugaredLogger.Infof("第%d条 - 时间：%s, 开盘:%s, 收盘:%s, 最高:%s, 最低:%s, 成交量:%s",
			i+1, kline.Day, kline.Open, kline.Close, kline.High, kline.Low, kline.Volume)
	}
}

// 表驱动：纯数字各首位号段、带前缀、带后缀、已是东财 secid、非法串。
// 不用 NewEastMoneyKLineApi(GetSettingConfig())：换代码不读库也不联网，默认套件直接跑。
func TestEastMoneyKLineApi_ConvertStockCode(t *testing.T) {

	testCases := []struct {
		input    string
		expected string
	}{
		// 带后缀
		{"000001.SZ", "0.000001"},
		{"600000.SH", "1.600000"},
		{"600000.SS", "1.600000"},
		{"430047.BJ", "0.430047"},
		{"00700.HK", "128.00700"},
		{"BK0475.BK", "90.BK0475"},
		{"930599.CSI", "90.930599"},
		// 带前缀
		{"sz000001", "0.000001"},
		{"sh600000", "1.600000"},
		{"bj430047", "0.430047"},
		// 纯数字：深市（0/1/2/3）
		{"000001", "0.000001"},
		{"002594", "0.002594"},
		{"300750", "0.300750"},
		{"159915", "0.159915"}, // 深市 ETF
		{"128136", "0.128136"}, // 深市可转债
		{"200002", "0.200002"}, // 深市 B 股
		// 纯数字：沪市（5/6/9）
		{"600000", "1.600000"},
		{"688111", "1.688111"}, // 科创板
		{"900901", "1.900901"}, // 沪市 B 股
		{"510300", "1.510300"}, // 沪市 ETF
		// 纯数字：北交所（4/8/92）
		{"430047", "0.430047"},
		{"830799", "0.830799"},
		{"920001", "0.920001"}, // 92 新号段，不能按 9 判成沪市 B 股
		// 已是东财 secid / 海外指数：原样返回
		{"1.600000", "1.600000"},
		{"0.399001", "0.399001"},
		{"128.00700", "128.00700"},
		{"100.KS11", "100.KS11"},
		{"100.HSI", "100.HSI"},
		{"177.000660", "177.000660"},
		{"600519.SS", "1.600519"},
		{"110001", "1.110001"},
		{"BK0475", "90.BK0475"},
		// 认不出的不猜：7 开头申购代码、非数字串、空串
		{"730001", ""},
		{"not-a-code", ""},
		{"", ""},
	}

	for _, tc := range testCases {
		result := eastmoneyKLineSecID(tc.input)
		if result != tc.expected {
			t.Errorf("eastmoneyKLineSecID(%q) = %q, expected %q", tc.input, result, tc.expected)
			continue
		}
		t.Logf("eastmoneyKLineSecID(%q) = %q", tc.input, result)
	}
}

func TestEastMoneyKLineApi_ValidateStockCode(t *testing.T) {
	api := &EastMoneyKLineApi{}

	testCases := []struct {
		code     string
		expected bool
	}{
		{"000001.SZ", true},
		{"600000.SH", true},
		{"00700.HK", true},
		{"000001", true},
		{"510300", true},
		{"920001", true},
		{" 600000 ", true},
		{"invalid", false},
		{"not-a-code", false},
		{"", false},
		{"730001", false}, // 未识别号段：不猜，按无效
	}

	for _, tc := range testCases {
		result := api.ValidateStockCode(tc.code)
		if result != tc.expected {
			t.Errorf("ValidateStockCode(%q) = %v, expected %v", tc.code, result, tc.expected)
			continue
		}
		t.Logf("ValidateStockCode(%q) = %v", tc.code, result)
	}
}

func TestEastMoneyKLineApi_GetLatestKLine(t *testing.T) {
	testsupport.RequireNetworkDB(t)

	config := GetSettingConfig()
	api := NewEastMoneyKLineApi(config)

	// 测试获取最新 K 线
	stockCode := "000001.SZ"
	latestKLine := api.GetLatestKLine(stockCode, "101")

	if latestKLine == nil {
		t.Error("获取最新 K 线失败")
		return
	}

	logger.SugaredLogger.Infof("最新 K 线 - 日期：%s, 开盘:%s, 收盘:%s, 最高:%s, 最低:%s, 成交量:%s",
		latestKLine.Day, latestKLine.Open, latestKLine.Close, latestKLine.High, latestKLine.Low, latestKLine.Volume)
}

func TestEastMoneyKLineApi_GetBatchKLineData(t *testing.T) {
	testsupport.RequireNetworkDB(t)

	config := GetSettingConfig()
	api := NewEastMoneyKLineApi(config)

	// 测试批量获取多只股票的 K 线数据
	stockCodes := []string{
		"000001.SZ", // 平安银行
		"600519.SH", // 贵州茅台
		"300750.SZ", // 宁德时代
	}

	result := api.GetBatchKLineData(stockCodes, "101", 10)

	if len(result) != len(stockCodes) {
		t.Errorf("批量获取 K 线数据失败，期望获取%d只股票的数据，实际获取%d只", len(stockCodes), len(result))
		return
	}

	for code, kLines := range result {
		if kLines == nil {
			t.Fatal("K 线源未返回数据")
		}
		logger.SugaredLogger.Infof("股票%s获取到%d条 K 线数据", code, len(*kLines))
		if len(*kLines) == 0 {
			t.Errorf("股票%s的 K 线数据为空", code)
		}
	}
}

func TestGetKLineWithMA(t *testing.T) {
	testsupport.RequireNetworkDB(t)

	config := GetSettingConfig()
	api := NewEastMoneyKLineApi(config)
	kLines, err := api.GetKLineWithMA("000001.SZ", "101", 10, 5, 10, 20, 60, 120)
	if err != nil {
		t.Errorf("GetKLineWithMA() error = %v", err)
		return
	}
	logger.SugaredLogger.Infof("GetKLineWithMA() = %v", util.MarkdownTableWithTitle("K 线数据", kLines))
}

func TestFetchEastMoneyKlineViaChromedp(t *testing.T) {
	testsupport.RequireNetworkDB(t)

	// 启动本机 Chrome 访问东财页面取 cookie：联网/浏览器用例，复用仓库既有的
	// GO_STOCK_LIVE_BROWSER_TEST 开关（同 crawler_api_test.go），默认跳过。
	if os.Getenv("GO_STOCK_LIVE_BROWSER_TEST") != "1" {
		t.Skip("默认跳过：会启动本机 Chrome 访问 quote.eastmoney.com；需要时设 GO_STOCK_LIVE_BROWSER_TEST=1 显式运行")
	}
	// 浏览器路径取设置库里的 BrowserPath（同 web_search_api_test.go），不在测试里写机器路径。
	chromePath := GetSettingConfig().BrowserPath
	if chromePath == "" {
		t.Skip("设置库里没有 BrowserPath（浏览器可执行文件路径），跳过")
	}
	bs, err := fetchEastMoneyCookiesViaChromedp(chromePath, 30, "https://quote.eastmoney.com/")

	if err != nil {
		t.Errorf("fetchEastMoneyCookiesViaChromedp() error = %v", err)
	}
	t.Log(string(bs))
}

func TestEastMoneyKLineFailureAndEmptyPagination(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{"http failure", 502, "<html/>", "null"},
		{"decode failure", 200, "{bad", "null"},
		{"upstream rc", 200, `{"rc":1,"data":{"klines":[]}}`, "null"},
		{"missing data", 200, `{"rc":0,"data":null}`, "null"},
		{"malformed rows", 200, `{"rc":0,"data":{"klines":["invalid"]}}`, "null"},
		{"confirmed page end", 200, `{"rc":0,"data":{"klines":[]}}`, "[]"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			api := &EastMoneyKLineApi{
				client: marketTestClient(test.status, "application/json", test.body),
				config: &SettingConfig{Settings: &Settings{}},
			}
			got, err := json.Marshal(api.GetKLineDataBefore("90.BK0475", "101", "0", 2, "20261112"))
			if err != nil || string(got) != test.want {
				t.Fatalf("K line reply = %s, err=%v, want %s", got, err, test.want)
			}
			if api.GetLatestKLine("90.BK0475", "101") != nil {
				t.Fatal("empty or failed response produced latest bar")
			}
		})
	}
	api := &EastMoneyKLineApi{
		config: &SettingConfig{Settings: &Settings{}},
		client: resty.NewWithClient(&http.Client{Transport: marketTestTransport(func(r *http.Request) (*http.Response, error) {
			if q := r.URL.Query(); q.Get("fqt") != "2" || q.Get("end") != "20261112" {
				t.Errorf("adjustment or pagination changed: %s", r.URL)
			}
			return &http.Response{StatusCode: 200, Request: r, Header: http.Header{"Content-Type": {"application/json"}},
				Body: io.NopCloser(strings.NewReader(`{"rc":0,"data":{"klines":["2026-11-12,11,12,13,10,100,200,3,1,2,1"]}}`))}, nil
		})}),
	}
	got := api.GetKLineDataBefore("90.BK0475", "101", "2", 2, "20261112")
	if got == nil || len(*got) != 1 || (*got)[0].Day != "2026-11-12" || (*got)[0].Close != "12" {
		t.Fatalf("valid history: %v", got)
	}
}

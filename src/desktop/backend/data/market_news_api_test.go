package data

import (
	"encoding/json"
	"errors"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/logger"
	"go-stock/backend/models"
	"go-stock/backend/testsupport"
	"go-stock/backend/util"

	"github.com/coocood/freecache"
	"github.com/duke-git/lancet/v2/convertor"
	"github.com/duke-git/lancet/v2/strutil"
	"github.com/go-resty/resty/v2"
	"github.com/tidwall/gjson"
)

// @Author spark
// @Date 2025/4/23 17:58
// @Desc
//-----------------------------------------------------------------------------------

func TestGetSinaNews(t *testing.T) {
	testsupport.RequireNetworkDB(t)

	news := NewMarketNewsApi().GetSinaNews(30)
	for i, telegraph := range *news {
		logger.SugaredLogger.Debugf("key: %+v, value: %+v", i, telegraph)

	}
	//NewMarketNewsApi().GetNewTelegraph(30)

}

func TestGlobalStockIndexes(t *testing.T) {
	testsupport.RequireNetworkDB(t)

	resp := NewMarketNewsApi().GlobalStockIndexes(30)

	bs, _ := json.Marshal(resp)
	logger.SugaredLogger.Debugf("JSON:\n%s", string(bs))

	md := NewMarketNewsApi().GlobalStockIndexesToReadable(resp)

	logger.SugaredLogger.Debugf("resp: \n%s", md)
}

func TestGetIndustryMoneyRankSina(t *testing.T) {
	testsupport.RequireNetworkDB(t)

	res := NewMarketNewsApi().GetIndustryMoneyRankSina("0", "netamount")
	for i, re := range res {
		logger.SugaredLogger.Debugf("key: %+v, value: %+v", i, re)

	}
}
func TestGetMoneyRankSina(t *testing.T) {
	testsupport.RequireNetworkDB(t)

	res := NewMarketNewsApi().GetMoneyRankSina("r3_net")
	for i, re := range res {
		logger.SugaredLogger.Debugf("key: %+v, value: %+v", i, re)
	}
}

func TestLongTiger(t *testing.T) {
	testsupport.RequireNetworkDB(t)

	NewMarketNewsApi().LongTiger("2025-06-08")
}

func TestStockResearchReport(t *testing.T) {
	testsupport.RequireNetworkDB(t)

	resp := NewMarketNewsApi().StockResearchReport("002046", 7)
	for _, a := range resp {
		logger.SugaredLogger.Debugf("value: %+v", a)
		data := a.(map[string]any)
		logger.SugaredLogger.Debugf("value: %s  infoCode:%s", data["title"], data["infoCode"])
		NewMarketNewsApi().GetIndustryReportInfo(data["infoCode"].(string))
	}
}

func TestStockNotice(t *testing.T) {
	testsupport.RequireNetworkDB(t)

	resp := NewMarketNewsApi().StockNotice("600584,600900")
	// 转为可表格化的结构：东方财富接口返回的 list 中每项为 map，字段名多为驼峰
	type row struct {
		Title      string `md:"公告标题"`
		NoticeDate string `md:"公告日期"`
		ColumnName string `md:"公告类型"`
	}
	var rows []row
	for _, a := range resp {
		m, ok := a.(map[string]any)
		if !ok {
			continue
		}
		if m["columns"].([]any) != nil && len(m["columns"].([]any)) > 0 {
			columns := m["columns"].([]any)[0].(map[string]any)
			rows = append(rows, row{
				Title:      convertor.ToString(m["title"]),
				NoticeDate: convertor.ToString(m["notice_date"]),
				ColumnName: convertor.ToString(columns["column_name"]),
			})
		} else {
			rows = append(rows, row{
				Title:      convertor.ToString(m["title"]),
				NoticeDate: convertor.ToString(m["notice_date"]),
			})
		}

	}
	md := util.MarkdownTableWithTitle("上市公司公告", rows)
	logger.SugaredLogger.Infof(md)
}

func TestEMDictCode(t *testing.T) {
	testsupport.RequireNetworkDB(t)

	resp := NewMarketNewsApi().EMDictCode("016", freecache.NewCache(100))
	for _, a := range resp {
		logger.SugaredLogger.Debugf("value: %+v", a)
	}
	bytes, err := json.Marshal(resp)
	if err != nil {
		return
	}
	dict := &[]models.BKDict{}
	json.Unmarshal(bytes, dict)
	logger.SugaredLogger.Debugf("value: %s", string(bytes))
	md := util.MarkdownTableWithTitle("行业/板块代码", dict)
	logger.SugaredLogger.Debugf(md)

}

func TestTradingViewNews(t *testing.T) {
	testsupport.RequireNetworkDB(t)

	NewMarketNewsApi().TradingViewNews()
}

func TestXUEQIUHotStock(t *testing.T) {
	testsupport.RequireNetworkDB(t)

	// 联网 + 真浏览器用例：默认跳过（复用仓库既有的 GO_STOCK_LIVE_BROWSER_TEST 开关）。
	// 这类用例在浏览器抢不到/上游卡住时实测会挂到整包 -timeout（2026-11-09 04:21 TestWebSearchApi_Search 挂了 5m49s）。
	if os.Getenv("GO_STOCK_LIVE_BROWSER_TEST") != "1" {
		t.Skip("默认跳过：会启动浏览器访问搜索/行情站点；需要时设 GO_STOCK_LIVE_BROWSER_TEST=1 显式运行")
	}
	res := NewMarketNewsApi().XUEQIUHotStock(50, "10")
	for _, a := range *res {
		logger.SugaredLogger.Debugf("value: %+v", a)
	}

	md := util.MarkdownTableWithTitle("当前热门股票排名", res)
	logger.SugaredLogger.Debugf(md)
}

func TestHotEvent(t *testing.T) {
	testsupport.RequireNetworkDB(t)

	// 联网 + 真浏览器用例：默认跳过（复用仓库既有的 GO_STOCK_LIVE_BROWSER_TEST 开关）。
	// 这类用例在浏览器抢不到/上游卡住时实测会挂到整包 -timeout（2026-11-09 04:21 TestWebSearchApi_Search 挂了 5m49s）。
	if os.Getenv("GO_STOCK_LIVE_BROWSER_TEST") != "1" {
		t.Skip("默认跳过：会启动浏览器访问搜索/行情站点；需要时设 GO_STOCK_LIVE_BROWSER_TEST=1 显式运行")
	}
	res := NewMarketNewsApi().HotEvent(50)
	for _, a := range *res {
		logger.SugaredLogger.Debugf("value: %+v", a)
	}

}

func TestInvestCalendar(t *testing.T) {
	testsupport.RequireNetworkDB(t)

	res := NewMarketNewsApi().InvestCalendar("2025-06")
	for _, a := range res {
		bytes, err := json.Marshal(a)
		if err != nil {
			continue
		}
		date := gjson.Get(string(bytes), "date")
		list := gjson.Get(string(bytes), "list")

		logger.SugaredLogger.Debugf("value: %+v,list: %+v", date.String(), list)
	}
}

func TestClsCalendar(t *testing.T) {
	testsupport.RequireNetworkDB(t)

	res := NewMarketNewsApi().ClsCalendar()
	md := strings.Builder{}
	for _, a := range res {
		bytes, err := json.Marshal(a)
		if err != nil {
			continue
		}
		//logger.SugaredLogger.Debugf("value: %+v", string(bytes))
		date := gjson.Get(string(bytes), "calendar_day")
		md.WriteString("\n### 事件/会议日期：" + date.String())
		list := gjson.Get(string(bytes), "items")
		//logger.SugaredLogger.Debugf("value: %+v,list: %+v", date.String(), list)
		list.ForEach(func(key, value gjson.Result) bool {
			logger.SugaredLogger.Debugf("key: %+v,value: %+v", key.String(), gjson.Get(value.String(), "title"))
			md.WriteString("\n- " + gjson.Get(value.String(), "title").String())
			return true
		})
	}
	logger.SugaredLogger.Debugf("md:\n %s", md.String())
}

func TestGetGDP(t *testing.T) {
	testsupport.RequireNetworkDB(t)

	res := NewMarketNewsApi().GetGDP()
	md := util.MarkdownTableWithTitle("国内生产总值(GDP)", res.GDPResult.Data)
	logger.SugaredLogger.Debugf(md)
}
func TestGetCPI(t *testing.T) {
	testsupport.RequireNetworkDB(t)

	res := NewMarketNewsApi().GetCPI()
	md := util.MarkdownTableWithTitle("居民消费价格指数(CPI)", res.CPIResult.Data)
	logger.SugaredLogger.Debugf(md)
}

// PPI
func TestGetPPI(t *testing.T) {
	testsupport.RequireNetworkDB(t)

	res := NewMarketNewsApi().GetPPI()
	md := util.MarkdownTableWithTitle("工业品出厂价格指数(PPI)", res.PPIResult.Data)
	logger.SugaredLogger.Debugf(md)
}

// PMI
func TestGetPMI(t *testing.T) {
	testsupport.RequireNetworkDB(t)

	res := NewMarketNewsApi().GetPMI()
	md := util.MarkdownTableWithTitle("采购经理人指数(PMI)", res.PMIResult.Data)
	logger.SugaredLogger.Debugf(md)
}
func TestGetIndustryReportInfo(t *testing.T) {
	testsupport.RequireNetworkDB(t)

	NewMarketNewsApi().GetIndustryReportInfo("AP202507151709216483")
}

func TestInteractiveAnswer(t *testing.T) {
	testsupport.RequireNetworkDB(t)

	datas := NewMarketNewsApi().InteractiveAnswer(1, 100, "立讯精密")
	logger.SugaredLogger.Debugf("PageSize:%d", datas.PageSize)
	md := util.MarkdownTableWithTitle("投资互动", datas.Results)
	logger.SugaredLogger.Debugf(md)

}

func TestTelegraphList(t *testing.T) {
	testsupport.RequireNetworkDB(t)

	NewMarketNewsApi().TelegraphList(30)
}

func TestProxy(t *testing.T) {
	if os.Getenv("GUANLAN_TEST_PROXY_URL") == "" {
		t.Skip("请先设置 GUANLAN_TEST_PROXY_URL")
	}
	testsupport.RequireNetworkDB(t)

	response, err := resty.New().
		SetProxy(os.Getenv("GUANLAN_TEST_PROXY_URL")).
		R().
		SetHeader("Host", "news-mediator.tradingview.com").
		SetHeader("Origin", "https://cn.tradingview.com").
		SetHeader("Referer", "https://cn.tradingview.com/").
		SetHeader("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:140.0) Gecko/20100101 Firefox/140.0").
		//Get("https://api.ipify.org")
		Get("https://news-mediator.tradingview.com/news-flow/v2/news?filter=lang%3Azh-Hans&client=screener&streaming=false&user_prostatus=non_pro")
	if err != nil {
		logger.SugaredLogger.Error(err)
		return
	}
	logger.SugaredLogger.Debugf("value: %s", response.String())

}

func TestNtfy(t *testing.T) {
	testsupport.RequireNetworkDB(t)

	//attach := "http://go-stock.sparkmemory.top/%E5%88%86%E6%9E%90%E6%8A%A5%E5%91%8A/%E8%B5%84%E9%87%91%E6%B5%81%E5%90%91/2025-12/AI%EF%BC%9A%E5%B8%82%E5%9C%BA%E5%88%86%E6%9E%90%E6%8A%A5%E5%91%8A-[2025.12.11_12.02.01].html"
	//post, err := resty.New().SetBaseURL("https://go-stock.sparkmemory.top:16667").R().
	//	SetHeader("Filename", "AI：市场分析报告-[2025.12.11_12.02.01].html").
	//	SetHeader("Icon", "https://go-stock.sparkmemory.top/appicon.png").
	//	SetHeader("Attach", attach).
	//	SetBody("AI：市场分析报告-[2025.12.11_12.02.01]").Post("/go-stock")
	//if err != nil {
	//	logger.SugaredLogger.Error(err)
	//	return
	//}
	//logger.SugaredLogger.Debugf("value: %s", post.String())
	logger.SugaredLogger.Debugf("value: %s", filepath.Base("https://go-stock.sparkmemory.top/%E5%88%86%E6%9E%90%E6%8A%A5%E5%91%8A/2025/12/11/%E5%B8%82%E5%9C%BA%E8%B5%84%E8%AE%AF[%E5%B8%82%E5%9C%BA%E8%B5%84%E8%AE%AF]-(2025-12-11)AI%E5%88%86%E6%9E%90%E7%BB%93%E6%9E%9C_20251211131509.html"))
	logger.SugaredLogger.Debugf("value: %s", strutil.After("/data/go-stock-site/docs/分析报告/2025/12/09/市场资讯[市场资讯]-(2025-12-09)AI分析结果.md", "/data/go-stock-site/docs/"))
}

func TestGetSecuritiesCompanyOpinion(t *testing.T) {
	testsupport.RequireNetworkDB(t)

	res := NewMarketNewsApi().GetSecuritiesCompanyOpinion("2026-03-01", "2026-03-03")
	md := strings.Builder{}
	for _, d := range res.Data {
		md.WriteString(d.OpinionData + "\n")
	}
	logger.SugaredLogger.Debugf("%s", md.String())

}
func TestGetNewsListData(t *testing.T) {
	testsupport.RequireNetworkDB(t)

	list, total := NewMarketNewsApi().GetNewsListData("", time.Now().Add(-time.Hour*24*2), 1, 2)
	md := strings.Builder{}
	md.WriteString("### " + "最近新闻资讯" + "（共 " + strconv.FormatInt(total, 10) + " 条）\r\n")
	for _, d := range *list {
		md.WriteString(d.DataTime.Format(time.DateTime) + " " + d.Content + "\r\n")
	}
	//logger.SugaredLogger.Infof("%s", md.String())
}

func TestTradingViewNewsFailureBackoffAndRecovery(t *testing.T) {
	oldFeed, oldNow := tvNewsFeed, tvNewsNow
	tvNewsFailure.Lock()
	tvNewsFailure.count, tvNewsFailure.next = 0, time.Time{}
	tvNewsFailure.Unlock()
	t.Cleanup(func() {
		tvNewsFeed, tvNewsNow = oldFeed, oldNow
		tvNewsFailure.Lock()
		tvNewsFailure.count, tvNewsFailure.next = 0, time.Time{}
		tvNewsFailure.Unlock()
	})
	now := time.Date(2026, 11, 16, 10, 0, 0, 0, TradingLocation)
	tvNewsNow = func() time.Time { return now }
	calls := 0
	failing := true
	tvNewsFeed = func() ([]market.TradingViewHeadline, error) {
		calls++
		if failing {
			return nil, errors.New("offline")
		}
		return []market.TradingViewHeadline{}, nil
	}
	api := NewMarketNewsApi()
	api.TradingViewNews()
	api.TradingViewNews()
	if calls != 1 {
		t.Fatalf("cooldown call repeated immediately: %d", calls)
	}
	now = now.Add(30 * time.Second)
	api.TradingViewNews()
	if calls != 2 {
		t.Fatalf("retry after first cooldown missing: %d", calls)
	}
	now = now.Add(60 * time.Second)
	failing = false
	api.TradingViewNews()
	api.TradingViewNews()
	if calls != 4 {
		t.Fatalf("successful recovery did not reset backoff: %d", calls)
	}
}

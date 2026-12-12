package market

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/duke-git/lancet/v2/strutil"
	"github.com/go-resty/resty/v2"
)

// 新浪财经 7x24 直播与 TradingView 中文新闻的取数与解析。桌面快讯页与独立产品的 telegraph 采集共用这一份，
// 各自只管入库：桌面写 stock.db 并挂标签、推送，独立产品写 archive.db。

const (
	sinaNewsEndpoint     = "https://zhibo.sina.com.cn/api/zhibo/feed?callback=callback&page=1&page_size=20&zhibo_id=152&tag_id=0&dire=f&dpc=1&pagesize=20&id=4161089&type=0&_="
	sinaNewsReferer      = "https://finance.sina.com.cn"
	tradingViewFeedURL   = "https://news-mediator.tradingview.com/news-flow/v2/news?filter=lang%3Azh-Hans&client=screener&streaming=false"
	tradingViewStoryURL  = "https://news-headlines.tradingview.com/v3/story?lang=zh-Hans&id="
	tradingViewOrigin    = "https://cn.tradingview.com"
	tradingViewUA        = "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:140.0) Gecko/20100101 Firefox/140.0"
	tradingViewFeedLimit = 11
	// 列表一次、正文逐条：列表给足一次尝试的两倍，正文只给半次，取不到就留待下次补。
	tradingViewFeedTimeout  = DefaultJSONAttemptTimeout * 2
	tradingViewStoryTimeout = DefaultJSONAttemptTimeout / 2
)

// NewsFeedItem 一条新浪快讯。At 为上海时间。
type NewsFeedItem struct {
	SourceID string
	At       time.Time
	Title    string
	Content  string
	URL      string
	IsRed    bool
	Tags     []string
}

// FetchSinaNews 取新浪 7x24 最新 20 条；now 只作请求的防缓存参数。
func FetchSinaNews(ctx context.Context, now time.Time) ([]NewsFeedItem, error) {
	body, err := SourceBytesGet(ctx, sinaNewsEndpoint+strconv.FormatInt(now.Unix(), 10), sinaNewsReferer)
	if err != nil {
		return nil, err
	}
	return ParseSinaNewsFeed(body)
}

// ParseSinaNewsFeed 解析新浪直播接口的 JSONP 响应。无正文的条目跳过；响应结构不对时报错，不返回空列表冒充没有新闻。
func ParseSinaNewsFeed(raw []byte) ([]NewsFeedItem, error) {
	body := strings.TrimSpace(string(raw))
	if inner, ok := strings.CutPrefix(body, "try{callback("); ok {
		body, _ = strings.CutSuffix(inner, ");}catch(e){};")
	}
	if inner, ok := strings.CutPrefix(body, "callback("); ok {
		body, _ = strings.CutSuffix(strings.TrimSuffix(inner, ";"), ")")
	}
	var res struct {
		Result struct {
			Status struct {
				Code *int `json:"code"`
			} `json:"status"`
			Data struct {
				Feed struct {
					List []struct {
						ID         json.RawMessage `json:"id"`
						Content    string          `json:"rich_text"`
						URL        string          `json:"docurl"`
						CreateTime string          `json:"create_time"`
						Tags       []struct {
							Name string `json:"name"`
						} `json:"tag"`
					} `json:"list"`
				} `json:"feed"`
			} `json:"data"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(body), &res); err != nil {
		return nil, fmt.Errorf("新浪快讯响应：%w", err)
	}
	list := res.Result.Data.Feed.List
	if (res.Result.Status.Code != nil && *res.Result.Status.Code != 0) || list == nil {
		return nil, errors.New("新浪财经响应缺少有效快讯列表")
	}
	out := make([]NewsFeedItem, 0, len(list))
	for _, item := range list {
		if item.Content == "" {
			continue
		}
		at, err := time.ParseInLocation(time.DateTime, item.CreateTime, TradingLocation)
		if err != nil {
			return nil, fmt.Errorf("新浪快讯时点：%w", err)
		}
		id := strings.Trim(string(item.ID), "\"")
		if id == "null" {
			id = ""
		}
		row := NewsFeedItem{SourceID: id, At: at, Title: strutil.SubInBetween(item.Content, "【", "】"),
			Content: item.Content, URL: item.URL}
		for _, tag := range item.Tags {
			row.Tags = append(row.Tags, tag.Name)
			row.IsRed = row.IsRed || tag.Name == "焦点"
		}
		out = append(out, row)
	}
	return out, nil
}

// TradingViewHeadline TradingView 中文新闻列表里的一条；正文另取。
type TradingViewHeadline struct {
	ID        string
	Title     string
	Published time.Time
	URL       string
}

// FetchTradingViewHeadlines 取 TradingView 中文新闻列表的前 11 条有标题的新闻。
// client 为 nil 时走行情出口（独立产品用 market-egress.json 的 proxy_domains 给这两个域名配代理）；
// 桌面传入按“海外代理”设置建的客户端。
func FetchTradingViewHeadlines(ctx context.Context, client *resty.Client) ([]TradingViewHeadline, error) {
	body, err := tradingViewGet(ctx, client, tradingViewFeedURL, tradingViewFeedTimeout)
	if err != nil {
		return nil, err
	}
	return ParseTradingViewHeadlines(body)
}

// ParseTradingViewHeadlines 解析新闻列表；无标题的条目跳过，最多留 11 条。
func ParseTradingViewHeadlines(body []byte) ([]TradingViewHeadline, error) {
	var payload struct {
		Items []struct {
			ID        string `json:"id"`
			Title     string `json:"title"`
			Published int64  `json:"published"`
		} `json:"items"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("TradingView 新闻列表：%w", err)
	}
	if payload.Items == nil {
		return nil, errors.New("TradingView 响应缺少新闻列表")
	}
	out := []TradingViewHeadline{}
	for i, item := range payload.Items {
		if i >= tradingViewFeedLimit {
			break
		}
		if item.Title == "" {
			continue
		}
		id := strings.TrimSpace(item.ID)
		out = append(out, TradingViewHeadline{ID: id, Title: item.Title,
			Published: time.Unix(item.Published, 0).In(TradingLocation), URL: "https://cn.tradingview.com/news/" + item.ID})
	}
	return out, nil
}

// FetchTradingViewSummary 取一条新闻的摘要正文；源返回空摘要时为 ""、不报错。
func FetchTradingViewSummary(ctx context.Context, client *resty.Client, id string) (string, error) {
	body, err := tradingViewGet(ctx, client, tradingViewStoryURL+url.QueryEscape(id), tradingViewStoryTimeout)
	if err != nil {
		return "", err
	}
	var detail struct {
		ShortDescription string `json:"shortDescription"`
	}
	if err := json.Unmarshal(body, &detail); err != nil {
		return "", fmt.Errorf("TradingView 正文：%w", err)
	}
	return detail.ShortDescription, nil
}

func tradingViewGet(ctx context.Context, client *resty.Client, endpoint string, timeout time.Duration) ([]byte, error) {
	if client == nil {
		client = egressJSONClient
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	resp, err := client.R().SetContext(reqCtx).
		SetHeader("Origin", tradingViewOrigin).
		SetHeader("Referer", tradingViewOrigin+"/").
		SetHeader("User-Agent", tradingViewUA).
		Get(endpoint)
	if err != nil {
		return nil, err
	}
	if !resp.IsSuccess() {
		return nil, fmt.Errorf("TradingView 响应 HTTP %d", resp.StatusCode())
	}
	return resp.Body(), nil
}

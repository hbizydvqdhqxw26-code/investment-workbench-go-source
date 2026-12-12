package data

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/board"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/logger"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"io"
	"net/http"
	"time"
)

// SectorAnchor 财联社板块异动事件（定义在 datasets/board）。
type SectorAnchor = board.SectorAnchor

// ClsMarketApi 财联社市场数据接口
type ClsMarketApi struct{}

func NewClsMarketApi() *ClsMarketApi {
	return &ClsMarketApi{}
}

// MarketEmotion 市场情绪数据
type MarketEmotion struct {
	MarketDegree      string `json:"market_degree"`          // 市场热度 0-100
	ShszBalance       string `json:"shsz_balance"`           // 两市成交额
	ShszBalanceChange string `json:"shsz_balance_change_px"` // 成交额变化
	UpRatio           string `json:"up_ratio"`               // 涨停封板率（非全市场上涨比例）
	UpRatioNum        string `json:"up_ratio_num"`           // 涨停家数（非全市场上涨家数）
	Performance       string `json:"performance"`            // 表现(涨幅)
	UpOpenRatio       string `json:"up_open_ratio"`          // 开板率
	ProfitRatio       string `json:"profit_ratio"`           // 获利率
	UpDownDis         struct {
		SuspendNum int `json:"suspend_num"` // 停牌
		UpNum      int `json:"up_num"`      // 涨停
		DownNum    int `json:"down_num"`    // 跌停
		RiseNum    int `json:"rise_num"`    // 上涨
		FallNum    int `json:"fall_num"`    // 下跌
		FlatNum    int `json:"flat_num"`    // 平
	} `json:"up_down_dis"`
	LimitUpBoard struct {
		Row1 []string `json:"row1"` // ["一板","二板","三板","高度板"]
		Row2 []string `json:"row2"` // 数量
		Row3 []string `json:"row3"` // 连板率
	} `json:"limit_up_board"`
}

// GetMarketEmotion 获取市场情绪数据
func (a *ClsMarketApi) GetMarketEmotion() (*MarketEmotion, error) {
	url := "https://x-quote.cls.cn/v2/quote/a/stock/emotion?app=CailianpressWeb&os=web&sv=8.7.9"
	body, err := a.httpGet(url)
	if err != nil {
		logger.SugaredLogger.Errorf("获取市场情绪数据失败: %v", err)
		return nil, err
	}
	var resp struct {
		Code *int          `json:"code"`
		Msg  string        `json:"msg"`
		Data MarketEmotion `json:"data"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		logger.SugaredLogger.Errorf("解析市场情绪数据失败: %v", err)
		return nil, err
	}
	if resp.Code == nil || *resp.Code != 200 {
		code := 0
		if resp.Code != nil {
			code = *resp.Code
		}
		return nil, fmt.Errorf("财联社市场情绪接口异常 code=%d msg=%s", code, resp.Msg)
	}
	return &resp.Data, nil
}

// IndexQuoteItem 指数行情
type IndexQuoteItem = market.IndexQuoteItem

// GetIndexQuotes 获取A股主要指数行情（来源于财联社首页API）
func (a *ClsMarketApi) GetIndexQuotes() ([]IndexQuoteItem, error) {
	url := "https://x-quote.cls.cn/quote/index/home?app=CailianpressWeb&os=web&sv=8.7.9"
	body, err := a.httpGet(url)
	if err != nil {
		logger.SugaredLogger.Errorf("获取指数行情失败: %v", err)
		return nil, err
	}
	var resp struct {
		Code *int   `json:"code"`
		Msg  string `json:"msg"`
		Data struct {
			IndexQuote []IndexQuoteItem `json:"index_quote"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		logger.SugaredLogger.Errorf("解析指数行情失败: %v", err)
		return nil, err
	}
	if resp.Code == nil || *resp.Code != 200 {
		code := 0
		if resp.Code != nil {
			code = *resp.Code
		}
		return nil, fmt.Errorf("财联社指数接口异常 code=%d msg=%s", code, resp.Msg)
	}
	return resp.Data.IndexQuote, nil
}

// GetSectorAnchors 获取板块异动时间点
// date 格式: "2026-07-22" 或 "20260722"
func (a *ClsMarketApi) GetSectorAnchors(date string) ([]SectorAnchor, error) {
	return board.SectorAnchors(context.Background(), date)
}

func (a *ClsMarketApi) httpGet(url string) ([]byte, error) {
	client := &http.Client{Timeout: 10 * time.Second}
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", getRandomUA())
	req.Header.Set("Referer", "https://www.cls.cn/finance")

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	return io.ReadAll(resp.Body)
}

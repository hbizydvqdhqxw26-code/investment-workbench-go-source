package securitycatalog

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/go-resty/resty/v2"
)

const FundSuggestionsURL = "https://fundsuggest.eastmoney.com/FundSearch/api/FundSearchAPI.ashx"

// OnlineFunds only reads the suggestion list. Any desktop cache update remains
// with the separate caller that owns the writable database.
func OnlineFunds(ctx context.Context, client *resty.Client, key string) ([]FundBasic, error) {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	if client == nil {
		return nil, fmt.Errorf("东财基金搜索缺少 HTTP 客户端")
	}
	resp, err := client.R().SetContext(ctx).SetResponseBodyLimit(2<<20).
		SetHeader("User-Agent", "Mozilla/5.0").
		SetHeader("Referer", "https://fund.eastmoney.com/").
		SetQueryParams(map[string]string{"callback": "", "m": "1", "key": key}).
		Get(FundSuggestionsURL)
	if err != nil {
		return nil, err
	}
	if !resp.IsSuccess() {
		return nil, fmt.Errorf("东财基金搜索响应 HTTP %d", resp.StatusCode())
	}
	var result struct {
		ErrCode *int `json:"ErrCode"`
		Datas   []struct {
			Code         string `json:"Code"`
			Name         string `json:"Name"`
			CategoryDesc string `json:"CATEGORYDESC"`
			FundBaseInfo *struct {
				FType string `json:"FTYPE"`
			} `json:"FundBaseInfo"`
		} `json:"Datas"`
	}
	if err := json.Unmarshal(resp.Body(), &result); err != nil {
		return nil, err
	}
	if result.ErrCode == nil || *result.ErrCode != 0 || result.Datas == nil {
		return nil, fmt.Errorf("东财基金搜索响应缺少有效数据")
	}
	funds := make([]FundBasic, 0, len(result.Datas))
	for _, item := range result.Datas {
		if item.Code == "" || item.Name == "" {
			return nil, fmt.Errorf("东财基金搜索返回无法识别的基金行")
		}
		ftype := item.CategoryDesc
		if item.FundBaseInfo != nil && item.FundBaseInfo.FType != "" {
			ftype = item.FundBaseInfo.FType
		}
		funds = append(funds, FundBasic{Code: item.Code, Name: item.Name, Type: ftype})
	}
	return funds, nil
}

package data

import (
	"context"
	"fmt"
	"strings"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/capability"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/anomaly"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/logger"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"go-stock/backend/db"
	"go-stock/backend/models"
	"go-stock/backend/util"
)

type StockChangeItem struct {
	Time       string  `json:"time" md:"时间"`
	Code       string  `json:"code" md:"股票代码"`
	Name       string  `json:"name" md:"股票名称"`
	Market     int     `json:"market" md:"-"`
	ChangeType int     `json:"changeType" md:"-"`
	TypeName   string  `json:"typeName" md:"异动类型"`
	Volume     int64   `json:"volume" md:"数量"`
	Price      float64 `json:"price" md:"价格"`
	ChangeRate float64 `json:"changeRate" md:"涨跌幅(%)"`
	Amount     float64 `json:"amount" md:"金额"`
	Industry   string  `json:"industry" md:"所属行业"`
	Concept    string  `json:"concept" md:"所属概念"`
}

type StockChangesResponse struct {
	TotalCount int               `json:"totalCount"`
	Data       []StockChangeItem `json:"data"`
	AsOf       string            `json:"asOf,omitempty"`
	Status     string            `json:"status"`
	Stale      bool              `json:"stale"`
	TradeDate  string            `json:"tradeDate,omitempty"`
	FetchedAt  string            `json:"fetchedAt,omitempty"`
}

type StockChangesApi struct{}

func NewStockChangesApi() *StockChangesApi {
	return &StockChangesApi{}
}

// GetStockChanges enriches and archives fresh desktop observations.
func (a *StockChangesApi) GetStockChanges(changeTypes []int, pageIndex, pageSize int) *StockChangesResponse {
	ctx := resolve.WithFresh(context.Background())
	env := anomaly.Changes(ctx, changeTypes, pageIndex, pageSize)
	result := &StockChangesResponse{
		TotalCount: len(env.Value.Rows),
		Data:       make([]StockChangeItem, 0, len(env.Value.Rows)),
		AsOf:       env.AsOf,
		FetchedAt:  env.FetchedAt,
		Status:     env.Status,
		Stale:      env.Status == contract.StatusStale,
		TradeDate:  env.Key.Date,
	}
	if !env.HasValue() {
		return result
	}

	codes := make([]string, 0, len(env.Value.Rows))
	for _, row := range env.Value.Rows {
		codes = append(codes, bareCode(row.Code))
	}
	stockInfo := a.getStockInfoMap(codes)
	for _, row := range env.Value.Rows {
		item := StockChangeItem(row)
		if info, ok := stockInfo[bareCode(row.Code)]; ok {
			if item.Concept == "" {
				item.Concept = info.CONCEPT
			}
			if item.Industry == "" {
				item.Industry = info.INDUSTRY
			}
		}
		result.Data = append(result.Data, item)
	}

	if env.Layer == resolve.LayerLive && env.Status == contract.StatusOK && len(result.Data) > 0 && db.Dao != nil && sources.Writable() {
		if err := saveStockChanges(env.Key.Date, result.Data); err != nil {
			logger.SugaredLogger.Errorf("保存 %s 异动历史失败：%v", env.Key.Date, err)
		}
	}
	return result
}

// bareCode 归一证券代码 → 精简 6 位（all_stock_info.sec_uri_tycode 的口径）。
func bareCode(code string) string {
	if norm, ok := contract.NormalizeCode(code); ok && len(norm) == 8 {
		return norm[2:]
	}
	return strings.TrimSpace(code)
}

func (a *StockChangesApi) getStockInfoMap(stockCodes []string) map[string]models.AllStockInfo {
	result := make(map[string]models.AllStockInfo)
	if len(stockCodes) == 0 || db.Dao == nil {
		return result
	}

	var stockInfos []models.AllStockInfo
	if err := db.Dao.Model(&models.AllStockInfo{}).Where("sec_uri_tycode IN ?", stockCodes).Find(&stockInfos).Error; err != nil {
		logger.SugaredLogger.Errorf("查询股票信息失败: %v", err)
		return result
	}

	for _, info := range stockInfos {
		result[info.SECURITYCODE] = info
	}
	return result
}

func (a *StockChangesApi) GetStockChangesReadable(changeTypes []int, pageIndex, pageSize int) string {
	result := a.GetStockChanges(changeTypes, pageIndex, pageSize)
	if result == nil || len(result.Data) == 0 {
		return "暂无股票异动数据"
	}

	summary := fmt.Sprintf("共发现 %d 条股票异动记录", result.TotalCount)
	return summary + "\n\n" + util.MarkdownTableWithTitle("股票异动数据", result.Data)
}

// saveStockChanges 把已补行业、概念的异动写进桌面 stock.db；写法与独立 CLI 的 data collect 共用 capability 一处实现。
func saveStockChanges(day string, items []StockChangeItem) error {
	sqlDB, err := db.Dao.DB()
	if err != nil {
		return err
	}
	rows := make([]anomaly.Change, len(items))
	for i, item := range items {
		rows[i] = anomaly.Change(item)
	}
	_, err = capability.SaveStockChanges(context.Background(), sqlDB, day, rows, resolve.SystemClock().Now())
	return err
}

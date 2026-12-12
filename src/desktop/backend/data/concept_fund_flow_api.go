package data

import (
	"database/sql"
	"fmt"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/board"
	marketmodels "github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/models"
	"go-stock/backend/db"
	"go-stock/backend/models"
)

// ConceptFundFlowApi 概念资金流向采集 API
type ConceptFundFlowApi struct{}

func NewConceptFundFlowApi() *ConceptFundFlowApi {
	return &ConceptFundFlowApi{}
}

// FetchAndSave 留存统一资金观测的概念板块快照。
func (c *ConceptFundFlowApi) FetchAndSave() (int, error) {
	return collectBoardFunds(board.Funds, FundFlowBoardConcept)
}

// GetConceptFundFlowListByDate 按 SnapTime 的采集日期查询。源没有提供行情日期。
// 只取盘中时段；今天还没有盘中采集时回退到最近一个交易日（每个点自带 snap_time，调用方据此标实际日期）。
func (c *ConceptFundFlowApi) GetConceptFundFlowListByDate(code, date string) ([]models.ConceptFundFlowPoint, error) {
	if db.Dao == nil {
		return nil, fmt.Errorf("资金历史数据库未打开")
	}
	load := func(day string) ([]models.ConceptFundFlowPoint, error) {
		points := []models.ConceptFundFlowPoint{}
		q := fundFlowSessionQuery(db.Dao.Model(&marketmodels.ConceptFundFlow{}).
			Select("snap_time, net_inflow").
			Where("code = ? AND snap_time LIKE ?", code, day+"%"))
		if err := q.Order("snap_time ASC").Find(&points).Error; err != nil {
			return nil, fmt.Errorf("读取概念资金历史：%w", err)
		}
		return points, nil
	}
	points, err := load(date)
	if err != nil || len(points) > 0 {
		return points, err
	}
	if day := fundFlowFallbackDay(date, &marketmodels.ConceptFundFlow{}); day != "" {
		return load(day)
	}
	return points, nil
}

// GetConceptFundFlowTopListByDate 取指定采集日最近一次记录，包含净流入与净流出。
// 今天还没有采集时回退到最近一个交易日的最后一份（行内 snapTime 即实际采集时点）。
func (c *ConceptFundFlowApi) GetConceptFundFlowTopListByDate(date string, topN int) ([]marketmodels.ConceptFundFlow, error) {
	if db.Dao == nil {
		return nil, fmt.Errorf("资金历史数据库未打开")
	}
	if topN <= 0 {
		topN = 20
	}
	latest := func(day string) sql.NullString {
		var at sql.NullString
		_ = fundFlowSessionQuery(db.Dao.Model(&marketmodels.ConceptFundFlow{}).Select("MAX(snap_time)").
			Where("snap_time LIKE ?", day+"%")).Scan(&at).Error
		return at
	}
	at := latest(date)
	if !at.Valid || at.String == "" {
		if day := fundFlowFallbackDay(date, &marketmodels.ConceptFundFlow{}); day != "" {
			at = latest(day)
		}
	}
	list := []marketmodels.ConceptFundFlow{}
	if !at.Valid || at.String == "" {
		return list, nil
	}
	if err := db.Dao.Where("snap_time = ?", at.String).Order("net_inflow DESC").
		Limit(topN).Find(&list).Error; err != nil {
		return nil, fmt.Errorf("读取概念资金排名：%w", err)
	}
	return list, nil
}

// GetConceptFundFlowRankListByDate 获取指定采集日最后一次采集的概念资金排名
// direction: "inflow" 净流入降序（流入榜，仅净流入>0）；"outflow" 净流入升序（流出榜，仅净流入<0）
func (c *ConceptFundFlowApi) GetConceptFundFlowRankListByDate(date string, topN int, direction string) ([]marketmodels.ConceptFundFlow, error) {
	if db.Dao == nil {
		return nil, fmt.Errorf("资金历史数据库未打开")
	}
	if topN <= 0 {
		topN = 20
	}
	order, condition := "net_inflow DESC", "net_inflow > 0"
	if direction == "outflow" {
		order, condition = "net_inflow ASC", "net_inflow < 0"
	}
	latest := db.Dao.Model(&marketmodels.ConceptFundFlow{}).Select("MAX(snap_time)")
	if date != "" {
		latest = latest.Where("snap_time LIKE ?", date+"%")
	}
	list := []marketmodels.ConceptFundFlow{}
	if err := db.Dao.Where("snap_time = (?)", latest).Where(condition).
		Order(order).Limit(topN).Find(&list).Error; err != nil {
		return nil, fmt.Errorf("读取概念资金排名：%w", err)
	}
	return list, nil
}

// GetAllConceptCodes 读取统一资金观测的概念板块目录。
func (c *ConceptFundFlowApi) GetAllConceptCodes() []map[string]string {
	return boardFundCodes(board.Funds, FundFlowBoardConcept)
}

// CleanOldData 先把盘中快照汇总进日度表（fund_flow_daily，永久保留），
// 汇总成功后再删除 days 天前的盘中快照；汇总失败则不删。
func (c *ConceptFundFlowApi) CleanOldData(days int) int64 {
	return cleanFundFlowSnapshots(FundFlowBoardConcept, days)
}

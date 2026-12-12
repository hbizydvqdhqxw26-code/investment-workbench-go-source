package data

import (
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"go-stock/backend/db"
	"go-stock/backend/models"
	"time"

	"gorm.io/gorm"
)

type StockChangeHistoryService struct{}

// historyClock 历史库清理按上海日期计算保留期。
var historyClock = resolve.SystemClock()

func stockChangePartitionDate(at time.Time, daysAgo int) string {
	return at.In(TradingLocation).AddDate(0, 0, -daysAgo).Format(time.DateOnly)
}

func NewStockChangeHistoryService() *StockChangeHistoryService {
	return &StockChangeHistoryService{}
}

func (s *StockChangeHistoryService) GetHistoryList(query models.StockChangeHistoryQuery) (*models.StockChangeHistoryPageData, error) {
	if query.Page <= 0 {
		query.Page = 1
	}

	dbQuery := db.Dao.Model(&models.StockChangeHistory{})

	if query.StockCode != "" {
		dbQuery = dbQuery.Where("stock_code LIKE ?", "%"+query.StockCode+"%")
	}
	if query.StockName != "" {
		dbQuery = dbQuery.Where("stock_name LIKE ?", "%"+query.StockName+"%")
	}
	if query.ChangeType > 0 {
		dbQuery = dbQuery.Where("change_type = ?", query.ChangeType)
	}
	if len(query.ChangeTypes) > 0 {
		dbQuery = dbQuery.Where("change_type IN ?", query.ChangeTypes)
	}
	if query.TypeName != "" {
		dbQuery = dbQuery.Where("type_name = ?", query.TypeName)
	}
	if query.StartDate != "" {
		dbQuery = dbQuery.Where("change_date >= ?", query.StartDate)
	}
	if query.EndDate != "" {
		dbQuery = dbQuery.Where("change_date <= ?", query.EndDate)
	}
	if query.StartTime != "" {
		dbQuery = dbQuery.Where("change_time >= ?", query.StartTime)
	}
	if query.EndTime != "" {
		dbQuery = dbQuery.Where("change_time <= ?", query.EndTime)
	}
	if query.MinVolume > 0 {
		dbQuery = dbQuery.Where("volume >= ?", query.MinVolume)
	}
	if query.MinAmount > 0 {
		dbQuery = dbQuery.Where("amount >= ?", query.MinAmount)
	}
	if query.MinChangeRate != 0 {
		dbQuery = dbQuery.Where("change_rate >= ?", query.MinChangeRate)
	}
	if query.MaxChangeRate != 0 {
		dbQuery = dbQuery.Where("change_rate <= ?", query.MaxChangeRate)
	}
	if query.Industry != "" {
		dbQuery = dbQuery.Where("industry LIKE ?", "%"+query.Industry+"%")
	}
	if query.Concept != "" {
		dbQuery = dbQuery.Where("concept LIKE ?", "%"+query.Concept+"%")
	}

	// Filter dates before counting/paging so rows and page totals agree.
	var dates []string
	if err := dbQuery.Session(&gorm.Session{}).Distinct("change_date").Pluck("change_date", &dates).Error; err != nil {
		return nil, err
	}
	var closed []string
	for _, date := range dates {
		day, err := time.ParseInLocation(time.DateOnly, date, market.TradingLocation)
		if err != nil {
			continue
		}
		if verdict := market.LocalTradingDayAt(day); verdict.Known && !verdict.IsTrading {
			closed = append(closed, date)
		}
	}
	if len(closed) > 0 {
		dbQuery = dbQuery.Where("change_date NOT IN ?", closed)
	}
	var total int64
	if err := dbQuery.Count(&total).Error; err != nil {
		return nil, err
	}

	var list []models.StockChangeHistory
	offset := (query.Page - 1) * query.PageSize
	if err := dbQuery.Order("change_date DESC, change_time DESC").Offset(offset).Limit(query.PageSize).Find(&list).Error; err != nil {
		return nil, err
	}

	totalPages := int(total) / query.PageSize
	if int(total)%query.PageSize > 0 {
		totalPages++
	}

	return &models.StockChangeHistoryPageData{
		List:       list,
		Total:      total,
		Page:       query.Page,
		PageSize:   query.PageSize,
		TotalPages: totalPages,
	}, nil
}

func (s *StockChangeHistoryService) DeleteOldData(days int) error {
	cutoffDate := stockChangePartitionDate(historyClock.Now(), days)
	return db.Dao.Where("change_date < ?", cutoffDate).Delete(&models.StockChangeHistory{}).Error
}

type DailyChangeStats struct {
	ChangeDate string `json:"changeDate"`
	TotalCount int64  `json:"totalCount"`
	UpCount    int64  `json:"upCount"`
	DownCount  int64  `json:"downCount"`
	LimitUp    int64  `json:"limitUp"`
	LimitDown  int64  `json:"limitDown"`
}

type ChangeTypeDailyStats struct {
	ChangeDate string `json:"changeDate"`
	TypeName   string `json:"typeName"`
	Count      int64  `json:"count"`
}

type ChangeRankItem struct {
	Name      string `json:"name"`
	Code      string `json:"code,omitempty"`
	Count     int64  `json:"count"`
	UpCount   int64  `json:"upCount"`
	DownCount int64  `json:"downCount"`
}

type ChangeRankResult struct {
	TopStocks     []ChangeRankItem `json:"topStocks"`
	TopIndustries []ChangeRankItem `json:"topIndustries"`
	TopConcepts   []ChangeRankItem `json:"topConcepts"`
}

const (
	upChangeTypes   = "4,8201,8202,8193,64,8207,8209,8211,8213,8215"
	downChangeTypes = "8,8203,8204,8194,128,8208,8210,8212,8214,8216"
)

type DailyDimensionStats struct {
	ChangeDate string `json:"changeDate"`
	UpCount    int64  `json:"upCount"`
	DownCount  int64  `json:"downCount"`
	TotalCount int64  `json:"totalCount"`
}

type TypeCountStats struct {
	TypeName   string `json:"typeName"`
	UpCount    int64  `json:"upCount"`
	DownCount  int64  `json:"downCount"`
	TotalCount int64  `json:"totalCount"`
}

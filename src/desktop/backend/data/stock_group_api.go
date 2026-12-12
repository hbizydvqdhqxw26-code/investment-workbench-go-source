package data

import (
	"fmt"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"

	"gorm.io/gorm"
)

// @Author spark
// @Date 2025/4/3 11:18
// @Desc
// -----------------------------------------------------------------------------------
type Group struct {
	gorm.Model
	Name string `json:"name" gorm:"index"`
	Sort int    `json:"sort"`
}

func (Group) TableName() string {
	return "stock_groups"
}

type GroupStock struct {
	gorm.Model
	StockCode string `json:"stockCode" gorm:"index"`
	GroupId   int    `json:"groupId" gorm:"index"`
	GroupInfo Group  `json:"groupInfo" gorm:"foreignKey:GroupId;references:ID"`
}

func (GroupStock) TableName() string {
	return "group_stock_info"
}

type StockGroupApi struct {
	dao *gorm.DB
}

func NewStockGroupApi(dao *gorm.DB) *StockGroupApi {
	return &StockGroupApi{dao: dao}
}

func (receiver StockGroupApi) AddGroup(group Group) bool {
	// 检查是否已存在相同sort的组
	var existingGroup Group
	err := receiver.dao.Where("sort = ?", group.Sort).First(&existingGroup).Error

	// 如果存在相同sort的组，则将该组及之后的所有组向后移动一位
	if err == nil {
		// 处理sort冲突：将相同sort值及之后的所有组向后移动一位
		receiver.dao.Model(&Group{}).Where("sort >= ?", group.Sort).Update("sort", gorm.Expr("sort + ?", 1))
	}

	// 创建新组
	err = receiver.dao.Create(&group).Error
	return err == nil
}
func (receiver StockGroupApi) GetGroupList() ([]Group, error) {
	if receiver.dao == nil {
		return nil, fmt.Errorf("分组数据库未打开")
	}
	groups := []Group{}
	if err := receiver.dao.Order("sort ASC").Find(&groups).Error; err != nil {
		return nil, fmt.Errorf("读取分组：%w", err)
	}
	return groups, nil
}

func (receiver StockGroupApi) GetGroupStockByGroupId(groupId int) ([]GroupStock, error) {
	return receiver.getGroupStocks(&groupId)
}

// GetAllGroupStocks 一次返回全部分组-股票归属记录（预加载 GroupInfo）。
func (receiver StockGroupApi) GetAllGroupStocks() ([]GroupStock, error) {
	return receiver.getGroupStocks(nil)
}

func (receiver StockGroupApi) getGroupStocks(groupId *int) ([]GroupStock, error) {
	if receiver.dao == nil {
		return nil, fmt.Errorf("分组数据库未打开")
	}
	query := receiver.dao.Preload("GroupInfo")
	if groupId != nil {
		query = query.Where("group_id = ?", *groupId)
	}
	stockGroup := []GroupStock{}
	if err := query.Find(&stockGroup).Error; err != nil {
		return nil, fmt.Errorf("读取分组成员：%w", err)
	}
	return stockGroup, nil
}

func (receiver StockGroupApi) AddStockGroup(groupId int, stockCode string) bool {
	stockCode = contract.NormalizeQuoteInput(stockCode)
	err := receiver.dao.Where("group_id = ? and stock_code = ?", groupId, stockCode).FirstOrCreate(&GroupStock{
		GroupId:   groupId,
		StockCode: stockCode,
	}).Updates(&GroupStock{
		GroupId:   groupId,
		StockCode: stockCode,
	}).Error
	return err == nil
}

func (receiver StockGroupApi) RemoveStockGroup(code string, name string, id int) bool {
	if receiver.dao == nil {
		return false
	}
	deleted, err := deleteByCandidateKeys(
		code,
		func(exact string) (bool, error) {
			var count int64
			err := receiver.dao.Unscoped().Model(&GroupStock{}).Where("group_id = ? and stock_code = ?", id, exact).Count(&count).Error
			return count > 0, err
		},
		func(key string) *gorm.DB {
			return receiver.dao.Where("group_id = ? and stock_code = ?", id, key).Delete(&GroupStock{})
		},
	)
	return err == nil && deleted
}

func (receiver StockGroupApi) RemoveGroup(id int) bool {
	err := receiver.dao.Where("id = ?", id).Delete(&Group{}).Error
	err = receiver.dao.Where("group_id = ?", id).Delete(&GroupStock{}).Error
	return err == nil

}

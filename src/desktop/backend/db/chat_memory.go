package db

import (
	marketmodels "github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/models"
	"go-stock/backend/models"
	"log"
	"time"
)

type ChatMemory struct {
	ID        uint      `gorm:"primarykey" json:"id"`
	SessionID string    `gorm:"index;size:64" json:"sessionId"`
	Role      string    `gorm:"size:20" json:"role"`
	Content   string    `gorm:"type:text" json:"content"`
	CreatedAt time.Time `json:"createdAt"`
}

func (ChatMemory) TableName() string {
	return "chat_memory"
}

func ClearChatMemory(sessionID string) error {
	if !Dao.Migrator().HasTable(&ChatMemory{}) {
		return nil
	}
	return Dao.Where("session_id = ?", sessionID).Delete(&ChatMemory{}).Error
}

func AutoMigrate() {
	if err := MigrateWatchlistUnique(Dao); err != nil {
		// Fail startup before application writes can create more duplicate rows.
		panic(err)
	}
	Dao.AutoMigrate(
		&models.StockInfoHK{},
		&models.StockInfoUS{},
		&models.Tags{},
		&models.Telegraph{},
		&models.TelegraphTags{},
		&marketmodels.LongTigerRankData{},
		&models.BKDict{},
		&models.AllStockInfo{},
		&models.CronTask{},
		&models.AiAssistantSession{},
		&models.GlobalStockIndex{},
		&marketmodels.BKFundFlow{},
		&marketmodels.ConceptFundFlow{},
		&marketmodels.FundFlowDaily{},
		&models.FuturesPositionDaily{},
		&marketmodels.IntradayMarketSample{},
		&models.DailyOperationPlan{},
		&models.StockChangeHistory{},
		&models.StockTransactionCache{},
		&models.StockTransactionCacheMeta{},
		&models.PolicyNews{},
		// 侧栏取数归档（R-WB-157）：只新增表，不动已有表。
		&models.WbFetchArchive{},
		// 判断卡与次日对账（STAGE4）：候选 / 冻结账本 / 结算，只新增表。
		&models.JudgmentCandidate{},
		&models.JudgmentRecord{},
		&models.JudgmentSettlement{},
	)
	if err := DropRetiredStorage(Dao); err != nil {
		log.Printf("retired storage cleanup: %v", err)
	}
}

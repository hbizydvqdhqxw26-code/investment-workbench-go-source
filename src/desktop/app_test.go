package main

// 本文件只放不依赖网络、真实库和机器环境的用例；需要真实库存数据、联网或真实模型的探针
// 在 app_live_probe_test.go，只在 -tags live 下编译。

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/logger"
	"go-stock/backend/db"
	"go-stock/backend/models"
	"go-stock/backend/testsupport"
)

// @Author spark
// @Date 2025/2/24 9:35
// @Desc
// -----------------------------------------------------------------------------------
func TestIsHKTradingTime(t *testing.T) {
	f := IsHKTradingTime(time.Now())
	t.Log(f)
}

func TestIsUSTradingTime(t *testing.T) {

	date := time.Now()
	hour, minute, _ := date.Clock()
	logger.SugaredLogger.Infof("当前时间: %d:%d", hour, minute)

	t.Log(IsUSTradingTime(time.Now()))
}

// TestStockInfoUSJsonRoundTrip 美股基础信息的接口原样 JSON 能解析、能落库、能按代码读回。
func TestStockInfoUSJsonRoundTrip(t *testing.T) {
	testsupport.TempDB(t)
	AutoMigrate()

	jsonStr := "{\n\t\t\"id\" : 3334,\n\t\t\"created_at\" : \"2025-02-28 16:09:31.8342514+08:00\",\n\t\t\"updated_at\" : \"2025-02-28 16:09:31.8342514+08:00\",\n\t\t\"deleted_at\" : null,\n\t\t\"code\" : \"PUK.US\",\n\t\t\"name\" : \"英国保诚集团\",\n\t\t\"full_name\" : \"\",\n\t\t\"e_name\" : \"\",\n\t\t\"exchange\" : \"NASDAQ\",\n\t\t\"type\" : \"stock\",\n\t\t\"is_del\" : 0,\n\t\t\"bk_name\" : null,\n\t\t\"bk_code\" : null\n\t}"

	v := &models.StockInfoUS{}
	if err := json.Unmarshal([]byte(jsonStr), v); err != nil {
		t.Fatalf("解析美股基础信息失败：%v", err)
	}
	if v.Code != "PUK.US" || v.Name != "英国保诚集团" {
		t.Fatalf("解析结果不对：code=%q name=%q", v.Code, v.Name)
	}
	if err := db.Dao.Create(v).Error; err != nil {
		t.Fatalf("落库失败：%v", err)
	}
	var got models.StockInfoUS
	if err := db.Dao.Where("code = ?", "PUK.US").First(&got).Error; err != nil {
		t.Fatalf("按代码读回失败：%v", err)
	}
	if got.Name != "英国保诚集团" || got.Exchange != "NASDAQ" {
		t.Fatalf("读回内容不对：name=%q exchange=%q", got.Name, got.Exchange)
	}
}

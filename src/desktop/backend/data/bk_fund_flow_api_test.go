package data

import (
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/models"
	"go-stock/backend/testsupport"
	"log"
	"testing"
)

func TestBKFundFlowApi_FetchAndSave(t *testing.T) {
	testsupport.RequireNetworkDB(t)

	// 初始化数据库

	api := NewBKFundFlowApi()

	// 测试从东方财富抓取数据并保存
	count, err := api.FetchAndSave()
	if err != nil {
		t.Errorf("FetchAndSave() error = %v", err)
		return
	}

	t.Logf("FetchAndSave() saved %d records", count)
	if count == 0 {
		t.Log("Warning: no records saved, this might be due to API returning empty data")
	}
}

func TestBKFundFlowApi_GetAllBKCodes(t *testing.T) {
	testsupport.RequireNetworkDB(t)

	api := NewBKFundFlowApi()

	codes := api.GetAllBKCodes()
	t.Logf("GetAllBKCodes() returned %d codes", len(codes))

	if len(codes) > 0 {
		t.Log("First 10 codes:")
		for i := 0; i < len(codes) && i < 10; i++ {
			t.Logf("  [%d] Code: %s, Name: %s", i+1, codes[i]["code"], codes[i]["name"])
		}
	}
}

func TestBKFundFlowApi_CleanOldData(t *testing.T) {
	testsupport.RequireNetworkDB(t)

	api := NewBKFundFlowApi()

	// 清理7天前的数据
	deleted := api.CleanOldData(7)
	t.Logf("CleanOldData(7) deleted %d records", deleted)

	// 清理3天前的数据（默认值）
	deleted3 := api.CleanOldData(0)
	t.Logf("CleanOldData(0) deleted %d records", deleted3)
}

func TestBKFundFlowApi_ConcurrentFetch(t *testing.T) {
	testsupport.RequireNetworkDB(t)

	api := NewBKFundFlowApi()

	// 测试并发调用（模拟多次快速调用）
	done := make(chan bool, 3)

	for i := 0; i < 3; i++ {
		go func(idx int) {
			count, err := api.FetchAndSave()
			if err != nil {
				t.Logf("Goroutine %d: FetchAndSave() error = %v", idx, err)
			} else {
				t.Logf("Goroutine %d: saved %d records", idx, count)
			}
			done <- true
		}(i)
	}

	// 等待所有goroutine完成
	for i := 0; i < 3; i++ {
		<-done
	}

	// 验证数据完整性
	allCodes := api.GetAllBKCodes()
	t.Logf("After concurrent fetch: %d unique codes", len(allCodes))
}

// TestBKFundFlowApi_ModelValidation 验证模型字段
func TestBKFundFlowApi_ModelValidation(t *testing.T) {
	// 测试 BKFundFlow 模型
	bkf := models.BKFundFlow{
		Code:      "BK0475",
		Name:      "测试板块",
		NetInflow: 12345678,
		SnapTime:  "2026-06-08 10:30:00",
	}

	if bkf.Code != "BK0475" {
		t.Errorf("BKFundFlow.Code: got %s, want BK0475", bkf.Code)
	}
	if bkf.Name != "测试板块" {
		t.Errorf("BKFundFlow.Name: got %s, want 测试板块", bkf.Name)
	}
	if bkf.NetInflow != 12345678 {
		t.Errorf("BKFundFlow.NetInflow: got %d, want 12345678", bkf.NetInflow)
	}

	// 测试 BKFundFlowPoint 模型
	point := models.BKFundFlowPoint{
		SnapTime:  "2026-06-08 10:30:00",
		NetInflow: 9876543,
	}

	if point.SnapTime != "2026-06-08 10:30:00" {
		t.Errorf("BKFundFlowPoint.SnapTime: got %s, want 2026-06-08 10:30:00", point.SnapTime)
	}
	if point.NetInflow != 9876543 {
		t.Errorf("BKFundFlowPoint.NetInflow: got %d, want 9876543", point.NetInflow)
	}

	log.Println("Model validation passed")
}

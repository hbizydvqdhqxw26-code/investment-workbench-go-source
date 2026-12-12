//go:build live

package main

import (
	"context"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/logger"
	"go-stock/backend/data"
	"go-stock/backend/testsupport"
)

func TestCheckStockBaseInfo(t *testing.T) {
	testsupport.RequireEnvDB(t, "GO_STOCK_TEST_DB")
	NewApp().CheckStockBaseInfo(context.Background())
}

func TestGetScreenResolution(t *testing.T) {
	x, y, w, h, err := getScreenResolution()
	if err != nil {
		logger.SugaredLogger.Errorf("get screen resolution error:%s", err.Error())
		return
	}
	logger.SugaredLogger.Infof("x:%d,y:%d,w:%d,h:%d", x, y, w, h)

}

func TestTradingSessionDateLive(t *testing.T) {
	now := time.Now()
	date, _, err := data.SessionDate(now)
	if err != nil {
		t.Fatal(err)
	}
	if date.IsZero() || date.After(now) {
		t.Fatalf("invalid session date %v for %v", date, now)
	}
	t.Log(date)
}

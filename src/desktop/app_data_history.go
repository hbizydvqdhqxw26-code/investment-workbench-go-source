package main

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/capability"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"go-stock/backend/apppath"
)

func (a *App) ReadDataCoverage() (string, error) {
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	source := capability.AnomalySource{HistoryDB: apppath.File("stock.db")}
	return archivePacket(source.Coverage(ctx))
}

func (a *App) ReadFuturesHistory(input capability.FuturesHistoryInput) (string, error) {
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	source := capability.AnomalySource{HistoryDB: apppath.File("stock.db")}
	return archivePacket(source.FuturesHistory(ctx, input))
}

func (a *App) ReadFuturesCoverage() (string, error) {
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	source := capability.AnomalySource{HistoryDB: apppath.File("stock.db")}
	return archivePacket(source.FuturesCoverage(ctx))
}

func (a *App) ReadFuturesDaily(rawCode string) (string, error) {
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	code := strings.ToUpper(strings.TrimSpace(rawCode))
	bars, err := market.ReadFuturesDaily(ctx, code, nil)
	if err != nil {
		return "", err
	}
	state := struct {
		Code     string                   `json:"code"`
		Provider string                   `json:"provider"`
		Bars     []market.FuturesDailyBar `json:"bars"`
	}{code, market.FuturesDailySource, bars}
	raw, err := json.Marshal(state)
	return string(raw), err
}

func archivePacket(packet capability.Packet, err error) (string, error) {
	if err != nil {
		return "", err
	}
	raw, err := packet.JSON()
	return string(raw), err
}

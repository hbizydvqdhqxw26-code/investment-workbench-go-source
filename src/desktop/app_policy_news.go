package main

import (
	"context"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/capability"
	"go-stock/backend/apppath"
)

// ReadPolicyNewsArchive reads the same local policy archive as CLI and MCP.
func (a *App) ReadPolicyNewsArchive(input capability.PolicyNewsArchiveInput) (string, error) {
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	source := capability.AnomalySource{HistoryDB: apppath.File("stock.db")}
	packet, err := source.PolicyNewsArchive(ctx, input)
	if err != nil {
		return "", err
	}
	raw, err := packet.JSON()
	return string(raw), err
}

// Package kline 提供共享日线、换手与周期读取入口。
package kline

import (
	"context"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/kline/raw"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

type (
	Bar    = raw.Bar
	Series = raw.Series
)

const (
	DatasetID       = raw.DatasetID
	Basis           = raw.Basis
	SourceTickFlow  = raw.SourceTickFlow
	SourceFuyao     = raw.SourceFuyao
	SourceTencent   = raw.SourceTencent
	SourceTDXStock  = raw.SourceTDXStock
	SourceTDXIndex  = raw.SourceTDXIndex
	SourceTDXLegacy = raw.SourceTDXLegacy
	MaxCount        = raw.MaxCount
	DefaultBudget   = raw.DefaultBudget
	RepairBudget    = raw.RepairBudget
	DefaultLead     = raw.DefaultLead
	SettleAfter     = raw.SettleAfter
	TickFlowTimeout = raw.TickFlowTimeout
	FuyaoTimeout    = raw.FuyaoTimeout
	TencentTimeout  = raw.TencentTimeout
	TDXTimeout      = raw.TDXTimeout
)

func NewUnadjustedResolver(clock resolve.Clock, stores ...resolve.Store) *resolve.Resolver[Series] {
	return raw.NewUnadjustedResolver(clock, stores...)
}

func UseUnadjusted(r *resolve.Resolver[Series]) func() { return raw.UseUnadjusted(r) }

func ClosedUnadjusted(ctx context.Context, code, through string, count int) resolve.Envelope[Series] {
	return raw.ClosedUnadjusted(ctx, code, through, count)
}

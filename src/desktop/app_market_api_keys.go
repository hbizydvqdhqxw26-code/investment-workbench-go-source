package main

import (
	"context"

	"go-stock/backend/data"
)

// GetMarketProviderKeys 返回行情数据源（扶摇 / TickFlow）API Key 配置状态（仅脱敏串）。
func (a *App) GetMarketProviderKeys() []data.MarketProviderKeyStatus {
	return data.GetMarketProviderKeys()
}

// SaveMarketProviderKey 验证并保存指定行情数据源的 API Key 到本机，成功后通知图表刷新。
func (a *App) SaveMarketProviderKey(provider, apiKey string) data.MarketProviderKeySaveResult {
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	res := data.SaveMarketProviderKey(ctx, provider, apiKey)
	if res.Ok && a.ctx != nil && a.ctx.Err() == nil {
		wailsEmit(a.ctx, "market:dayk", map[string]string{"code": "*", "adjust": ""})
	}
	return res
}

// ClearMarketProviderKey 清除界面保存的本地行情数据源 API Key。
func (a *App) ClearMarketProviderKey(provider string) data.MarketProviderKeySaveResult {
	res := data.ClearMarketProviderKey(provider)
	if res.Ok && a.ctx != nil && a.ctx.Err() == nil {
		wailsEmit(a.ctx, "market:dayk", map[string]string{"code": "*", "adjust": ""})
	}
	return res
}

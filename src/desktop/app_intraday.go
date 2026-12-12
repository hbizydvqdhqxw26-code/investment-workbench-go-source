package main

import (
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/capability"
	"go-stock/backend/data"
	"go-stock/backend/db"
)

// 盘中留存与板块资金线族的只读入口。
//
// 两个方法在 2026-11-17 之前只存在于前端（core/backend.ts 的可选接口 + 浏览器 mock），
// 正式程序里调用会落到「当前后端还没有…请更新程序」的拒绝分支，热力格、线族、
// 昨日同期曲线因此看不到。这里把读取补上；采集任务本来就在跑（见 app.go 的内置任务）。

// GetIntradayPulse 今日与前一交易日的 5 分钟留存（intraday_market_sample）。
// 供涨跌分布（上涨家数曲线）、短线情绪（涨停 / 炸板曲线）、大盘温度（涨跌中位数）共用。
func (a *App) GetIntradayPulse() data.IntradayPulse {
	return data.GetIntradayPulse()
}

// GetBoardFlowLines 板块资金线族 / 热力格：最近一个交易日流入、流出各前 top 名的
// 5 分钟主力累计曲线。kind 取 industry / concept。
func (a *App) GetBoardFlowLines(kind string, top int) capability.BoardFlowLines {
	return capability.ReadBoardFlowLines(db.Dao, kind, top)
}

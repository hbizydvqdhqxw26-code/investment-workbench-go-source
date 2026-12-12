package data

import (
	"fmt"
	"sort"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/models"
	"go-stock/backend/db"
)

// 盘中 5 分钟留存的出口（GetIntradayPulse）。
//
// 只读本机 intraday_market_sample（本机采集器连续竞价每 5 分钟留一行）。绝不补零：某一格没采到就是 null。
//
// 形状与前端 core/intradayWire.ts 的 IntradayPulseWire 一一对应（snake_case）：
// 消费方是涨跌分布（上涨家数曲线）、短线情绪（涨停 / 炸板曲线）、大盘温度（涨跌中位数）。

// IntradayPulseRow 一个 5 分钟留存格。指针为 nil 表示这一格当时没采到。
type IntradayPulseRow struct {
	Time        string   `json:"time"` // HH:MM，留存格的钟点
	Up          *int     `json:"up"`
	Down        *int     `json:"down"`
	Flat        *int     `json:"flat"`
	Median      *float64 `json:"median"` // 全市场涨跌幅中位数（百分数）
	AmountTotal *float64 `json:"amount_total"`
	ShIndexPct  *float64 `json:"sh_index_pct"`
	ZT          *int     `json:"zt"`
	ZB          *int     `json:"zb"`
	DT          *int     `json:"dt"`
	SealRate    *float64 `json:"seal_rate"`
	MaxBoard    *int     `json:"max_board"`
	YRate       *float64 `json:"y_rate"`
	// Bins 11 档各档家数（涨停 → 跌停）。
	Bins []int `json:"bins,omitempty"`
}

// IntradayPulse 今天与前一交易日的 5 分钟留存。
type IntradayPulse struct {
	TradeDate string             `json:"trade_date"`
	PrevDate  string             `json:"prev_date"`
	Phase     string             `json:"phase"`
	Today     []IntradayPulseRow `json:"today"`
	Prev      []IntradayPulseRow `json:"prev"`
	FetchedAt string             `json:"fetched_at"`
	TodayNote string             `json:"today_note,omitempty"`
	PrevNote  string             `json:"prev_note,omitempty"`
	Error     string             `json:"error,omitempty"`
}

// GetIntradayPulse 读最近两个有留存的交易日：前者是 today，后者是 prev。
func GetIntradayPulse() IntradayPulse {
	now := time.Now().In(TradingLocation)
	out := IntradayPulse{
		Phase:     string(TradingPhaseAt(now)),
		Today:     []IntradayPulseRow{},
		Prev:      []IntradayPulseRow{},
		FetchedAt: now.Format(time.DateTime),
	}

	if db.Dao == nil {
		out.Error = "数据库未打开"
		return out
	}

	var localDates []string
	if err := db.Dao.Model(&models.IntradayMarketSample{}).
		Distinct("trade_date").
		Order("trade_date DESC").
		Limit(4).
		Pluck("trade_date", &localDates).Error; err != nil {
		out.Error = "读取盘中留存失败：" + err.Error()
		return out
	}
	dates := make([]string, 0, len(localDates))
	for _, d := range localDates {
		if d != "" {
			dates = append(dates, d)
		}
	}
	sort.Slice(dates, func(i, j int) bool { return dates[i] > dates[j] })

	if len(dates) == 0 {
		out.TodayNote = "暂无盘中留存（连续竞价每 5 分钟采一行）"
		return out
	}

	out.TradeDate = dates[0]
	todayRows, err := intradayPulseRows(dates[0])
	if err != nil {
		out.Error = err.Error()
		return out
	}
	out.Today = todayRows
	if len(todayRows) == 0 {
		out.TodayNote = fmt.Sprintf("%s 没有盘中留存", dates[0])
	}

	if len(dates) < 2 {
		out.PrevNote = fmt.Sprintf("没有 %s 之前的盘中留存，昨日同期画不出来", dates[0])
		return out
	}
	out.PrevDate = dates[1]
	prevRows, err := intradayPulseRows(dates[1])
	if err != nil {
		out.PrevNote = fmt.Sprintf("%s 的盘中留存读取失败：%v", dates[1], err)
		return out
	}
	out.Prev = prevRows
	if len(prevRows) == 0 {
		out.PrevNote = fmt.Sprintf("没有 %s 的盘中留存，昨日同期画不出来", dates[1])
	}
	return out
}

func intradayPulseRows(date string) ([]IntradayPulseRow, error) {
	var rows []models.IntradayMarketSample
	if err := db.Dao.Where("trade_date = ?", date).Order("minute ASC").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("读取 %s 盘中留存：%w", date, err)
	}
	out := make([]IntradayPulseRow, 0, len(rows))
	for _, r := range rows {
		out = append(out, IntradayPulseRow{
			Time:        minuteClock(r.Minute),
			Up:          r.Up,
			Down:        r.Down,
			Flat:        r.Flat,
			Median:      r.Median,
			AmountTotal: r.AmountTotal,
			ShIndexPct:  r.ShIndexPct,
			ZT:          r.ZT,
			ZB:          r.ZB,
			DT:          r.DT,
			SealRate:    r.SealRate,
			MaxBoard:    r.MaxBoard,
			YRate:       r.YRate,
		})
	}
	return out, nil
}

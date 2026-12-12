package market

import (
	"fmt"
	"strings"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
)

const (
	closeBreadthProvider    = "东方财富全市场行情"
	marketQuotesCloseMinute = 15*60 + 31
	// MarketQuotesCloseDelay leaves one minute after fixed-price trading ends.
	MarketQuotesCloseDelay = time.Duration(marketQuotesCloseMinute-MinuteAfternoonClose) * time.Minute
	// SeededUniverseNote 使用公开证券名单种子时的说明文字；属于常规口径提示而非广度数据缺项。
	SeededUniverseNote = "按已保存的公开沪深京证券名单取数，可能缺少近期变动"
)

type marketBreadthClose struct {
	Date       string `gorm:"primaryKey"`
	Up         int
	Down       int
	Flat       int
	Sample     int
	Universe   int
	Quoted     int
	AsOf       string
	FetchedAt  string
	Phase      string
	Source     string
	Status     string
	Note       string
	Quality    int
	medianPct  *float64
	amountYuan *float64
}

// InBreadthCloseCaptureWindow 在收盘后留出报价落定时间，现有采集任务和启动入口均可补存当日。
func InBreadthCloseCaptureWindow(at time.Time) bool {
	local := at.In(TradingLocation)
	return local.Weekday() != time.Saturday && local.Weekday() != time.Sunday &&
		local.Hour()*60+local.Minute() >= marketQuotesCloseMinute
}

// marketBreadthCloseFrom 用一份全市场行情检查当日收盘快照（取得时刻须为当日）。
func marketBreadthCloseFrom(day time.Time, q MarketQuotes, st QuotesState) (marketBreadthClose, error) {
	captured, _ := time.ParseInLocation(time.DateTime, st.FetchedAt, TradingLocation)
	quoteErr := joinMarketProblems(st.Error, q.Warning)
	record, err := marketBreadthCloseForDay(day, captured, q.Rows, q.Universe, quoteErr, q.UniverseNote)
	if err != nil {
		if quoteErr != "" {
			return marketBreadthClose{}, fmt.Errorf("%w：%s", err, quoteErr)
		}
		return marketBreadthClose{}, err
	}
	if q.Provider != "" {
		record.Source = q.Provider
	}
	return record, nil
}

func marketBreadthCloseForDay(now, captured time.Time, rows []MarketSnapshotRow, universe int, quoteErr, universeErr string) (marketBreadthClose, error) {
	date := now.In(TradingLocation).Format(time.DateOnly)
	captured = captured.In(TradingLocation)
	if captured.IsZero() || captured.Format(time.DateOnly) != date {
		return marketBreadthClose{}, fmt.Errorf("%s 没有同日全市场快照", date)
	}

	sameDay := make([]MarketSnapshotRow, 0, len(rows))
	var latest time.Time
	closeCount, priced := 0, 0
	for _, row := range rows {
		at := time.Unix(row.ts, 0).In(TradingLocation)
		// SQLite 快照保留逐股行情时点 AsOf，未序列化进程内的 ts。
		if row.ts == 0 {
			at, _ = time.ParseInLocation(contract.AsOfDateTimeLayout, row.AsOf, TradingLocation)
		}
		if at.Format(time.DateOnly) != date || at.After(captured) {
			continue
		}
		sameDay = append(sameDay, row)
		if !msTraded(&row) || row.ChangePct == nil {
			continue
		}
		priced++
		if at.After(latest) {
			latest = at
		}
		if at.Hour()*60+at.Minute() >= MinuteAfternoonClose {
			closeCount++
		}
	}
	if priced == 0 {
		return marketBreadthClose{}, fmt.Errorf("%s 没有交易日可确认的有效涨跌样本", date)
	}

	ov := MarketOverview{Universe: universe}
	fillMarketBreadth(&ov, sameDay)
	day := marketBreadthClose{
		Date: date, Source: closeBreadthProvider, Up: ov.Up, Down: ov.Down, Flat: ov.Flat,
		Sample: ov.Sample, Universe: universe, Quoted: len(sameDay),
		AsOf: latest.Format(contract.AsOfDateTimeLayout), FetchedAt: captured.Format(contract.AsOfDateTimeLayout),
		Phase: "close", Status: "ok", Quality: 3,
		medianPct: ov.Median, amountYuan: marketBreadthAmount(sameDay),
	}

	var gaps []string
	var infoNotes []string
	if quoteErr != "" {
		gaps = append(gaps, quoteErr)
	}
	if universeErr != "" {
		if strings.TrimSpace(universeErr) == SeededUniverseNote {
			infoNotes = append(infoNotes, universeErr)
		} else {
			gaps = append(gaps, universeErr)
		}
	}
	if universe == 0 || len(rows) != universe {
		gaps = append(gaps, fmt.Sprintf("全市场代码表 %d 只，取到报价 %d 只", universe, len(rows)))
	}
	if missing := len(rows) - len(sameDay); missing > 0 {
		gaps = append(gaps, fmt.Sprintf("%d 只报价交易日无法确认或不属于 %s", missing, date))
	}
	if missing := len(sameDay) - ov.Suspended - ov.Sample; missing > 0 {
		gaps = append(gaps, fmt.Sprintf("%d 只有价格、缺涨跌幅", missing))
	}
	// A 股收盘后约 5% 冷门/北交所股末笔成交落在收盘时点前，>=90% 有效样本达收盘时点即视为收盘定稿。
	if closeCount == 0 {
		gaps = append(gaps, fmt.Sprintf("%d/%d 个有效样本的行情时点已到收盘", closeCount, priced))
		day.Phase, day.Quality = "intraday", 0
	} else if closeCount*10 < priced*9 {
		gaps = append(gaps, fmt.Sprintf("%d/%d 个有效样本的行情时点已到收盘", closeCount, priced))
		day.Phase, day.Quality = "mixed", 1
	} else if len(gaps) > 0 {
		day.Quality = 2
	}
	if len(gaps) > 0 {
		day.Status = "partial"
		day.Note = strings.Join(append(gaps, infoNotes...), "；")
	} else if len(infoNotes) > 0 {
		day.Note = strings.Join(infoNotes, "；")
	}
	return day, nil
}

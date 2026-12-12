package market

import "time"

const (
	firstSZSETrialSession = "1990-12-01"
	historicalWeekendEnd  = "1993-12-31"
)

// The exchange's trial opening and the 1991-06-08 and 1991-08-17 sessions
// are described in exchange records. The remaining dates have positive
// volume in both TickFlow klines/batch and Tencent fqkline/get on 000001.SZ.
// This evidence covers dates, not all historic exchange sessions or prices.
// https://www.szse.cn/aboutus/sse/documents/P020180328485825173419.pdf
// https://www.stcn.com/zt/ksls/202106/t20210624_3369312.html
func historicalWeekendSession(local time.Time) (TradingDayVerdict, bool) {
	if local.Weekday() != time.Saturday && local.Weekday() != time.Sunday {
		return TradingDayVerdict{}, false
	}
	day := local.Format(time.DateOnly)
	if day < firstSZSETrialSession || day > historicalWeekendEnd {
		return TradingDayVerdict{}, false
	}
	switch day {
	case firstSZSETrialSession,
		"1991-01-05", "1991-01-12", "1991-01-19", "1991-01-26",
		"1991-02-02", "1991-02-09", "1991-02-23", "1991-03-02", "1991-03-09",
		"1991-04-06", "1991-04-13", "1991-04-20", "1991-05-04", "1991-05-11", "1991-05-18",
		"1991-06-01", "1991-06-08", "1991-06-15", "1991-06-22", "1991-07-06", "1991-07-20",
		"1991-08-17", "1991-08-24", "1991-08-31", "1991-09-07", "1991-09-14", "1991-09-21",
		"1991-09-28", "1991-09-29", "1991-10-05", "1991-10-12", "1991-10-19", "1991-10-26",
		"1991-11-02", "1991-11-09", "1991-11-16", "1991-11-23", "1991-11-30",
		"1991-12-07", "1991-12-14", "1991-12-21", "1991-12-28",
		"1992-02-01", "1992-02-02", "1992-05-03", "1992-10-04", "1993-01-03":
		return TradingDayVerdict{IsTrading: true, Known: true}, true
	}
	return TradingDayVerdict{Reason: "早期周末交易日缺少交叉验证"}, true
}

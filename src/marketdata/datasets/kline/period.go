package kline

import (
	"slices"
	"strings"
	"time"
)

func aggregateDaily(bars []Bar, period Period) []Bar {
	if len(bars) == 0 || period == Day {
		return bars
	}
	out := make([]Bar, 0, len(bars))
	start := 0
	key := periodKey(bars[0].Day, period)
	for i := 1; i < len(bars); i++ {
		next := periodKey(bars[i].Day, period)
		if next != key {
			out = append(out, aggregatePeriod(bars[start:i]))
			start, key = i, next
		}
	}
	return append(out, aggregatePeriod(bars[start:]))
}

func periodKey(day string, period Period) [2]int {
	at, _ := time.Parse(time.DateOnly, day)
	if period == Week {
		year, week := at.ISOWeek()
		return [2]int{year, week}
	}
	return [2]int{at.Year(), int(at.Month())}
}

type periodSum struct {
	total   float64
	missing bool
}

func (s *periodSum) add(n float64, known bool) {
	s.total += n
	s.missing = s.missing || !known
}

func (s periodSum) value() string {
	if s.missing {
		return ""
	}
	return decimal(s.total)
}

func aggregatePeriod(rows []Bar) Bar {
	first, last := rows[0], rows[len(rows)-1]
	out := Bar{Day: last.Day, Open: first.Open, Close: last.Close, High: first.High, Low: first.Low,
		RawOpen: first.RawOpen, RawClose: last.RawClose, RawHigh: first.RawHigh, RawLow: first.RawLow,
		VolumeUnit: "hands"}
	var sources []string
	var volume, amount, turnover periodSum
	var missingPrice, missingRaw bool
	for _, row := range rows {
		if row.Source != "" && !slices.Contains(sources, row.Source) {
			sources = append(sources, row.Source)
		}
		out.Provisional = out.Provisional || row.Provisional
		missingPrice = missingPrice || row.Open == "" || row.High == "" || row.Low == "" || row.Close == ""
		missingRaw = missingRaw || row.RawOpen == "" || row.RawHigh == "" || row.RawLow == "" || row.RawClose == ""
		out.High, out.Low = periodExtrema(out.High, out.Low, row.High, row.Low)
		out.RawHigh, out.RawLow = periodExtrema(out.RawHigh, out.RawLow, row.RawHigh, row.RawLow)
		shares, known := dailyNumber(row.Volume)
		if row.VolumeUnit == "shares" {
			shares /= 100
		}
		volume.add(shares, known && !row.VolumeAdjusted && (row.VolumeUnit == "hands" || row.VolumeUnit == "shares"))
		amount.add(dailyNumber(row.Amount))
		turnover.add(dailyNumber(row.TurnoverRate))
	}
	if missingPrice {
		out.Open, out.High, out.Low, out.Close = "", "", "", ""
	}
	if missingRaw {
		out.RawOpen, out.RawHigh, out.RawLow, out.RawClose = "", "", "", ""
	}
	out.Volume, out.Amount, out.TurnoverRate = volume.value(), amount.value(), turnover.value()
	out.Source = strings.Join(sources, "+")
	if out.TurnoverRate != "" {
		out.TurnoverSource = last.TurnoverSource
	}
	return out
}

func periodExtrema(high, low, nextHigh, nextLow string) (string, string) {
	currentHigh, haveHigh := dailyNumber(high)
	currentLow, haveLow := dailyNumber(low)
	if n, ok := dailyNumber(nextHigh); ok && (!haveHigh || n > currentHigh) {
		high = nextHigh
	}
	if n, ok := dailyNumber(nextLow); ok && (!haveLow || n < currentLow) {
		low = nextLow
	}
	return high, low
}

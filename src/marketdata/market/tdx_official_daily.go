package market

import (
	"encoding/binary"
	"fmt"
	"math"
	"slices"
	"strconv"
	"time"
)

func parseTDXArchiveDaily(data []byte, through string, limit int, index bool) ([]DailyRawBar, bool, error) {
	const recordSize = 32
	if len(data) == 0 || len(data)%recordSize != 0 || limit <= 0 {
		return nil, false, fmt.Errorf("invalid Tongdaxin daily file or range")
	}
	rows := make([]DailyRawBar, 0, min(limit+1, len(data)/recordSize))
	var later uint32
	for offset := len(data) - recordSize; offset >= 0 && len(rows) <= limit; offset -= recordSize {
		row := data[offset : offset+recordSize]
		field := func(offset int) uint32 { return binary.LittleEndian.Uint32(row[offset : offset+4]) }
		date := field(0)
		if later != 0 && later <= date {
			return nil, false, fmt.Errorf("unordered Tongdaxin trading days")
		}
		later = date
		at, err := time.Parse("20060102", strconv.FormatUint(uint64(date), 10))
		if err != nil {
			return nil, false, err
		}
		day := at.Format(time.DateOnly)
		if day > through || field(16) == 0 {
			continue
		}
		bar := DailyRawBar{Date: day, Open: float64(field(4)) / 100, High: float64(field(8)) / 100,
			Low: float64(field(12)) / 100, Close: float64(field(16)) / 100}
		if bar.Low <= 0 || bar.Low > min(bar.Open, bar.Close) || bar.High < max(bar.Open, bar.Close) {
			return nil, false, fmt.Errorf("invalid Tongdaxin daily OHLC on %s", day)
		}
		volume := float64(field(24))
		if !index {
			volume /= 100 // The archive uses hands for indices and shares for stocks.
		}
		bar.VolumeHands = &volume
		if amount := float64(math.Float32frombits(field(20))); amount >= 0 && !math.IsInf(amount, 0) {
			bar.AmountYuan = &amount
		}
		rows = append(rows, bar)
	}
	exhausted := len(rows) <= limit
	slices.Reverse(rows)
	return rows[max(0, len(rows)-limit):], exhausted, nil
}

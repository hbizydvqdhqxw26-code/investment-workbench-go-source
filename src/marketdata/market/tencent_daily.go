package market

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
)

const TencentDailyMaxDays = 550

type TencentDailyBar struct {
	Date   string   `json:"date"`
	Open   float64  `json:"open"`
	Close  float64  `json:"close"`
	High   float64  `json:"high"`
	Low    float64  `json:"low"`
	Volume *float64 `json:"volume"`
}

// TencentDailyRaw reads the explicit unadjusted day branch without rescaling prices.
func TencentDailyRaw(ctx context.Context, code string, start, end time.Time) ([]TencentDailyBar, error) {
	if len(code) != 8 || !(strings.HasPrefix(code, "sh") || strings.HasPrefix(code, "sz")) {
		return nil, fmt.Errorf("腾讯历史日线仅支持沪深证券")
	}
	if end.Before(start) || !end.Before(start.AddDate(0, 0, TencentDailyMaxDays)) {
		return nil, fmt.Errorf("腾讯日线窗口须为 1 至 %d 个自然日", TencentDailyMaxDays)
	}
	first, last := start.Format(time.DateOnly), end.Format(time.DateOnly)
	query := url.Values{"param": {fmt.Sprintf("%s,day,%s,%s,640,", code, first, last)}}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	raw, err := marketJSONGet(ctx, "https://web.ifzq.gtimg.cn/appstock/app/fqkline/get?"+query.Encode(), "https://gu.qq.com")
	if err != nil {
		return nil, err
	}
	return parseTencentDailyRaw(raw, code, first, last)
}

func parseTencentDailyRaw(raw []byte, code, first, last string) ([]TencentDailyBar, error) {
	var packet struct {
		Code *int
		Data map[string]struct{ Day [][]json.RawMessage }
	}
	if err := json.Unmarshal(raw, &packet); err != nil {
		return nil, fmt.Errorf("腾讯历史日线格式异常: %w", err)
	}
	rows := packet.Data[code].Day
	if packet.Code == nil || *packet.Code != 0 || rows == nil {
		return nil, fmt.Errorf("腾讯未返回 %s 的不复权日线", code)
	}
	bars := make([]TencentDailyBar, 0, len(rows))
	seen := make(map[string]bool, len(rows))
	for _, row := range rows {
		if len(row) < 6 {
			return nil, fmt.Errorf("腾讯日线字段不足")
		}
		var day string
		if err := json.Unmarshal(row[0], &day); err != nil {
			return nil, fmt.Errorf("腾讯日线日期无效: %w", err)
		}
		if _, err := time.Parse(time.DateOnly, day); err != nil || day < first || day > last || seen[day] {
			return nil, fmt.Errorf("腾讯日线日期越界、无效或重复: %s", day)
		}
		seen[day] = true
		open, o := tencentDailyNumber(row[1])
		close, c := tencentDailyNumber(row[2])
		high, h := tencentDailyNumber(row[3])
		low, l := tencentDailyNumber(row[4])
		if !o || !c || !h || !l || open <= 0 || close <= 0 || high <= 0 || low <= 0 {
			return nil, fmt.Errorf("腾讯日线价格无效: %s", day)
		}
		bar := TencentDailyBar{Date: day, Open: open, Close: close, High: high, Low: low}
		if volume, ok := tencentDailyNumber(row[5]); ok {
			bar.Volume = scaleTencentDailyVolume(code, volume)
		}
		bars = append(bars, bar)
	}
	return bars, nil
}

func tencentDailyNumber(raw json.RawMessage) (float64, bool) {
	var quoted string
	if len(raw) > 0 && raw[0] == '"' {
		if err := json.Unmarshal(raw, &quoted); err != nil {
			return 0, false
		}
		return contract.Num(quoted)
	}
	return contract.Num(string(raw))
}

func tencentDailyVolumeHands(code, raw string) *float64 {
	volume, ok := contract.Num(raw)
	if !ok {
		return nil
	}
	return scaleTencentDailyVolume(code, volume)
}

func scaleTencentDailyVolume(code string, volume float64) *float64 {
	if volume < 0 {
		return nil
	}
	switch {
	case strings.HasPrefix(code, "sh688"), strings.HasPrefix(code, "sh689"):
		// Tencent matches Sina's share count on both STAR Market prefixes.
		volume /= 100
	case strings.HasPrefix(code, "sh60"), strings.HasPrefix(code, "sz00"), strings.HasPrefix(code, "sz30"):
		// The ordinary A-share prefixes return lots.
	default:
		return nil
	}
	return &volume
}

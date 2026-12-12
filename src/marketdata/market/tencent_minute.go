package market

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
)

const tencentMinuteEndpoint = "https://ifzq.gtimg.cn/appstock/app/kline/mkline"

type TencentMinuteBar struct {
	Time                   string
	Open, Close, High, Low float64
	VolumeHands            *float64
}

func IsKLineMinutePeriod(period string) bool {
	switch period {
	case "1", "5", "15", "30", "60":
		return true
	}
	return false
}

// HasKLineMinuteIdentity accepts gaps but requires evidence of the requested interval.
// A daily series with a closing timestamp on each row does not qualify as minute bars.
func HasKLineMinuteIdentity(stamps []string, period string) bool {
	return hasKLineMinuteIdentity(stamps, period, false)
}

func hasKLineMinuteIdentity(stamps []string, period string, nativePeriod bool) bool {
	minutes, err := strconv.Atoi(period)
	if err != nil || !IsKLineMinutePeriod(period) {
		return false
	}
	step := time.Duration(minutes) * time.Minute
	var previous time.Time
	matched := false
	for _, raw := range stamps {
		stamp, ok := contract.NormalizeAsOf(raw, "", "")
		if !ok {
			return false
		}
		current, err := time.Parse("2006-01-02 15:04:05", stamp)
		if err != nil || current.Second() != 0 || !current.After(previous) {
			return false
		}
		if previous.Year() == current.Year() && previous.YearDay() == current.YearDay() && !crossesMinuteLunch(previous, current) {
			delta := current.Sub(previous)
			if delta%step != 0 {
				return false
			}
			matched = matched || delta == step
		}
		previous = current
	}
	return len(stamps) == 0 || nativePeriod && len(stamps) == 1 || matched
}

func crossesMinuteLunch(previous, current time.Time) bool {
	previousClock := previous.Hour()*60 + previous.Minute()
	currentClock := current.Hour()*60 + current.Minute()
	return previousClock <= minuteMorningClose && currentClock >= minuteAfternoonOpen
}

// TencentMinuteRaw only reads the requested native, unadjusted minute series.
func TencentMinuteRaw(ctx context.Context, code, period string, limit int) ([]TencentMinuteBar, error) {
	if normalized, ok := contract.NormalizeCode(code); !ok || normalized != code || !(strings.HasPrefix(code, "sh") || strings.HasPrefix(code, "sz")) {
		return nil, fmt.Errorf("腾讯分钟线仅支持沪深证券")
	}
	if !IsKLineMinutePeriod(period) {
		return nil, fmt.Errorf("腾讯分钟线不支持周期 %s", period)
	}
	if limit <= 0 || limit > 320 {
		limit = 320
	}
	series := "m" + period
	query := url.Values{"param": {fmt.Sprintf("%s,%s,,%d", code, series, limit)}}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	raw, err := marketJSONGet(ctx, tencentMinuteEndpoint+"?"+query.Encode(), "https://gu.qq.com")
	if err != nil {
		return nil, err
	}
	return parseTencentMinuteRaw(raw, code, series)
}

func parseTencentMinuteRaw(raw []byte, code, series string) ([]TencentMinuteBar, error) {
	var packet struct {
		Code *int
		Data map[string]map[string]json.RawMessage
	}
	if err := json.Unmarshal(raw, &packet); err != nil {
		return nil, fmt.Errorf("腾讯分钟线格式异常: %w", err)
	}
	var rows [][]any
	if field := packet.Data[code][series]; packet.Code == nil || *packet.Code != 0 || len(field) == 0 || json.Unmarshal(field, &rows) != nil || rows == nil {
		return nil, fmt.Errorf("腾讯未返回 %s 的 %s 分钟线列表", code, series)
	}
	bars := make([]TencentMinuteBar, 0, len(rows))
	stamps := make([]string, 0, len(rows))
	for _, row := range rows {
		if len(row) < 6 {
			return nil, fmt.Errorf("腾讯分钟线字段不足")
		}
		rawStamp, _ := row[0].(string)
		stamp, err := time.Parse("200601021504", rawStamp)
		if err != nil {
			return nil, fmt.Errorf("腾讯分钟线时刻无效: %s", row[0])
		}
		open, o := contract.Num(row[1])
		close, c := contract.Num(row[2])
		high, h := contract.Num(row[3])
		low, l := contract.Num(row[4])
		if !o || !c || !h || !l || open <= 0 || close <= 0 || high <= 0 || low <= 0 {
			return nil, fmt.Errorf("腾讯分钟线价格无效: %s", row[0])
		}
		rawVolume, _ := row[5].(string)
		bars = append(bars, TencentMinuteBar{
			Time: stamp.Format("2006-01-02 15:04"), Open: open, Close: close, High: high, Low: low,
			VolumeHands: tencentDailyVolumeHands(code, rawVolume),
		})
		stamps = append(stamps, bars[len(bars)-1].Time)
	}
	if !hasKLineMinuteIdentity(stamps, strings.TrimPrefix(series, "m"), true) {
		return nil, fmt.Errorf("腾讯分钟线时刻不符合 %s 的周期", series)
	}
	return bars, nil
}

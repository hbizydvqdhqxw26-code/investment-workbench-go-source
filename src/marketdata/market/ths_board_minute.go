package market

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"math"
	"strconv"
	"strings"
	"time"
)

const (
	thsBoardMinuteHost   = "d.10jqka.com.cn"
	thsBoardMinutePath   = "/v6/time/bk_"
	thsBoardMinuteSuffix = "/last.js"
	thsBoardMinuteSource = "minute.ths-board"
)

// ParseTHSBoardCode validates a native 同花顺 industry or concept index code.
// FetchTHSBoardMinutes returns the date in the provider's latest packet.
// The online endpoint reports prices and previous close for its own board ID.
func FetchTHSBoardMinutes(ctx context.Context, rawCode string, _ int) (MinuteSeries, error) {
	code, ok := contract.ParseTHSBoardCode(rawCode)
	if !ok {
		return MinuteSeries{}, fmt.Errorf("无法识别同花顺板块代码 %s", rawCode)
	}
	digits := strings.TrimSuffix(code, ".TI")
	key := "bk_" + digits
	endpoint := "https://" + thsBoardMinuteHost + thsBoardMinutePath + digits + thsBoardMinuteSuffix
	body, err := recordedFetch(ctx, thsBoardMinuteSource, code, func(ctx context.Context) ([]byte, error) {
		return SourceJSONGet(ctx, endpoint, "https://stockpage.10jqka.com.cn/"+digits+"/")
	})
	if err != nil {
		return MinuteSeries{}, err
	}
	return parseTHSBoardMinutes(body, code, key)
}

func unwrapTHSBoardJSONP(body []byte, key string) []byte {
	payload, ok := bytes.CutPrefix(bytes.TrimSpace(body), []byte("quotebridge_v6_time_"+key+"_last("))
	if !ok {
		return body
	}
	payload = bytes.TrimSpace(bytes.TrimSuffix(payload, []byte(";")))
	payload, ok = bytes.CutSuffix(payload, []byte(")"))
	if !ok {
		return body
	}
	return bytes.TrimSpace(payload)
}

func parseTHSBoardMinutes(body []byte, code, key string) (MinuteSeries, error) {
	var data map[string]struct {
		Date     json.Number `json:"date"`
		PreClose json.Number `json:"pre"`
		Points   string      `json:"data"`
	}
	if err := json.Unmarshal(unwrapTHSBoardJSONP(body, key), &data); err != nil {
		return MinuteSeries{}, fmt.Errorf("同花顺板块 %s 分时响应无效: %w", code, err)
	}
	board, ok := data[key]
	if !ok {
		return MinuteSeries{}, fmt.Errorf("同花顺分时未返回板块 %s", code)
	}
	day, err := time.Parse("20060102", board.Date.String())
	if err != nil {
		return MinuteSeries{}, fmt.Errorf("同花顺板块 %s 分时交易日无效", code)
	}
	preClose, err := board.PreClose.Float64()
	if err != nil || !(preClose > 0) || math.IsInf(preClose, 0) {
		return MinuteSeries{}, fmt.Errorf("同花顺板块 %s 昨收无效", code)
	}
	out := MinuteSeries{Code: code, PreClose: preClose}
	date := day.Format(time.DateOnly)
	lastMinute := -1
	for _, point := range strings.Split(strings.TrimSuffix(board.Points, ";"), ";") {
		fields := strings.Split(point, ",")
		if len(fields) != 5 || len(fields[0]) != 4 {
			return MinuteSeries{}, fmt.Errorf("同花顺板块 %s 分时行无效", code)
		}
		pointTime, clockErr := time.Parse("1504", fields[0])
		minute := pointTime.Hour()*60 + pointTime.Minute()
		price, err := strconv.ParseFloat(fields[1], 64)
		if clockErr != nil || minute <= lastMinute || !isRegularTradingMinute(minute) && minute != minuteAfternoonOpen ||
			err != nil || !(price > 0) || math.IsInf(price, 0) {
			return MinuteSeries{}, fmt.Errorf("同花顺板块 %s 分时点 %s 无效", code, fields[0])
		}
		amount, amountErr := strconv.ParseFloat(fields[2], 64)
		avg, avgErr := strconv.ParseFloat(fields[3], 64)
		volume, volumeErr := strconv.ParseFloat(fields[4], 64)
		if amountErr != nil || avgErr != nil || volumeErr != nil || math.IsNaN(amount) || math.IsInf(amount, 0) || math.IsNaN(avg) || math.IsInf(avg, 0) || math.IsNaN(volume) || math.IsInf(volume, 0) || amount < 0 || avg < 0 || volume < 0 {
			return MinuteSeries{}, fmt.Errorf("invalid THS amount/average/volume")
		}
		volume /= 100
		lastMinute = minute
		out.Rows = append(out.Rows, MinuteRow{Date: date, Time: pointTime.Format("15:04"), Price: price, Amount: &amount, Volume: &volume})
	}
	return out, nil
}

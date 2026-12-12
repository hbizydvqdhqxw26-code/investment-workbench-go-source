package market

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/bensema/gotdx"
	"github.com/bensema/gotdx/proto"
	"github.com/bensema/gotdx/types"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market/tdx"
)

// HistoryMinuteTimes returns the exchange clock labels for a regular full day.
// The opening auction is a separate point only when the source timestamps it separately.
func HistoryMinuteTimes(openingPoint bool) []string {
	session := TradingSessionBounds()
	times := make([]string, 0, session.MorningClose-session.Open+session.Close-session.AfternoonOpen+1)
	start := session.Open + 1
	if openingPoint {
		start = session.Open
	}
	for minute := start; minute <= session.Close; minute++ {
		if minute > session.MorningClose && minute <= session.AfternoonOpen {
			continue
		}
		times = append(times, fmt.Sprintf("%02d:%02d:00", minute/60, minute%60))
	}
	return times
}

// FetchTDXHistoryMinuteBatch 用一条主行情长连接依次取多只证券某日的历史分时，返回 {代码: 解码后的原生回复} 的 JSON。
// 2026-12-08 Windows 实测：单连接每只约 13 ms、连续 1,000 只不断开不限流，所以批量必须复用连接、不每只重连。
// 某只出错先换新连接重试一次；新连接上仍出错，记为空回复（特征里算这只缺失）并换连接继续，不连坐同批其余股票。
// 实测 sz002731 2026-11-12 通达信回 2 字节空包，gotdx 报 invalid history minute response length: 2，
// 原先整批 100 只因此丢弃，覆盖率落到 98% 以下后每轮重取、永远补不齐。连不上（建连失败）才整批报错。
func FetchTDXHistoryMinuteBatch(ctx context.Context, codes []string, day string) ([]byte, error) {
	date, err := strconv.ParseUint(strings.ReplaceAll(day, "-", ""), 10, 32)
	if err != nil {
		return nil, err
	}
	type target struct {
		code   string
		market uint8
		digits string
	}
	targets := make([]target, len(codes))
	for i, code := range codes {
		if len(code) != 8 {
			return nil, fmt.Errorf("通达信证券代码无效：%s", code)
		}
		exchange, digits, err := types.DetectMarket(code[2:] + "." + strings.ToUpper(code[:2]))
		if err != nil {
			return nil, err
		}
		targets[i] = target{code, exchange.Uint8(), digits}
	}
	var client *gotdx.Client
	connect := func() error {
		if client != nil {
			client.Disconnect()
		}
		client = tdx.NewMainClient()
		if _, err := client.Connect(); err != nil {
			return fmt.Errorf("通达信主行情连接：%w", err)
		}
		return nil
	}
	defer func() {
		if client != nil {
			client.Disconnect()
		}
	}()
	if err := connect(); err != nil {
		return nil, err
	}
	out := make(map[string]*proto.GetHistoryMinuteTimeDataReply, len(codes))
	for _, t := range targets {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		reply, err := client.GetHistoryMinuteTimeData(uint32(date), t.market, t.digits)
		if err != nil {
			if err := connect(); err != nil {
				return nil, err
			}
			reply, err = client.GetHistoryMinuteTimeData(uint32(date), t.market, t.digits)
		}
		if err != nil {
			reply = &proto.GetHistoryMinuteTimeDataReply{}
			if err := connect(); err != nil {
				return nil, err
			}
		}
		out[t.code] = reply
	}
	return json.Marshal(out)
}

// FetchTDXHistoryMinutes reads a decoded native reply. The SDK does not return timestamps or a date.
func FetchTDXHistoryMinutes(ctx context.Context, code, day string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(code) != 8 {
		return nil, fmt.Errorf("通达信证券代码无效：%s", code)
	}
	exchange, digits, err := types.DetectMarket(code[2:] + "." + strings.ToUpper(code[:2]))
	if err != nil {
		return nil, err
	}
	date, err := strconv.ParseUint(strings.ReplaceAll(day, "-", ""), 10, 32)
	if err != nil {
		return nil, err
	}
	client := tdx.NewMainClient()
	defer client.Disconnect()
	if _, err := client.Connect(); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	reply, err := client.GetHistoryMinuteTimeData(uint32(date), exchange.Uint8(), digits)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return json.Marshal(reply)
}

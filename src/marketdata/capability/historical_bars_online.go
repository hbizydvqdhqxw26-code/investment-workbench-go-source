package capability

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

type historicalDailySource func(context.Context, string, time.Time, time.Time) ([]market.TencentDailyBar, error)

func fillHistoricalBarsOnline(ctx context.Context, packet *Packet, in HistoricalBarsInput, start, end time.Time, fetch historicalDailySource) error {
	if packet.Status == "ok" || packet.Status == "empty" {
		return nil
	}
	if packet.Errors == nil {
		packet.Errors = make(map[string]string)
	}
	issue := func(note string) {
		packet.Errors["online_fill"] = note
		if packet.Data != nil {
			packet.Data.Gaps = append(packet.Data.Gaps, note)
		}
	}
	if in.Period != "1d" {
		issue("腾讯在线补缺仅支持不复权日线；五分钟线沿用本地读数")
		return nil
	}
	closeClock := fmt.Sprintf("%02d:%02d:00", market.MinuteAfternoonClose/60, market.MinuteAfternoonClose%60)
	if in.Time < closeClock {
		end = end.AddDate(0, 0, -1)
	}
	shanghaiNow := resolve.SystemClock().Now().In(market.TradingLocation)
	lastCompleted, _ := time.Parse(time.DateOnly, shanghaiNow.Format(time.DateOnly))
	if shanghaiNow.Format(time.TimeOnly) < closeClock {
		lastCompleted = lastCompleted.AddDate(0, 0, -1)
	}
	if lastCompleted.Before(end) {
		end = lastCompleted
	}
	if end.Before(start) {
		issue("本页没有已结束的日线时段可在线补取")
		return nil
	}
	online, err := fetch(ctx, in.Code, start, end)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		issue("腾讯日线补取失败或不支持：" + err.Error())
		return nil
	}
	if len(online) == 0 {
		issue("腾讯返回空日线区间，不能据此判断没有交易")
		return nil
	}
	return mergeHistoricalBarsOnline(packet, in, start, end, online, resolve.SystemClock().Now().In(market.TradingLocation), closeClock, issue)
}

type historicalDailyState struct {
	Code       string           `json:"code"`
	Period     string           `json:"period"`
	Adjustment string           `json:"adjustment"`
	Rows       []map[string]any `json:"rows"`
}

func mergeHistoricalBarsOnline(packet *Packet, in HistoricalBarsInput, start, end time.Time, online []market.TencentDailyBar, fetchedAt time.Time, closeClock string, issue func(string)) error {
	state := historicalDailyState{Code: in.Code, Period: "1d", Adjustment: "none"}
	evidence := make(map[string]any)
	if packet.Data != nil {
		raw, err := json.Marshal(packet.Data.CurrentState)
		if err != nil {
			return err
		}
		if err := json.Unmarshal(raw, &state); err != nil {
			return err
		}
		if state.Code != in.Code || state.Period != "1d" || state.Adjustment != "none" ||
			packet.Units["volume"] != "手" || packet.Units["amount"] != "元" {
			return fmt.Errorf("本地历史日线口径无法与腾讯补档相容")
		}
		if local, ok := packet.Data.Evidence.(map[string]any); ok {
			evidence = local
		}
	}
	localCount := len(state.Rows)
	dates := make(map[string]bool, localCount)
	for _, row := range state.Rows {
		day, ok := row["date"].(string)
		if !ok {
			return fmt.Errorf("本地历史日线日期无效")
		}
		dates[day] = true
	}
	first, last := start.Format(time.DateOnly), end.Format(time.DateOnly)
	fetched := fetchedAt.Format(contract.AsOfDateTimeLayout)
	var added []string
	for _, bar := range online {
		if bar.Date < first || bar.Date > last || dates[bar.Date] {
			continue
		}
		dates[bar.Date] = true
		added = append(added, bar.Date)
		state.Rows = append(state.Rows, map[string]any{
			"date": bar.Date, "time": closeClock[:5], "open": bar.Open, "high": bar.High, "low": bar.Low,
			"close": bar.Close, "volume": bar.Volume, "amount": nil, "provider": "tencent", "fetched_at": fetched,
			"quality": "online_unfrozen",
		})
	}
	if len(added) == 0 {
		issue("腾讯未补到新的日期，本地覆盖缺口仍未确认")
		return nil
	}
	sort.Strings(added)
	sort.Slice(state.Rows, func(i, j int) bool { return state.Rows[i]["date"].(string) < state.Rows[j]["date"].(string) })
	evidence["online_fill"] = map[string]any{
		"provider": "tencent", "adjustment": "none", "fetched_at": fetched,
		"start_date": first, "end_date": last, "added_dates": added, "local_rows": localCount,
	}
	if packet.Data == nil {
		packet.Data = &Result{}
	}
	packet.Data.CurrentState, packet.Data.Evidence = state, evidence
	issue("在线行未冻结；原本地缺口描述保留，补到部分日期不代表覆盖完整")
	packet.Layer, packet.Status = "live", "partial"
	packet.Provider = text("tencent")
	if localCount > 0 {
		packet.Provider = text("tickflow+tencent")
	}
	packet.Note = text("上海日期，不复权。优先保留冻结 TickFlow 记录；新增日期用腾讯在线日线并单独标注来源、采集时点，成交额未知。")
	packet.Units = map[string]string{"open": "元", "high": "元", "low": "元", "close": "元", "volume": "手", "amount": "元"}
	newAsOf := added[len(added)-1] + " " + closeClock
	if packet.AsOf == nil || newAsOf > *packet.AsOf {
		packet.AsOf = text(newAsOf)
	}
	if packet.FetchedAt == nil || fetched > *packet.FetchedAt {
		packet.FetchedAt = text(fetched)
	}
	return nil
}

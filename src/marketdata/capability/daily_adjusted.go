package capability

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/kline"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

func adjustedDailyBars(ctx context.Context, p Packet, code string, kind contract.CodeKind, in DailyBarsInput,
	first, last string, dates []string) (Packet, error) {
	if first > last {
		p.Status = contract.StatusEmpty
		return p, nil
	}
	env := kline.Daily(ctx, kline.DailyRequest{Code: code, Through: last, Count: in.Limit, Adjust: in.Adjust})
	if err := ctx.Err(); err != nil {
		return Packet{}, err
	}
	p.Status = env.Status
	p.Note = text(env.Basis)
	p.Units["turnover"] = "%"
	for _, issue := range env.Issues {
		if issue.Detail != "" {
			if p.Errors[issue.Code] != "" {
				p.Errors[issue.Code] += "；"
			}
			p.Errors[issue.Code] += issue.Detail
		}
	}
	var rows []map[string]any
	seen := make(map[string]bool, len(dates))
	for _, bar := range env.Value.Bars {
		if bar.Day < first || bar.Day > last {
			continue
		}
		volume := dailyBarNumber(bar.Volume)
		if volume != nil && bar.VolumeUnit == "shares" {
			*volume /= 100
		}
		if bar.VolumeUnit != "hands" && bar.VolumeUnit != "shares" {
			volume = nil
		}
		rows = append(rows, map[string]any{
			"date": bar.Day, "open": positiveDailyNumberFromText(bar.Open), "high": positiveDailyNumberFromText(bar.High),
			"low": positiveDailyNumberFromText(bar.Low), "close": positiveDailyNumberFromText(bar.Close),
			"raw_open": positiveDailyNumberFromText(bar.RawOpen), "raw_high": positiveDailyNumberFromText(bar.RawHigh),
			"raw_low": positiveDailyNumberFromText(bar.RawLow), "raw_close": positiveDailyNumberFromText(bar.RawClose),
			"volume": volume, "amount": dailyBarNumber(bar.Amount), "turnover": dailyBarNumber(bar.TurnoverRate),
			"provider": bar.Source,
		})
		seen[bar.Day] = bar.Close != ""
		p.AsOf = text(bar.Day)
	}
	if len(rows) == 0 {
		if p.Status != contract.StatusEmpty {
			p.Status = contract.StatusUnavailable
			p.Errors["daily_bars"] = "请求区间未返回已收盘日线"
		}
		return p, nil
	}
	if env.Layer == resolve.LayerLive {
		p.Layer = resolve.LayerLive
	}
	if env.FetchedAt != "" {
		p.FetchedAt = text(env.FetchedAt)
	}
	if env.Provider != "" {
		p.Provider = text(env.Provider)
	}
	missing := []string{}
	for _, day := range dates {
		if day <= last && !seen[day] {
			missing = append(missing, day)
		}
	}
	slices.Sort(missing)
	if len(missing) > 0 || p.Errors["calendar"] != "" {
		p.Status = contract.StatusPartial
		if len(missing) > 0 {
			p.Errors["missing_dates"] = fmt.Sprintf("%d 个交易日缺复权 OHLC，详见 missing_dates", len(missing))
		}
	}
	gaps := make([]string, 0, len(p.Errors))
	for _, code := range slices.Sorted(maps.Keys(p.Errors)) {
		gaps = append(gaps, p.Errors[code])
	}
	p.Data = &Result{CurrentState: map[string]any{"code": code, "kind": kind, "adjustment": env.Value.Adjustment,
		"rows": rows, "missing_dates": missing}, Gaps: gaps}
	return p, nil
}

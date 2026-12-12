package capability

import (
	"context"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/kline"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/minute"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

func historicalIntraday(ctx context.Context, in HistoricalBarsInput, params map[string]any, window *queryWindow) ([]byte, error) {
	p := Packet{Projection: "historical_bars", Params: params, Errors: map[string]string{}}
	if in.Period == "minute" {
		p.Provider = text(minute.SourceTDXHistory)
		p.Units = map[string]string{"price": "元或指数点", "vendor_avg": "元或指数点", "volume": "手"}
		env := minute.History(ctx, in.Code, in.EndDate)
		state := map[string]any{"price_kind": "minute_sample", "avg_kind": "vendor_avg", "time_basis": "seq_mapped"}
		return intradayPacket(ctx, p, in, window, state, env, []string{"time", "seq", "price", "vendor_avg", "volume"},
			func(row minute.TDXHistoryPoint) []any {
				return []any{row.Time, row.Seq, row.Price, row.VendorAvg, row.Volume}
			})
	}
	p.Provider = text(kline.SourceMinuteBars)
	p.Units = map[string]string{"price": "元或指数点", "cum_vwap": "元或指数点", "volume": "手", "amount": "元"}
	env := kline.History1m(ctx, in.Code, in.EndDate)
	state := map[string]any{"price_kind": "native_1m_ohlcv", "avg_kind": "cum_vwap", "adjust": "none", "time_basis": "provider_timestamp"}
	return intradayPacket(ctx, p, in, window, state, env, []string{"time", "open", "high", "low", "close", "volume", "amount", "cum_vwap"},
		func(row kline.MinuteBar) []any {
			return []any{row.Time, row.Open, row.High, row.Low, row.Close, row.Volume, row.Amount, row.CumVWAP}
		})
}

// Both native series use compact rows with explicit column names so a full day fits in one C06 packet.
func intradayPacket[T any](ctx context.Context, p Packet, in HistoricalBarsInput, window *queryWindow, state map[string]any,
	env resolve.Envelope[minute.HistorySeries[T]], columns []string, encode func(T) []any,
) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	p.Status, p.Layer, p.Issues, p.Tried = env.Status, env.Layer, env.Issues, env.Tried
	if p.Layer == "" {
		p.Layer = resolve.LayerLive
		if resolve.Offline(ctx) {
			p.Layer = resolve.LayerFrozen
		}
	}
	p.Note = text(env.Basis)
	p.FetchedAt = normalizedTime(env.FetchedAt, in.EndDate)
	window.MissingDates = []string{}
	if p.Status == contract.StatusUnavailable {
		detail := resolve.IssueText(env.Issues)
		for _, attempt := range env.Tried {
			if attempt.Detail != "" {
				detail = attempt.Detail
				break
			}
		}
		p.Errors = map[string]string{"source": detail}
		window.MissingDates = []string{in.EndDate}
		return p.JSON()
	}
	rows := make([][]any, 0, len(env.Value.Rows))
	if env.HasValue() {
		for _, native := range env.Value.Rows {
			row := encode(native)
			at := row[0].(string)
			if at > in.Time {
				break
			}
			rows = append(rows, row)
			p.AsOf = normalizedTime(at, in.EndDate)
		}
	}
	var gaps []string
	if gap := resolve.IssueText(env.Issues); gap != "" {
		gaps = append(gaps, gap)
	}
	if len(rows) == 0 && p.Status == contract.StatusOK {
		p.Status = contract.StatusEmpty
	}
	if len(rows) > 0 {
		window.observe(in.EndDate)
	}
	state["date"], state["columns"], state["rows"] = in.EndDate, columns, rows
	if gaps == nil {
		gaps = []string{}
	}
	p.Data = &Result{CurrentState: state, Gaps: gaps}
	window.Rows = len(rows)
	window.Complete = (p.Status == contract.StatusOK || p.Status == contract.StatusEmpty) && window.coversRequest()
	if err := BoundPacketRows(&p, "rows", DefaultPacketMaxBytes, "可缩短截止时点"); err != nil {
		return nil, err
	}
	if p.Truncated != nil && *p.Truncated {
		window.Rows, window.Complete = *p.ReturnedRows, false
		p.AsOf = nil
		if window.Rows > 0 {
			p.AsOf = normalizedTime(rows[window.Rows-1][0].(string), in.EndDate)
		}
	}
	return p.JSON()
}

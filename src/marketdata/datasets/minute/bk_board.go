package minute

import (
	"context"
	"fmt"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

const SourceBKBoard = "eastmoney-bk-minute"

type bkBoardProvider struct{ provider }

func newBKBoardProvider(clock resolve.Clock) resolve.Provider[market.MinuteSeries] {
	return bkBoardProvider{provider{name: SourceBKBoard, prio: 1, clock: clock, fetch: market.FetchBKBoardMinutes}}
}

func (p bkBoardProvider) Supports(req resolve.Request) (resolve.Capability, bool) {
	_, board := contract.NormalizeBoardCode(req.Key.Subject)
	return resolve.Capability{Priority: p.prio, Timeout: providerTimeout, OfflineCache: true},
		board && (req.Key.Date == SessionDay(p.clock) || req.Settlement == resolve.Settled)
}

func (p bkBoardProvider) Fetch(ctx context.Context, req resolve.Request) (market.MinuteSeries, resolve.Meta, error) {
	if req.Key.Date != SessionDay(p.clock) {
		ctx = resolve.WithOffline(ctx)
	}
	return p.provider.Fetch(ctx, req)
}

// BoardTrend 通过统一 minute.day 解析器读取东财 BK 板块当日分时，供板块上下文看板与分时面板共用。
func BoardTrend(ctx context.Context, code string) (market.BoardTrend, error) {
	norm, ok := contract.NormalizeBoardCode(code)
	if !ok {
		return market.BoardTrend{}, fmt.Errorf("板块代码无效")
	}
	env := Get(ctx, norm, "")
	usable, _, err := minuteUsable(env)
	if !usable {
		if err != nil {
			return market.BoardTrend{}, err
		}
		return market.BoardTrend{}, minuteError(env)
	}
	day := env.Value.LatestDay()
	dayRows := env.Value.DayRows(day)
	if len(dayRows) == 0 {
		return market.BoardTrend{}, fmt.Errorf("板块分时未取到")
	}
	points := make([]market.MinutePoint, 0, len(dayRows))
	for _, r := range dayRows {
		p := r.Price
		points = append(points, market.MinutePoint{Time: r.Time, Price: &p})
	}
	return market.BoardTrend{
		Date:     day,
		PreClose: env.Value.PreClose,
		Points:   points,
	}, nil
}

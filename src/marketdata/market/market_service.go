package market

import (
	"context"
	"time"

	_ "modernc.org/sqlite"
)

type Service struct {
	collection marketCollectionState
	// quotes 读一份全市场行情（datasets/quotes；market 不能引用数据集，由调用方传入）。
	quotes func(context.Context) (MarketQuotes, QuotesState)
}

// RunCollection updates the shared snapshot without requiring a page request.
func (s *Service) RunCollection(ctx context.Context) {
	wait := func(ctx context.Context, delay time.Duration) error {
		if delay < 0 {
			delay = 0
		}
		timer := time.NewTimer(delay)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
			return nil
		}
	}
	s.runCollection(ctx, time.Now, wait, s.collectMarketAt)
}

// NormalizeBoardCode validates the Eastmoney board identifier used by both local and remote queries.

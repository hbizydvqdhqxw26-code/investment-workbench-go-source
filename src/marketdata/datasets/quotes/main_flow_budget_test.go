package quotes

import (
	"context"
	"errors"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
	"testing"
	"time"
)

func TestMainFlowBudgetAndCancellation(t *testing.T) {
	clock := testkit.ResolveClock(testkit.At("2026-11-27 16:00"), testkit.Calendar{})
	entered := make(chan time.Duration, 1)
	release := make(chan struct{})
	stopped := make(chan struct{})
	t.Cleanup(func() {
		close(release)
		<-stopped
	})
	r := NewResolver(clock, resolve.NewMemStore(), func(context.Context) ([]market.UniverseSecurity, string, error) {
		return []market.UniverseSecurity{{Market: "sh", Code: "600001"}}, "", nil
	}, func(ctx context.Context, _ []market.UniverseSecurity, source string) (market.MarketQuotes, error) {
		defer close(stopped)
		if source != market.QuotesSourceEastmoney {
			t.Errorf("unexpected source %s", source)
		}
		deadline, ok := ctx.Deadline()
		if !ok {
			t.Error("provider has no budget")
		}
		entered <- time.Until(deadline)
		select {
		case <-ctx.Done():
			return market.MarketQuotes{}, ctx.Err()
		case <-release:
			return market.MarketQuotes{}, context.Canceled
		}
	})
	r.Breaker = resolve.NewBreaker()
	t.Cleanup(Use(r))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan struct{})
	go func() { MainFlow(ctx); close(done) }()
	select {
	case budget := <-entered:
		if budget <= 18*time.Second {
			t.Errorf("provider budget %s expires before the 18s upstream path", budget)
		}
	case <-time.After(time.Second):
		t.Fatal("MainFlow did not start")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("MainFlow deadlocked on cancellation")
	}
	if !errors.Is(ctx.Err(), context.Canceled) {
		t.Fatal(ctx.Err())
	}
}

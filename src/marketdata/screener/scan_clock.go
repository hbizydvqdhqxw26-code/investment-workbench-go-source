package screener

import (
	"context"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

type scanClockKey struct{}

// WithScanClock supplies a clock to public desktop and capability scans.
func WithScanClock(ctx context.Context, clock resolve.Clock) context.Context {
	return context.WithValue(ctx, scanClockKey{}, clock)
}

func ScanClock(ctx context.Context) resolve.Clock {
	if clock, ok := ctx.Value(scanClockKey{}).(resolve.Clock); ok {
		return clock.ForContext(ctx)
	}
	return resolve.OfflineSystemClock()
}

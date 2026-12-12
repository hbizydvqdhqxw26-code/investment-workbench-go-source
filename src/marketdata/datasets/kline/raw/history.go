package raw

import (
	"context"
	"slices"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

type HistoryRequest struct {
	Code, Through string
	OnlySource    string
	Count         int
	FromListing   bool
	Repair        bool
}

const maxHistoryPages = 4 // Covers the full A-share trading era at MaxCount per page.

// History reads adjacent pages from one source. It never resets an adjustment
// basis at a page boundary or silently joins prices from different sources.
func History(ctx context.Context, q HistoryRequest) (resolve.Envelope[Series], bool) {
	count := min(q.Count, MaxCount)
	if q.FromListing {
		count = MaxCount
	}
	out := closedUnadjusted(ctx, q.Code, q.Through, count, q.OnlySource, q.Repair)
	if !out.HasValue() || len(out.Value.Bars) == 0 {
		return out, out.Value.HistoryExhausted
	}
	pages := [][]Bar{out.Value.Bars}
	total := len(out.Value.Bars)
	atListing := out.Value.HistoryExhausted
	if !q.FromListing && q.Count <= MaxCount {
		return out, atListing
	}
	for len(pages) < maxHistoryPages && !atListing && (q.FromListing || total < q.Count) {
		first := pages[len(pages)-1][0].Day
		day, err := time.Parse(time.DateOnly, first)
		if err != nil || ctx.Err() != nil {
			break
		}
		if !q.FromListing {
			count = min(q.Count-total, MaxCount)
		}
		prior := closedUnadjusted(ctx, q.Code, day.AddDate(0, 0, -1).Format(time.DateOnly), count, out.Value.Source, q.Repair)
		out.Tried = append(out.Tried, prior.Tried...)
		rows := prior.Value.Bars
		atListing = prior.Value.HistoryExhausted
		if prior.Status == contract.StatusEmpty || !prior.HasValue() || len(rows) == 0 || rows[len(rows)-1].Day >= first {
			break
		}
		pages = append(pages, rows)
		total += len(rows)
	}
	slices.Reverse(pages)
	if len(pages) > 1 {
		out.Value.Bars = slices.Concat(pages...)
	}
	out.Value.HistoryExhausted = atListing
	return out, atListing
}

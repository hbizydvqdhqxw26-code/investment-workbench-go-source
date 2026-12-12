package quotes

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"

	"golang.org/x/sync/errgroup"
)

type fuyaoProvider struct {
	clock   resolve.Clock
	names   func(context.Context) ([]market.UniverseSecurity, string, error)
	fetch   func(context.Context) (market.MarketQuotes, error)
	indices func(context.Context) ([]market.MarketIndexQuote, error)
	shares  func(context.Context, string) (map[string]market.ShareCapital, error)
}

func (fuyaoProvider) Name() string { return SourceFuyao }

func (fuyaoProvider) Supports(req resolve.Request) (resolve.Capability, bool) {
	return resolve.Capability{Priority: 4, Timeout: 15 * time.Second},
		req.Key.Subject == "" && req.Age <= 1 && strings.TrimSpace(market.ProviderAPIKey(market.ProviderKeyFuyao)) != ""
}

func (p fuyaoProvider) Fetch(ctx context.Context, req resolve.Request) (market.MarketQuotes, resolve.Meta, error) {
	if resolve.Offline(ctx) {
		return market.MarketQuotes{}, resolve.Meta{}, resolve.ErrNotCached
	}
	var q market.MarketQuotes
	var indices []market.MarketIndexQuote
	var indexErr error
	work, fetchCtx := errgroup.WithContext(ctx)
	work.Go(func() error {
		var err error
		q, err = p.fetch(fetchCtx)
		return err
	})
	if p.indices != nil {
		work.Go(func() error {
			indices, indexErr = p.indices(fetchCtx)
			// 指数失败只影响顶栏完整性，不取消仍可用的个股快照。
			return nil
		})
	}
	if err := work.Wait(); err != nil {
		return q, resolve.Meta{}, err
	}
	if p.indices != nil {
		q.Indices, q.IndexError = indices, ""
		if indexErr != nil {
			q.IndexError = "指数行情不齐：" + indexErr.Error()
		}
	}
	if p.names != nil {
		list, note, nameErr := p.names(ctx)
		if nameErr != nil || len(list) == 0 {
			q.UniverseUnverified = true
			addQuoteWarning(&q, "证券名单不可用，扶摇快照无法核对全市场覆盖率")
		} else if v := market.ValidateUniverse(list); !v.Complete {
			if note == "" {
				note = v.Note
			}
			q.UniverseUnverified = true
			q.UniverseNote = note
			addQuoteWarning(&q, note)
		} else {
			reconcileFuyaoAgainstUniverse(&q, list, note)
		}
	}
	day := market.SnapshotTradeDate(q.AsOf)
	if day == "" {
		day = req.Key.Date
	}
	p.enrich(ctx, day, &q)
	return q, resolve.Meta{Provider: SourceFuyao, AsOf: q.AsOf, FetchedAt: p.clock.Now().In(p.clock.Location).Format(time.DateTime)}, nil
}

func (p fuyaoProvider) enrich(ctx context.Context, day string, q *market.MarketQuotes) {
	var caps map[string]market.ShareCapital
	if p.shares != nil {
		if shares, err := p.shares(ctx, day); err == nil {
			caps = shares
		}
	}
	missingCapital := false
	for i := range q.Rows {
		r := &q.Rows[i]
		sc := caps[r.Code]
		if r.Turnover == nil && r.Volume != nil && sc.Float > 0 {
			// Snapshot volume is in hands, share capital is in shares, and turnover is a percentage.
			turnover := (*r.Volume * 100) / sc.Float * 100
			r.Turnover = &turnover
		}
		if r.Price == nil || *r.Price <= 0 {
			continue
		}
		if r.FloatMV == nil && sc.Float > 0 {
			floatMV := *r.Price * sc.Float
			r.FloatMV = &floatMV
		}
		if r.TotalMV == nil && sc.Total > 0 {
			totalMV := *r.Price * sc.Total
			r.TotalMV = &totalMV
		}
		if !r.Suspended && (r.Volume == nil || *r.Volume > 0) {
			missingCapital = missingCapital || r.Turnover == nil || r.FloatMV == nil || r.TotalMV == nil
		}
	}
	if !missingCapital {
		q.Warning = strings.TrimPrefix(strings.TrimPrefix(q.Warning, market.FuyaoSnapshotCapitalWarning), "；")
	}
}

func reconcileFuyaoAgainstUniverse(q *market.MarketQuotes, list []market.UniverseSecurity, note string) {
	expected := make(map[string]struct{}, len(list))
	for _, u := range list {
		if u.Ignore {
			continue
		}
		code := strings.ToLower(strings.TrimSpace(u.Market)) + strings.TrimSpace(u.Code)
		if norm, kind, ok := contract.ClassifyCode(code); ok && kind == contract.KindStock {
			expected[norm] = struct{}{}
		}
	}
	if len(expected) == 0 {
		q.UniverseUnverified = true
		return
	}
	filtered := make([]market.MarketSnapshotRow, 0, len(q.Rows))
	matched := 0
	seen := make(map[string]struct{}, len(q.Rows))
	for _, r := range q.Rows {
		norm, ok := contract.NormalizeCode(r.Code)
		if !ok {
			continue
		}
		if _, inUni := expected[norm]; !inUni {
			continue
		}
		filtered = append(filtered, r)
		if r.ChangePct == nil {
			continue
		}
		if _, dup := seen[norm]; dup {
			continue
		}
		seen[norm] = struct{}{}
		matched++
	}
	q.Rows = filtered
	q.Universe = len(expected)
	q.UniverseUnverified = false
	q.UniverseNote = note
	if matched < len(expected) {
		addQuoteWarning(q, fmt.Sprintf("扶摇快照覆盖 %d/%d 只", matched, len(expected)))
	}
}

func addQuoteWarning(q *market.MarketQuotes, msg string) {
	if q.Warning == "" {
		q.Warning = msg
	} else if !strings.Contains(q.Warning, msg) {
		q.Warning += "；" + msg
	}
}

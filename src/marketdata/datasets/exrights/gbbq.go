package exrights

import (
	"context"
	"fmt"
	"slices"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

type gbbqFetch func(context.Context, string, string) ([]sources.TDXExrights, error)

func readGBBQ(ctx context.Context, code, through string) ([]sources.TDXExrights, error) {
	archive, err := sources.LoadShareArchive(ctx)
	if err != nil {
		return nil, err
	}
	return archive.Exrights(code, through)
}

type gbbqProvider struct {
	read gbbqFetch
	get  market.JSONGetter
}

func (gbbqProvider) Name() string { return SourceGBBQ }

func (gbbqProvider) Supports(req resolve.Request) (resolve.Capability, bool) {
	_, kind, valid := contract.ClassifyCode(req.Key.Subject)
	return resolve.Capability{Priority: 1, Timeout: 2 * market.DefaultJSONAttemptTimeout},
		valid && kind == contract.KindStock
}

func (p gbbqProvider) Fetch(ctx context.Context, req resolve.Request) (Events, resolve.Meta, error) {
	code, through := req.Key.Subject, req.Key.Date
	rows, err := p.read(ctx, code, through)
	if err != nil {
		return Events{}, resolve.Meta{}, err
	}
	out := Events{Code: code, Through: through, RightsChecked: true, Events: make([]Event, 0, len(rows))}
	meta := resolve.Meta{Provider: SourceGBBQ, AsOf: through}
	for _, row := range rows {
		ev := Event{ExDate: row.Day, CashPerShare: row.CashPerTen / 10, BonusPerShare: row.BonusPerTen / 10,
			RightsPerShare: row.RightsPerTen / 10, RightsPrice: row.RightsPrice}
		ev.Unpriced = (ev.RightsPerShare > 0) != (ev.RightsPrice > 0) ||
			ev.CashPerShare == 0 && ev.BonusPerShare == 0 && ev.RightsPerShare == 0
		out.Events = append(out.Events, ev)
	}
	if !slices.ContainsFunc(out.Events, func(e Event) bool { return e.Unpriced }) {
		return out, meta, nil
	}
	rights, err := readAllotments(ctx, p.get, code, through)
	if err != nil {
		meta.Issues = append(meta.Issues, contract.Issue{Code: "exrights_rights_unchecked", Severity: contract.SeverityWarn,
			Detail: fmt.Sprintf("通达信缺配股条款，东财配股清单不可用：%v", err)})
	}
	for i := range out.Events {
		event := &out.Events[i]
		if !event.Unpriced {
			continue
		}
		for _, allotment := range rights {
			if allotment.exDate == event.ExDate {
				event.RightsPerShare, event.RightsPrice, event.Unpriced = allotment.perShare, allotment.issuePrice, false
				meta.Provider = SourceGBBQ + "+" + SourceEastmoney
				break
			}
		}
		out.RightsChecked = out.RightsChecked && !event.Unpriced
	}
	return out, meta, nil
}

package index

import (
	"context"
	"fmt"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

const (
	SourceTDX     = "tdx-daily-package"
	SourceTencent = "tencent-fqkline"
)

type tdxProvider struct {
	clock resolve.Clock
	fetch func(context.Context, string) ([]market.TDXDailyRow, error)
}

func (tdxProvider) Name() string { return SourceTDX }

func (p tdxProvider) Supports(req resolve.Request) (resolve.Capability, bool) {
	if req.Settlement != resolve.Settled || req.Key.Date < "2022-01-04" || !supportedSymbol(req.Key.Subject) {
		return resolve.Capability{}, false
	}
	now := p.clock.Now().In(p.clock.Location)
	today := now.Format(resolve.DateLayout)
	packageReady := req.Key.Date < today || (req.Key.Date == today && now.Hour()*60+now.Minute() >= market.TDXDailyReadyMinute)
	if !packageReady {
		return resolve.Capability{}, false
	}
	return resolve.Capability{Priority: 2, Timeout: 18 * time.Second, Pace: tdxPace}, true
}

func (p tdxProvider) Fetch(ctx context.Context, req resolve.Request) (IndexDay, resolve.Meta, error) {
	rows, err := p.fetch(ctx, req.Key.Date)
	if err != nil {
		return IndexDay{}, resolve.Meta{}, err
	}
	for _, bar := range rows {
		if bar.Market+bar.Code == req.Key.Subject {
			return IndexDay{
				Date: bar.Date, Symbol: req.Key.Subject, Open: bar.Open, High: bar.High, Low: bar.Low,
				Close: bar.Close, PrevClose: bar.PrevClose, AmountYuan: bar.AmountYuan,
			}, resolve.Meta{Provider: SourceTDX, AsOf: bar.Date}, nil
		}
	}
	return IndexDay{}, resolve.Meta{}, fmt.Errorf("通达信盘后包缺 %s %s 指数日线", req.Key.Date, req.Key.Subject)
}

type tencentProvider struct {
	clock resolve.Clock
	fetch func(context.Context, string, time.Time, time.Time) ([]market.TencentDailyBar, error)
}

func (tencentProvider) Name() string { return SourceTencent }

func (p tencentProvider) Supports(req resolve.Request) (resolve.Capability, bool) {
	oldest := p.clock.Now().In(p.clock.Location).AddDate(0, 0, 1-market.TencentDailyMaxDays).Format(resolve.DateLayout)
	if !supportedSymbol(req.Key.Subject) || req.Age > 380 || req.Key.Date < oldest ||
		(req.Settlement != resolve.Live && req.Settlement != resolve.Settled) {
		return resolve.Capability{}, false
	}
	return resolve.Capability{Priority: 3, Timeout: 8 * time.Second}, true
}

func (p tencentProvider) Fetch(ctx context.Context, req resolve.Request) (IndexDay, resolve.Meta, error) {
	if resolve.Offline(ctx) {
		// Tencent's direct daily endpoint has no local raw archive.
		return IndexDay{}, resolve.Meta{}, resolve.ErrNotCached
	}
	end, err := p.clock.ParseDay(req.Key.Date)
	if err != nil {
		return IndexDay{}, resolve.Meta{}, err
	}
	startDate, from := req.Key.Date, end
	if prev, prevErr := p.clock.PrevTradingDay(req.Key.Date); prevErr == nil {
		startDate = prev
		from, err = p.clock.ParseDay(prev)
		if err != nil {
			return IndexDay{}, resolve.Meta{}, err
		}
	}
	rows, err := p.fetch(ctx, req.Key.Subject, from, end)
	if err != nil {
		return IndexDay{}, resolve.Meta{}, err
	}
	var day IndexDay
	var prevClose float64
	for _, bar := range rows {
		switch bar.Date {
		case req.Key.Date:
			day = IndexDay{
				Date: bar.Date, Symbol: req.Key.Subject, Open: bar.Open, High: bar.High, Low: bar.Low, Close: bar.Close, VolumeHands: bar.Volume,
			}
		case startDate:
			prevClose = bar.Close
		}
	}
	if day.Date == "" {
		return IndexDay{}, resolve.Meta{}, fmt.Errorf("腾讯没有 %s %s 指数日线", req.Key.Date, req.Key.Subject)
	}
	day.PrevClose = prevClose
	return day, resolve.Meta{Provider: SourceTencent, AsOf: day.Date}, nil
}

type ProbeResult struct {
	Source   string           `json:"source"`
	Symbol   string           `json:"symbol"`
	Date     string           `json:"date"`
	Supports bool             `json:"supports"`
	Age      int              `json:"trading_age"`
	Status   string           `json:"status,omitempty"`
	Provider string           `json:"provider,omitempty"`
	Value    *IndexDay        `json:"value,omitempty"`
	Issues   []contract.Issue `json:"issues,omitempty"`
	Error    string           `json:"error,omitempty"`
	Millis   int64            `json:"ms"`
}

// Probe 直接验证单源能力和字段，逐个返回，不写入定稿库。
func Probe(ctx context.Context, symbol, date, source string, force bool) ([]ProbeResult, error) {
	if !supportedSymbol(symbol) {
		return nil, fmt.Errorf("不支持的指数 %q（可选 %s 或 %s）", symbol, ShanghaiSymbol, ShenzhenSymbol)
	}
	r, _ := defaultResolver()
	t, err := r.Clock.ParseDay(date)
	if err != nil {
		return nil, err
	}
	date = t.Format(resolve.DateLayout)
	settlement, _ := r.Clock.SettlementOf(date, r.Spec.FinalizeAfter)
	req := resolve.Request{Key: recordKey(symbol, date), Settlement: settlement, Age: r.Clock.TradingAge(date)}
	var out []ProbeResult
	for _, provider := range r.Providers {
		if source != "" && provider.Name() != source {
			continue
		}
		capability, supported := provider.Supports(req)
		row := ProbeResult{Source: provider.Name(), Symbol: symbol, Date: date, Supports: supported, Age: req.Age}
		if supported || force {
			timeout := capability.Timeout
			if timeout <= 0 {
				timeout = r.Spec.Budget
			}
			pctx, cancel := context.WithTimeout(ctx, timeout)
			start := r.Clock.Now()
			value, meta, fetchErr := provider.Fetch(pctx, req)
			cancel()
			row.Millis = r.Clock.Now().Sub(start).Milliseconds()
			if fetchErr != nil {
				row.Status, row.Error = contract.StatusUnavailable, fetchErr.Error()
			} else {
				row.Provider = meta.Provider
				verdict := r.Spec.Validate(req, value)
				row.Issues = append(meta.Issues, verdict.Issues...)
				switch {
				case !verdict.Usable:
					row.Status = contract.StatusUnavailable
				case verdict.Complete:
					row.Value, row.Status = &value, contract.StatusOK
				default:
					row.Value, row.Status = &value, contract.StatusPartial
				}
			}
		}
		out = append(out, row)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("不支持的指数来源 %q（可选 %s、%s 或 %s）", source, SourceFuyao, SourceTDX, SourceTencent)
	}
	return out, nil
}

package index

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

const SourceFuyao = "fuyao-index"

type fuyaoProvider struct {
	clock resolve.Clock
	key   func() string
	fetch func(context.Context, string, string, time.Time, time.Time) ([]market.FuyaoIndexBar, error)
}

func (*fuyaoProvider) Name() string { return SourceFuyao }

func (p *fuyaoProvider) Supports(req resolve.Request) (resolve.Capability, bool) {
	oldest := p.clock.Now().In(p.clock.Location).AddDate(-5, 0, 0).Format(resolve.DateLayout)
	return resolve.Capability{Priority: 1, Timeout: 12 * time.Second}, req.Settlement == resolve.Settled &&
		supportedSymbol(req.Key.Subject) && req.Key.Date >= oldest && strings.TrimSpace(p.key()) != ""
}

func (p *fuyaoProvider) Fetch(ctx context.Context, req resolve.Request) (IndexDay, resolve.Meta, error) {
	key := strings.TrimSpace(p.key())
	if key == "" {
		return IndexDay{}, resolve.Meta{}, fmt.Errorf("未配置扶摇 Key")
	}
	clock := p.clock.ForContext(ctx)
	latest, err := clock.LatestDay()
	if err != nil {
		return IndexDay{}, resolve.Meta{}, err
	}
	if state, _ := clock.SettlementOf(latest, Spec().FinalizeAfter); state != resolve.Settled {
		if latest, err = clock.PrevTradingDay(latest); err != nil {
			return IndexDay{}, resolve.Meta{}, err
		}
	}
	last, err := clock.ParseDay(latest)
	if err != nil {
		return IndexDay{}, resolve.Meta{}, err
	}
	today, err := clock.ParseDay(clock.Today())
	if err != nil {
		return IndexDay{}, resolve.Meta{}, err
	}
	// 要指数历史需要的根数（含前一日算昨收），用日 K 同一段换算成扶摇的起止日期。
	first, ok := market.FuyaoDailyRange(market.FuyaoIndexDay, DefaultHistoryDepth+2, last, today)
	if !ok {
		return IndexDay{}, resolve.Meta{}, fmt.Errorf("扶摇指数日线没有可查区间")
	}
	subject, date := req.Key.Subject, req.Key.Date
	rows, err := p.window(ctx, key, subject, first, last)
	if err != nil {
		return IndexDay{}, resolve.Meta{}, err
	}
	bar, ok := rows[date]
	if !ok {
		return IndexDay{}, resolve.Meta{}, fmt.Errorf("扶摇没有 %s %s 指数日线", date, subject)
	}
	day := IndexDay{Date: bar.Date, Symbol: subject, Open: bar.Open, High: bar.High, Low: bar.Low, Close: bar.Close}
	if prev, err := clock.PrevTradingDay(date); err == nil {
		day.PrevClose = rows[prev].Close
	}
	if bar.AmountYuan != nil {
		day.AmountYuan = *bar.AmountYuan
	}
	if bar.VolumeShares != nil {
		hands := *bar.VolumeShares / 100
		day.VolumeHands = &hands
	}
	return day, resolve.Meta{Provider: SourceFuyao, AsOf: day.Date}, nil
}

// window 取截至 latest 的一段日线。同一截止日的原始返回只下载一次由原始数据缓存保证（cachedFuyao），
// 同一请求合并由解析器保证，这里不再另存一份。
func (p *fuyaoProvider) window(ctx context.Context, key, subject string, first, latest time.Time) (map[string]market.FuyaoIndexBar, error) {
	rows, err := p.fetch(ctx, key, subject, first, latest)
	if err != nil {
		return nil, err
	}
	bars := make(map[string]market.FuyaoIndexBar, len(rows))
	for _, row := range rows {
		bars[row.Date] = row
	}
	return bars, nil
}

// cachedFuyao 让扶摇区间请求走原始数据缓存（输入列）：同一指数、同一截止日的原始返回只下载一次，
// 公式改了用本地原始返回重算；离线时没缓存就返回 resolve.ErrNotCached，由下一个来源接手。
// 缓存键不含 Key。
func cachedFuyao(raw func(context.Context, string, string, time.Time, time.Time) ([]byte, error)) func(context.Context, string, string, time.Time, time.Time) ([]market.FuyaoIndexBar, error) {
	return func(ctx context.Context, key, subject string, first, last time.Time) ([]market.FuyaoIndexBar, error) {
		body, err := sources.Cache().Get(ctx, SourceFuyao, last.Format(time.DateOnly), subject, true,
			func(ctx context.Context) ([]byte, error) { return raw(ctx, key, subject, first, last) },
			func(body []byte) bool { return fuyaoComplete(body, subject, first, last) })
		if err != nil {
			return nil, err
		}
		return market.ParseFuyaoIndexDaily(body, subject, first, last)
	}
}

// fuyaoComplete：截止日已有成交额才算完整可存；收盘数据还没发布的返回不缓存，下次重新取。
func fuyaoComplete(body []byte, subject string, first, last time.Time) bool {
	bars, err := market.ParseFuyaoIndexDaily(body, subject, first, last)
	if err != nil || len(bars) == 0 {
		return false
	}
	end := bars[len(bars)-1]
	return end.Date == last.Format(time.DateOnly) && end.AmountYuan != nil && *end.AmountYuan > 0
}

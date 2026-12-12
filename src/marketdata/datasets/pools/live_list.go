package pools

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

// SourceQuotesLive 盘中名单由全市场实时行情按涨跌停规则算出（与盘后包名单同一套判定），同花顺盘中三池只补细节。
const SourceQuotesLive = "quotes.market+limit-rule"

// quotesProvider 盘中主源：涨停、炸板、跌停名单与连板数不依赖任何一家的涨停池接口。
//   - 连板链：前一交易日及之前 ListLookback 个交易日的通达信盘后包（tdx_daily_package）接链，按前一交易日记住。
//   - 名单：当天全市场行情（datasets/quotes）逐只套用 ListState.Next。
//   - 昨涨停：前一交易日算出的涨停名单 + 当天行情。
//   - 细节：按字段挑来源——封板时间、封单、开板次数先同花顺盘中三池、再东财涨停池；涨停原因、板型只有同花顺；
//     昨涨停的细节取前一交易日的同花顺涨停池。都取不到时名单照常，标 THS 缺失。
type quotesProvider struct {
	clock      resolve.Clock
	fetchTDX   func(context.Context, string) ([]market.TDXDailyRow, error)
	liveQuotes func(context.Context) ([]market.MarketSnapshotRow, market.QuotesState, error)
	details    []detailSource // 按顺序取，第一家三池取齐的挂上
	// prevDetails 前一交易日已收盘的同花顺涨停池（本地有就不联网，pools 采集域每晚会存）：给昨涨停挂首封时间等细节。
	prevDetails func(context.Context, string) ([]market.PoolStock, error)

	mu   sync.Mutex
	base map[string]liveBase // 键：前一交易日
}

// detailSource 一家给盘中封板时间、封单、开板次数、涨停原因等细节的来源。
type detailSource struct {
	name  string
	fetch func(context.Context, resolve.Request) (market.PoolSnapshot, map[string]bool, error)
}

type liveBase struct {
	state ListState
	prev  ListDay
}

func (*quotesProvider) Name() string { return SourceQuotesLive }

func (*quotesProvider) Supports(req resolve.Request) (resolve.Capability, bool) {
	if req.Settlement != resolve.Live {
		return resolve.Capability{}, false
	}
	// 首次要读前 ListLookback 份盘后包接链（本地有就不联网），比单次行情慢，超时给足。
	return resolve.Capability{Priority: 0, Timeout: 20 * time.Second, Pace: 500 * time.Millisecond}, true
}

func (p *quotesProvider) Fetch(ctx context.Context, req resolve.Request) (market.PoolSnapshot, resolve.Meta, error) {
	day := req.Key.Date
	base, err := p.chainBase(ctx, day)
	if err != nil {
		return market.PoolSnapshot{}, resolve.Meta{}, err
	}
	rows, st, err := p.liveQuotes(ctx)
	switch {
	case err != nil:
		return market.PoolSnapshot{}, resolve.Meta{}, err
	case st.Stale || st.Partial:
		// 行情不全时算出的名单会漏人；交给下一个来源，不拿残缺名单当完整四池。
		return market.PoolSnapshot{}, resolve.Meta{}, fmt.Errorf("全市场行情不完整，无法计算盘中四池：%s", st.Error)
	}
	pkg := PackageDay{Date: day}
	quotes := make(map[string]yesterdayQuote, len(rows))
	var lagging []string
	for _, row := range rows {
		if !isLiveQuoteFresh(p.clock, row.AsOf, day) {
			if strings.HasPrefix(row.AsOf, day) && !row.Suspended {
				lagging = append(lagging, row.Code)
			}
			continue
		}
		q := liveYesterdayQuote(row)
		if limit := market.LimitPriceFor(q.previous, row.Code, row.Name, day); limit > 0 {
			q.limit = limit // 与名单同一套规则，晋级与否不依赖来源是否给涨停价
		}
		quotes[row.Code] = q
		if r, ok := liveRow(day, row); ok {
			pkg.Rows = append(pkg.Rows, r)
		}
	}
	if len(pkg.Rows) == 0 {
		// 没有一行是当天的（开盘前、换日后行情还是上一交易日的）：算出来只会是空池，不能当成"今天没有涨停"。
		return market.PoolSnapshot{}, resolve.Meta{}, fmt.Errorf("全市场行情还没有 %s 的成交，无法计算盘中四池", day)
	}
	list, _ := base.state.Next(pkg)
	snap := market.PoolSnapshot{Date: compact(day), Provider: SourceQuotesLive, Errors: map[string]string{},
		ZT: listPoolStocks(list.ZT, quotes), ZB: listPoolStocks(list.ZB, quotes), DT: listPoolStocks(list.DT, quotes)}
	meta := resolve.Meta{Provider: SourceQuotesLive, FetchedAt: st.FetchedAt}
	if len(lagging) > 0 {
		meta.Issues = append(meta.Issues, contract.Issue{Code: "quotes_lagging", Severity: contract.SeverityWarn,
			Detail: fmt.Sprintf("%d 只股票行情落后当前时刻超过 %d 个交易分钟（可能临时停牌），未计入名单", len(lagging), liveQuoteMaxLagMinutes)})
	}
	if len(list.Unknown) > 0 {
		meta.Issues = append(meta.Issues, contract.Issue{Code: "limit_unknown", Severity: contract.SeverityWarn,
			Detail: fmt.Sprintf("%d 只股票行情缺昨收，判不了是否涨跌停：%s", len(list.Unknown), strings.Join(list.Unknown, "、"))})
	}

	var failed []string
	used := false
	for _, src := range p.details {
		d, got, err := src.fetch(ctx, req)
		if err == nil && len(got) < 3 {
			err = fmt.Errorf("三池未取齐：%v", d.Errors)
		}
		if err != nil {
			failed = append(failed, src.name+"："+err.Error())
			continue
		}
		attachDetails(snap.ZT, d.ZT)
		attachDetails(snap.ZB, d.ZB)
		attachDetails(snap.DT, d.DT)
		if len(failed) > 0 {
			meta.Issues = append(meta.Issues, contract.Issue{Code: "details_fallback", Severity: contract.SeverityInfo,
				Detail: "封板细节来自 " + src.name + "（" + strings.Join(failed, "；") + "）"})
		}
		if msg := d.Errors["THS"]; msg != "" {
			snap.Errors["THS"] = "同花顺涨停原因：" + msg // 东财细节不含涨停原因，原因仍缺
		}
		used = true
		break
	}
	if !used {
		snap.Errors["THS"] = strings.Join(failed, "；")
	}

	prevZT := listPoolStocks(base.prev.ZT, nil)
	if thsPrev, err := p.prevDetails(ctx, base.prev.Date); err == nil {
		attachDetails(prevZT, thsPrev)
	} else {
		meta.Issues = append(meta.Issues, contract.Issue{Code: "yzt_details_missing", Severity: contract.SeverityInfo,
			Detail: "前一交易日同花顺涨停池不可用，昨涨停缺首封时间等细节：" + err.Error()})
	}
	yzt, _, suspended, err := buildYesterdayPool(day, prevZT, quotes, snap.ZT, false, SourceQuotesLive)
	snap.YZT = yzt
	have := map[string]bool{"ZT": true, "ZB": true, "DT": true}
	if err != nil {
		snap.Errors["YZT"] = err.Error()
	} else {
		have["YZT"] = true
	}
	if len(suspended) > 0 {
		meta.Issues = append(meta.Issues, contract.Issue{Code: "yzt_suspended", Severity: contract.SeverityInfo,
			Detail: fmt.Sprintf("昨涨停 %d 只今日无成交（停牌），不计入昨涨停池与晋级率：%s", len(suspended), strings.Join(suspended, "、"))})
	}
	snap.FetchedAt = meta.FetchedAt
	market.FinishPoolSnapshot(&snap, have)
	return snap, meta, nil
}

// chainBase 接到前一交易日为止的连板链与前一交易日名单；同一个前一交易日只算一次。
// 中间缺一份盘后包时链从下一天重新开始；前一交易日本身缺包则报错（昨涨停与连板都无从算起）。
func (p *quotesProvider) chainBase(ctx context.Context, day string) (liveBase, error) {
	clock := p.clock.ForContext(ctx)
	prev, err := clock.PrevTradingDay(day)
	if err != nil {
		return liveBase{}, err
	}
	p.mu.Lock()
	b, ok := p.base[prev]
	p.mu.Unlock()
	if ok {
		return b, nil
	}
	dates, err := clock.TradingDaysBack(prev, ListLookback+1)
	if err != nil {
		return liveBase{}, err
	}
	slices.Reverse(dates)
	for _, d := range dates {
		rows, err := p.fetchTDX(ctx, d)
		if err != nil || len(rows) == 0 {
			if d == prev {
				return liveBase{}, fmt.Errorf("前一交易日 %s 的通达信盘后包不可用：%w", prev, errors.Join(err, errEmptyPackage(rows)))
			}
			b = liveBase{} // 缺口：之前的链作废
			continue
		}
		b.prev, b.state = b.state.Next(PackageDay{Date: d, Rows: rows})
	}
	p.mu.Lock()
	p.base = map[string]liveBase{prev: b} // 只留最新一天
	p.mu.Unlock()
	return b, nil
}

func errEmptyPackage(rows []market.TDXDailyRow) error {
	if len(rows) == 0 {
		return errors.New("没有行")
	}
	return nil
}

// liveRow 把一行实时行情换成与盘后包同形的行；缺价或无成交（停牌）的不算。
func liveRow(day string, row market.MarketSnapshotRow) (market.TDXDailyRow, bool) {
	code, kind, ok := contract.ClassifyCode(row.Code)
	if !ok || kind != contract.KindStock || row.Suspended || row.Price == nil || row.PreClose == nil ||
		row.High == nil || row.Low == nil || row.Open == nil || row.Volume == nil || *row.Volume <= 0 {
		return market.TDXDailyRow{}, false
	}
	return market.TDXDailyRow{Date: day, Market: code[:2], Code: code[2:], Name: row.Name,
		Open: *row.Open, High: *row.High, Low: *row.Low, Close: *row.Price, PrevClose: *row.PreClose, Volume: uint64(*row.Volume)}, true
}

// listPoolStocks 名单层的股票换成四池行；quotes 给了就补上现价、涨幅、成交额、换手、流通市值、振幅。
func listPoolStocks(list []ListStock, quotes map[string]yesterdayQuote) []market.PoolStock {
	out := make([]market.PoolStock, 0, len(list))
	for _, s := range list {
		ps := market.PoolStock{Code: s.Code[2:], Name: s.Name, BoardCount: s.Boards}
		out = append(out, ps)
	}
	enrichPoolRowsFromQuotes(out, quotes)
	return out
}

// attachDetails 把同花顺的细节字段按代码挂到名单行上；名单以计算为准，同花顺多出或缺的股票不改名单。
// 连板数以计算为准，只有链触底（未知）时才用同花顺的。
func attachDetails(rows, ths []market.PoolStock) {
	by := make(map[string]market.PoolStock, len(ths))
	for _, s := range ths {
		if code, ok := contract.NormalizeCode(s.Code); ok {
			by[code] = s
		}
	}
	for i := range rows {
		code, _ := contract.NormalizeCode(rows[i].Code)
		t, ok := by[code]
		if !ok {
			continue
		}
		r := &rows[i]
		r.FirstSeal, r.LastSeal, r.SealFund, r.SealBreaks = t.FirstSeal, t.LastSeal, t.SealFund, t.SealBreaks
		r.Reason, r.BoardType, r.SucRate, r.Again, r.Days, r.Boards = t.Reason, t.BoardType, t.SucRate, t.Again, t.Days, t.Boards
		if r.BoardCount == nil {
			r.BoardCount = t.BoardCount
		}
		if r.Turnover == nil {
			r.Turnover = t.Turnover
		}
		if r.FloatMV == nil {
			r.FloatMV = t.FloatMV
		}
	}
}

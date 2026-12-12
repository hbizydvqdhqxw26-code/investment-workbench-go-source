// Package quotes 是全市场行情数据集：全部 A 股 + 顶栏五个指数，同一轮、同一来源取得；
// 概览的涨跌家数 / 分布、榜单、选股器的全量副本、四池盘中昨涨停的报价都读这一份。
// 来源只登记这里，缓存、过期、换源、熔断、收盘定稿交给解析器；
// 收盘定稿日把实际用到的在线原始返回存进输入列（sources.Cache），断网重启时从存档读并写明是哪天。
package quotes

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/universe"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"

	"golang.org/x/sync/errgroup"
)

const (
	DatasetID = "quotes.market"
	Basis     = "全市场行情：沪深京 A 股 + 顶栏五个指数，同一轮同一来源；涨跌家数、中位数、分布、榜单由行情现算+code-v3"

	SourceTencent   = "tencent-sina-qt"   // 技能 tencent_quote（北交所按代码走新浪 hq）
	SourceEastmoney = "eastmoney-ulist"   // 技能 eastmoney ulist
	SourceTDX       = "tdx-daily-package" // 技能 tdx_daily_package + 通达信股本档案 gbbq
	SourceFuyao     = "fuyao-snapshot"    // 技能 fuyao_snapshot
)

// Spec 盘中 25 秒内复用同一份；腾讯 10 秒没回就并行启动东财、15 秒判超时；盘后固定价格交易结束后，完整行情存库。
func Spec() resolve.DatasetSpec[market.MarketQuotes] {
	return resolve.DatasetSpec[market.MarketQuotes]{
		ID:                 DatasetID,
		Basis:              Basis,
		FinalizeAfter:      market.MarketQuotesCloseDelay,
		LiveTTL:            func(resolve.Phase) time.Duration { return 25 * time.Second },
		DraftWriteInterval: 60 * time.Second,
		SettledPartialTTL:  25 * time.Second,
		Budget:             45 * time.Second,
		Lead:               10 * time.Second,
		Validate:           validate,
		Prefer:             preferPartial,
		Merge:              mergeSettled,
	}
}

func mergeFloatPtr(dst **float64, src *float64) {
	if *dst == nil && src != nil {
		v := *src
		*dst = &v
	}
}

func mergeSnapshotRowMissing(dst *market.MarketSnapshotRow, src market.MarketSnapshotRow) {
	if dst.Name == "" && src.Name != "" {
		dst.Name = src.Name
		dst.IsST = src.IsST
	}
	mergeFloatPtr(&dst.Price, src.Price)
	mergeFloatPtr(&dst.Open, src.Open)
	mergeFloatPtr(&dst.OpenPct, src.OpenPct)
	mergeFloatPtr(&dst.PreClose, src.PreClose)
	mergeFloatPtr(&dst.High, src.High)
	mergeFloatPtr(&dst.Low, src.Low)
	mergeFloatPtr(&dst.LimitUp, src.LimitUp)
	mergeFloatPtr(&dst.LimitDown, src.LimitDown)
	mergeFloatPtr(&dst.Amplitude, src.Amplitude)
	mergeFloatPtr(&dst.PE, src.PE)
	mergeFloatPtr(&dst.PEStatic, src.PEStatic)
	mergeFloatPtr(&dst.PB, src.PB)
	mergeFloatPtr(&dst.DividendYield, src.DividendYield)
	mergeFloatPtr(&dst.ChangePct, src.ChangePct)
	mergeFloatPtr(&dst.Speed, src.Speed)
	mergeFloatPtr(&dst.Volume, src.Volume)
	mergeFloatPtr(&dst.Amount, src.Amount)
	mergeFloatPtr(&dst.Turnover, src.Turnover)
	mergeFloatPtr(&dst.VolumeRatio, src.VolumeRatio)
	mergeFloatPtr(&dst.TotalMV, src.TotalMV)
	mergeFloatPtr(&dst.FloatMV, src.FloatMV)
	mergeFloatPtr(&dst.MainNet, src.MainNet)
	mergeFloatPtr(&dst.MainNetPct, src.MainNetPct)
	if dst.ListDate == "" {
		dst.ListDate = src.ListDate
	}
	if !dst.Suspended && src.Suspended && dst.Open == nil && (dst.Volume == nil || *dst.Volume == 0) {
		dst.Suspended = true
	}
	if dst.Industry == "" {
		dst.Industry = src.Industry
	}
	if dst.Board == "" {
		dst.Board = src.Board
	}
	if dst.AsOf == "" {
		dst.AsOf = src.AsOf
	}
}

// mergeSettled 收盘日重取/补算时把同日旧档中已确认的非空字段合并进新快照，
// 防止新响应补到某字段（如涨速）却丢掉旧档已有字段（如量比）。
func mergeSettled(req resolve.Request, prev, next market.MarketQuotes) market.MarketQuotes {
	if !closeOf(prev, req.Key.Date) || !closeOf(next, req.Key.Date) {
		return next
	}
	prevByCode := make(map[string]market.MarketSnapshotRow, len(prev.Rows))
	for _, r := range prev.Rows {
		if r.Code != "" && market.SnapshotRowPostCloseOf(r, req.Key.Date) {
			prevByCode[r.Code] = r
		}
	}
	out := next
	out.Rows = make([]market.MarketSnapshotRow, len(next.Rows), max(len(next.Rows), len(prev.Rows)))
	seen := make(map[string]bool, len(next.Rows))
	for i, r := range next.Rows {
		if old, ok := prevByCode[r.Code]; ok {
			if !market.SnapshotRowPostCloseOf(r, req.Key.Date) {
				// 新行仍停留在盘中或非目标日：不得用盘中/错日报价覆盖已确认收盘行，也不把收盘字段混进盘中行。
				out.Rows[i] = old
			} else {
				mergeSnapshotRowMissing(&r, old)
				out.Rows[i] = r
			}
		} else {
			out.Rows[i] = r
		}
		seen[r.Code] = true
	}
	for _, r := range prev.Rows {
		if r.Code != "" && !seen[r.Code] && market.SnapshotRowPostCloseOf(r, req.Key.Date) {
			out.Rows = append(out.Rows, r)
		}
	}
	if len(out.Indices) == 0 && len(prev.Indices) > 0 {
		out.Indices = append([]market.MarketIndexQuote(nil), prev.Indices...)
		if prev.IndexError == "" {
			out.IndexError = ""
		}
	}
	if out.Universe < prev.Universe {
		out.Universe = prev.Universe
	}
	return out
}

func validate(req resolve.Request, q market.MarketQuotes) resolve.Verdict {
	priced := market.PricedQuoteCount(q.Rows)
	missingMeta := 0
	badAsOfRows := 0
	unitMismatch, active, pe, timed := 0, 0, 0, 0
	for _, r := range q.Rows {
		noTrades := market.SnapshotRowNoTrades(r)
		if !noTrades {
			if r.Price != nil && *r.Price > 0 {
				active++
				if r.PE != nil {
					pe++
				}
				if r.AsOf != "" {
					timed++
				}
			}
			if r.Volume != nil && r.Amount != nil {
				if *r.Volume < 0 || *r.Amount < 0 || (*r.Volume == 0 && *r.Amount > 0) {
					unitMismatch++
				} else if r.High != nil && r.Low != nil && *r.Volume > 0 && *r.Amount > 0 && *r.High > 0 && *r.Low > 0 {
					vwap := *r.Amount / (*r.Volume * 100)
					if vwap < *r.Low*0.85 || vwap > *r.High*1.15 {
						unitMismatch++
					}
				}
			}
		}
		if !noTrades && r.Price != nil && *r.Price > 0 && (r.Volume == nil || *r.Volume > 0) && (r.Open == nil || *r.Open <= 0 || r.High == nil || *r.High <= 0 || r.Low == nil || *r.Low <= 0 || r.Volume == nil || r.Turnover == nil || r.FloatMV == nil || r.TotalMV == nil) {
			missingMeta++
		}
		if req.Settlement == resolve.Settled && r.AsOf != "" && !market.SnapshotRowPostCloseOf(r, req.Key.Date) &&
			(!noTrades || len(r.AsOf) < 10 || r.AsOf[:10] > req.Key.Date) {
			badAsOfRows++
		}
	}
	if priced == 0 || len(q.AsOf) < 10 || q.AsOf[:10] != req.Key.Date {
		return resolve.Verdict{Issues: []contract.Issue{{Code: "quotes_wrong_day", Severity: contract.SeverityError,
			Detail: "行情时点 " + q.AsOf + " 不是请求的交易日 " + req.Key.Date + "，或没有可参与涨跌计算的样本"}}}
	}
	// 定稿日只认收盘后且活跃标的换手率/市值完整的快照：盘中半截、逐股错日或盘中时点、缺行或缺核心指标的行情不能当完整收盘数据冻结。
	var notClose, rowNotClose, metaNote, lowCoverage string
	if req.Settlement == resolve.Settled && !closeOf(q, req.Key.Date) {
		notClose = "行情时点 " + q.AsOf + " 不是 " + req.Key.Date + " 收盘后的快照"
	}
	if req.Settlement == resolve.Settled && badAsOfRows > 0 {
		rowNotClose = fmt.Sprintf("有 %d 只标的的行情时点不是 %s 收盘后", badAsOfRows, req.Key.Date)
	}
	if req.Settlement == resolve.Settled && missingMeta > 0 {
		metaNote = fmt.Sprintf("有 %d 只活跃标的缺少开高低、成交量、换手率或市值", missingMeta)
	}
	if q.UniverseUnverified {
		lowCoverage = "全市场证券名单未核验，暂不能定稿或生成全市场榜单"
	} else if ok, _ := market.HasSufficientRankCoverage(q); q.Universe >= 100 && !ok {
		lowCoverage = fmt.Sprintf("全市场行情有效覆盖不足（%d/%d 只）", priced, q.Universe)
	}
	v := resolve.Verdict{Usable: true, Complete: q.Warning == "" && q.IndexError == "" && notClose == "" && rowNotClose == "" && metaNote == "" && lowCoverage == ""}
	if unitMismatch > 0 {
		v.Complete = false
		v.Issues = append(v.Issues, contract.Issue{Code: "quotes_unit_mismatch", Severity: contract.SeverityError, Detail: fmt.Sprintf("%d 行成交量/成交额与日内价格不自洽", unitMismatch)})
	}
	if req.Settlement == resolve.Settled && q.Provider != SourceTDX && active > 0 && (pe == 0 || timed == 0) {
		v.Complete = false
		v.Issues = append(v.Issues, contract.Issue{Code: "quotes_missing_valuation_or_time", Severity: contract.SeverityWarn, Detail: "online valuation or row timestamp coverage is zero"})
	}
	if lowCoverage != "" {
		v.Issues = append(v.Issues, contract.Issue{Code: "quotes_incomplete_coverage", Severity: contract.SeverityWarn, Detail: lowCoverage})
	}
	for _, note := range []string{q.Warning, q.IndexError, notClose, rowNotClose, metaNote} {
		if note != "" {
			v.Issues = append(v.Issues, contract.Issue{Code: "quotes_partial", Severity: contract.SeverityWarn, Detail: note})
		}
	}
	return v
}

// preferPartial 在同一轮在线对冲都只拿到 partial 候选时选出更完整的快照：
// 1. 达到全市场榜单覆盖门槛的候选优先于残缺候选；
// 2. 股票覆盖率差距超过 2% 时，覆盖率高者胜出；
// 3. 覆盖率接近时，有效顶栏指数多者胜出；
// 4. 随后比较榜单扩展字段（换手、流通市值、量比、主力净额）的行覆盖率；
// 5. 最后按有效报价数打平。
func preferPartial(_ resolve.Request, candidate, current market.MarketQuotes) bool {
	commonDenom := max(candidate.Universe, current.Universe)
	candOK, candPriced := coverageAgainstDenom(candidate, commonDenom)
	currOK, currPriced := coverageAgainstDenom(current, commonDenom)
	if candOK != currOK {
		return candOK
	}
	candCov := quoteCoverageRatio(candidate, candPriced, commonDenom)
	currCov := quoteCoverageRatio(current, currPriced, commonDenom)
	if math.Abs(candCov-currCov) > 0.02 {
		return candCov > currCov
	}
	candIdx := validIndexCount(candidate.Indices)
	currIdx := validIndexCount(current.Indices)
	if candIdx != currIdx {
		return candIdx > currIdx
	}
	candRich := quoteFieldRichness(candidate.Rows)
	currRich := quoteFieldRichness(current.Rows)
	if math.Abs(candRich-currRich) > 0.01 {
		return candRich > currRich
	}
	return candPriced > currPriced
}

func coverageAgainstDenom(q market.MarketQuotes, denom int) (bool, int) {
	priced := market.PricedQuoteCount(q.Rows)
	if q.UniverseUnverified {
		return false, priced
	}
	if denom < 100 {
		return priced > 0, priced
	}
	covered := priced + max(q.EmptyCount, 0)
	return covered*10 >= denom*9, priced
}

func quoteCoverageRatio(q market.MarketQuotes, priced, denom int) float64 {
	if denom <= 0 {
		denom = len(q.Rows)
	}
	if denom <= 0 {
		return 0
	}
	covered := priced + max(q.EmptyCount, 0)
	if covered > denom {
		covered = denom
	}
	return float64(covered) / float64(denom)
}

func validIndexCount(indices []market.MarketIndexQuote) int {
	n := 0
	for _, idx := range indices {
		if idx.Price != nil && *idx.Price > 0 {
			n++
		}
	}
	return n
}

func quoteFieldRichness(rows []market.MarketSnapshotRow) float64 {
	if len(rows) == 0 {
		return 0
	}
	hits := 0
	for i := range rows {
		r := &rows[i]
		if r.Turnover != nil {
			hits++
		}
		if r.FloatMV != nil {
			hits++
		}
		if r.VolumeRatio != nil {
			hits++
		}
		if r.MainNet != nil {
			hits++
		}
	}
	return float64(hits) / float64(len(rows)*4)
}

type provider struct {
	name, source string
	prio         int
	timeout      time.Duration
	clock        resolve.Clock
	names        func(context.Context) ([]market.UniverseSecurity, string, error)
	fetch        func(context.Context, []market.UniverseSecurity, string) (market.MarketQuotes, error)
}

func (p provider) Name() string { return p.name }

// Supports 行情接口只给最新一个交易日：今天（盘中 / 收盘后）或前一交易日（开盘前）。
const mainFlowSubject = "main_flow"

func (p provider) Supports(req resolve.Request) (resolve.Capability, bool) {
	subject := req.Key.Subject
	return resolve.Capability{Priority: p.prio, Timeout: p.timeout},
		req.Age <= 1 && (subject == "" || subject == mainFlowSubject && p.name == SourceEastmoney)
}

func (p provider) Fetch(ctx context.Context, req resolve.Request) (market.MarketQuotes, resolve.Meta, error) {
	settled := req.Settlement == resolve.Settled
	if !settled && resolve.Offline(ctx) {
		return market.MarketQuotes{}, resolve.Meta{}, resolve.ErrNotCached
	}
	if p.names == nil {
		return market.MarketQuotes{}, resolve.Meta{}, fmt.Errorf("未配置证券名单来源")
	}
	list, note, err := p.names(ctx)
	if err != nil {
		return market.MarketQuotes{}, resolve.Meta{}, err
	}
	// 收盘定稿日：本地已有的原始返回直接用；新取到的先放在内存里，这一轮结果核对完整（validate）才写进输入列，
	// 错日、盘中、缺行的返回都不落盘。用了本地那份却解析失败或算不出完整结果（例如修复前存下的坏返回）时，跳过本地重新在线取一次，
	// 取到完整的就替换掉；离线重算（resolve.WithOffline）不联网。盘中照常直取。离线时没缓存返回 resolve.ErrNotCached。
	useRawCache := settled && !resolve.ForceRefresh(ctx)
	q, fresh, fromCache, err := p.fetchOnce(ctx, req, list, useRawCache)
	if settled && fromCache && !resolve.Offline(ctx) && (err != nil || !validate(req, q).Complete) {
		q, fresh, _, err = p.fetchOnce(ctx, req, list, false)
	}
	if err != nil {
		return q, resolve.Meta{}, err
	}
	q.UniverseNote = note
	if note != "" && !market.ValidateUniverse(list).Complete {
		q.UniverseUnverified = true
		addQuoteWarning(&q, note)
	}
	if settled && validate(req, q).Complete {
		for _, r := range fresh {
			_ = sources.Cache().Keep(ctx, r.source, req.Key.Date, r.key, r.body)
		}
	}
	at := p.clock.Now().In(p.clock.Location).Format(time.DateTime)
	return q, resolve.Meta{Provider: p.name, AsOf: q.AsOf, FetchedAt: at}, nil
}

type rawResponse struct {
	source, key string
	body        []byte
}

// fetchOnce 取一份行情。useCache（参数 settled）：原始返回先读本地。返回这一轮新取到的原始返回（settled 时才收集）与是否用到了本地那份。
func (p provider) fetchOnce(ctx context.Context, req resolve.Request, list []market.UniverseSecurity, settled bool) (market.MarketQuotes, []rawResponse, bool, error) {
	var (
		mu        sync.Mutex
		fresh     []rawResponse
		fromCache bool
	)
	collect := func(source, key string, fetch func(context.Context) ([]byte, error)) func(context.Context) ([]byte, error) {
		return func(ctx context.Context) ([]byte, error) {
			body, err := fetch(ctx)
			if err == nil && req.Settlement == resolve.Settled {
				mu.Lock()
				fresh = append(fresh, rawResponse{source, key, body})
				mu.Unlock()
			}
			return body, err
		}
	}
	ctx = market.WithRawRecorder(ctx, func(ctx context.Context, source, key string, fetch func(context.Context) ([]byte, error)) ([]byte, error) {
		if !settled {
			return collect(source, key, fetch)(ctx)
		}
		fetched := false
		body, err := sources.Cache().Get(ctx, source, req.Key.Date, key, true, func(ctx context.Context) ([]byte, error) {
			fetched = true
			return collect(source, key, fetch)(ctx)
		}, func([]byte) bool { return false })
		if err == nil && !fetched {
			mu.Lock()
			fromCache = true
			mu.Unlock()
		}
		return body, err
	})
	q, err := p.fetch(ctx, list, p.source)
	return q, fresh, fromCache, err
}

// closeOf 这份行情是不是 day 当天收盘后的快照。
func closeOf(q market.MarketQuotes, day string) bool {
	return len(q.AsOf) >= 10 && q.AsOf[:10] == day && market.SnapshotIsPostClose(q.AsOf)
}

// tdxProvider 用通达信盘后包（个股行 + 顶栏指数）和当天股本（换手率、市值）按日补齐收盘行情。
// 当天盘后包发布后也可使用，实时行情优先。
type tdxProvider struct {
	clock           resolve.Clock
	stocks, indices func(context.Context, string) ([]market.TDXDailyRow, error)
	shares          func(context.Context, string) (map[string]market.ShareCapital, error)
}

func (tdxProvider) Name() string { return SourceTDX }

// Supports 已收盘的历史交易日和盘后包已到发布时间的当天。
func (p tdxProvider) Supports(req resolve.Request) (resolve.Capability, bool) {
	now := p.clock.Now().In(p.clock.Location)
	today := now.Format(resolve.DateLayout)
	packageReady := req.Key.Date < today || (req.Key.Date == today && now.Hour()*60+now.Minute() >= market.TDXDailyReadyMinute)
	return resolve.Capability{Priority: 3, Timeout: 30 * time.Second},
		req.Key.Subject == "" && req.Settlement == resolve.Settled && packageReady
}

func (p tdxProvider) Fetch(ctx context.Context, req resolve.Request) (market.MarketQuotes, resolve.Meta, error) {
	ctx, fetched := resolve.WithFetchRecord(ctx)
	work, fetchCtx := errgroup.WithContext(ctx)
	var stocks, indices []market.TDXDailyRow
	var shares map[string]market.ShareCapital
	var indexErr, sharesErr error
	work.Go(func() error {
		var err error
		stocks, err = p.stocks(fetchCtx, req.Key.Date)
		if err != nil {
			return err
		}
		indices, indexErr = p.indices(fetchCtx, req.Key.Date)
		return nil
	})
	work.Go(func() error {
		shares, sharesErr = p.shares(fetchCtx, req.Key.Date)
		return nil
	})
	if err := work.Wait(); err != nil {
		return market.MarketQuotes{}, resolve.Meta{}, err
	}
	q := market.QuotesFromTDX(req.Key.Date, stocks, indices, shares)
	q.Provider = SourceTDX
	if indexErr != nil {
		q.IndexError = "盘后指数未取到：" + indexErr.Error()
	}
	if sharesErr != nil {
		q.Warning = "盘后股本未取到：" + sharesErr.Error()
	}
	return q, resolve.Meta{Provider: SourceTDX, AsOf: q.AsOf, FetchedAt: fetched.Latest()}, nil
}

// NewResolver 腾讯 / 新浪在前、东财在后；盘后包发布后可按日使用通达信盘后包 + 股本档案，扶摇只作实时备源。
func NewResolver(clock resolve.Clock, store resolve.Store,
	names func(context.Context) ([]market.UniverseSecurity, string, error),
	fetch func(context.Context, []market.UniverseSecurity, string) (market.MarketQuotes, error)) *resolve.Resolver[market.MarketQuotes] {
	var r *resolve.Resolver[market.MarketQuotes]
	r = resolve.New(Spec(), clock, store, 0,
		provider{name: SourceTencent, source: market.QuotesSourceTencent, prio: 1, timeout: market.MarketQuotesProviderTimeout, clock: clock, names: names, fetch: fetch},
		provider{name: SourceEastmoney, source: market.QuotesSourceEastmoney, prio: 2, timeout: market.MarketQuotesProviderTimeout, clock: clock, names: names, fetch: fetch},
		tdxProvider{clock: clock, stocks: func(ctx context.Context, day string) ([]market.TDXDailyRow, error) {
			return sources.TDXDay(ctx, day, true)
		},
			indices: sources.TDXIndexDay, shares: sources.ShareCapitalOn},
		fuyaoProvider{clock: clock, names: names, fetch: market.FetchFuyaoSnapshot, indices: market.FetchLiveIndexQuotes, shares: sources.ShareCapitalOn},
	)
	return r
}

var (
	mu      sync.Mutex
	current *resolve.Resolver[market.MarketQuotes]
)

func defaultResolver() *resolve.Resolver[market.MarketQuotes] {
	mu.Lock()
	defer mu.Unlock()
	if current == nil {
		current = NewResolver(resolve.SystemClock(), sources.Cache().Store, universe.Get, market.FetchMarketQuotes)
	}
	return current
}

// Use 替换当前解析器（测试用），返回还原函数。
func Use(r *resolve.Resolver[market.MarketQuotes]) func() {
	mu.Lock()
	old := current
	current = r
	mu.Unlock()
	return func() { mu.Lock(); current = old; mu.Unlock() }
}

// Get 当前应展示交易日的全市场行情与解析器状态（取得时刻、是否旧数据、来源全挂时的原因）。
func Get(ctx context.Context) (market.MarketQuotes, market.QuotesState) {
	r := defaultResolver()
	clk := r.Clock.ForContext(ctx)
	key := resolve.Key{Dataset: DatasetID, Date: clk.SessionDay(r.Spec.FinalizeAfter)}
	env := r.Resolve(ctx, key)
	if resolve.Offline(ctx) && env.Status == contract.StatusStale && r.Store != nil && env.Key == key {
		restorePartial(ctx, r.Store, &env)
	}
	return state(env)
}

// restorePartial keeps a previous same-session partial observation distinct from stale prices
// on an unrelated day. The observation remains ineligible for finalization.
func restorePartial(ctx context.Context, store resolve.Store, env *resolve.Envelope[market.MarketQuotes]) {
	rec, ok, err := store.Get(ctx, env.Key)
	if err != nil || !ok || rec.Basis != Basis || rec.Finalized || rec.Status != contract.StatusPartial {
		return
	}
	var q market.MarketQuotes
	if json.Unmarshal(rec.Payload, &q) != nil {
		return
	}
	for _, row := range q.Rows {
		if !market.SnapshotRowNoTrades(row) && row.AsOf != "" && market.SnapshotTradeDate(row.AsOf) != env.Key.Date {
			return
		}
	}
	verdict := validate(resolve.Request{Key: env.Key, Settlement: resolve.Settled}, q)
	if !verdict.Usable || verdict.Complete || !closeOf(q, env.Key.Date) {
		return
	}
	env.Value, env.Status, env.Layer = q, contract.StatusPartial, resolve.LayerLive
	env.Issues = verdict.Issues
}

// MainFlow uses the existing Eastmoney provider with a separate resolution key.
func MainFlow(ctx context.Context) (market.MarketQuotes, market.QuotesState) {
	r := defaultResolver()
	clk := r.Clock.ForContext(ctx)
	env := r.Resolve(ctx, resolve.Key{Subject: mainFlowSubject, Date: clk.SessionDay(r.Spec.FinalizeAfter)})
	q, st := state(env)
	if st.Partial {
		st.Error = resolve.IssueText(env.Issues)
	}
	return q, st
}

// SettledOn 只读本地已定稿的指定交易日收盘行情（不发网络请求、不跨日回退、须通过完整收盘校验）。
func SettledOn(ctx context.Context, day string) (market.MarketQuotes, market.QuotesState, bool) {
	if day == "" {
		return market.MarketQuotes{}, market.QuotesState{}, false
	}
	r := defaultResolver()
	env, ok := r.Cached(ctx, resolve.Key{Date: day})
	if !ok || env.Status != contract.StatusOK || !closeOf(env.Value, day) {
		return market.MarketQuotes{}, market.QuotesState{}, false
	}
	q, st := state(env)
	return q, st, true
}

// Refresh 跳过内存与已定稿存档，强制直连上游重取最新行情（选股器或调度器发现缺字段补算时用）；
// 若调用方传入 resolve.WithOffline(ctx)，离线约束优先于强刷，不触发上游请求。
func Refresh(ctx context.Context) (market.MarketQuotes, market.QuotesState) {
	r := defaultResolver()
	clk := r.Clock.ForContext(ctx)
	if resolve.Offline(ctx) {
		return state(r.Resolve(ctx, resolve.Key{Date: clk.SessionDay(r.Spec.FinalizeAfter)}))
	}
	r.ResetMemo()
	return state(r.Resolve(resolve.WithForceRefresh(ctx), resolve.Key{Date: clk.SessionDay(r.Spec.FinalizeAfter)}))
}

// GetFresh 等待本轮共享行情刷新完成（盘中过期时不走 SWR 返回旧观测），供需要现价/晋级率口径一致的派生计算使用。
func GetFresh(ctx context.Context) (market.MarketQuotes, market.QuotesState) {
	r := defaultResolver()
	clk := r.Clock.ForContext(ctx)
	return state(r.Resolve(resolve.WithFresh(ctx), resolve.Key{Date: clk.SessionDay(r.Spec.FinalizeAfter)}))
}
func state(env resolve.Envelope[market.MarketQuotes]) (market.MarketQuotes, market.QuotesState) {
	st := market.QuotesState{
		FetchedAt: env.FetchedAt,
		Partial:   env.Status == contract.StatusPartial,
		Stale:     env.Status == contract.StatusStale,
	}
	if env.Status == contract.StatusStale || env.Status == contract.StatusUnavailable {
		st.Error = "全市场行情未更新：" + resolve.IssueText(env.Issues)
	} else if env.Status == contract.StatusPartial {
		st.Error = resolve.IssueText(env.Issues)
	}
	return env.Value, st
}

// ScreenSnapshot shows available prices for the current day. If the live
// source is unavailable, pick a dated snapshot that can answer the active rules.
func ScreenSnapshot(ctx context.Context, refresh bool, fields []string) (market.MarketQuotes, market.QuotesState) {
	r := defaultResolver()
	clk := r.Clock.ForContext(ctx)
	key := resolve.Key{Date: clk.SessionDay(r.Spec.FinalizeAfter)}
	if refresh && !resolve.Offline(ctx) {
		r.ResetMemo()
		ctx = resolve.WithForceRefresh(ctx)
	}
	env := r.Resolve(ctx, key)
	settlement, _ := clk.SettlementOf(env.Key.Date, r.Spec.FinalizeAfter)
	if !refresh && !resolve.Offline(ctx) && settlement == resolve.Live && env.Status != contract.StatusStale &&
		env.Provider != SourceFuyao && len(env.Value.Rows) > 0 && !screeningFieldsPresent(env.Value.Rows, fields) {
		// 只选股器关心这组字段。用同一行情解析器再取一次，且保留本轮仍可用的数据。
		fresh := r.Resolve(resolve.WithBypassMemo(ctx), key)
		if fresh.Status != contract.StatusStale && screeningFieldsPresent(fresh.Value.Rows, fields) {
			env = fresh
		}
	}
	q, st := state(env)
	if len(q.Rows) > 0 && !st.Stale {
		return q, st
	}
	if st.Stale && usableStaleScreenSnapshot(q, key.Date, settlement, fields) {
		return q, st
	}
	if prevQ, prevSt, ok := LatestDatedSnapshot(ctx, fields); ok {
		prevSt.Error = st.Error
		if prevQ.Provider != "" && !strings.HasPrefix(prevQ.Provider, "收盘定稿") {
			prevQ.Provider = "收盘定稿 · " + prevQ.Provider
		}
		return prevQ, prevSt
	}
	return q, st
}

func usableStaleScreenSnapshot(q market.MarketQuotes, targetDate string, settlement resolve.Settlement, fields []string) bool {
	if len(q.Rows) == 0 || market.SnapshotTradeDate(q.AsOf) != targetDate {
		return false
	}
	if ok, _ := market.HasSufficientRankCoverage(q); !ok {
		return false
	}
	return (settlement == resolve.Live || closeOf(q, targetDate)) && screeningFieldsPresent(q.Rows, fields)
}

// LatestDatedSnapshot 只读本地已定稿的历史截面（不发网络请求），挑出最近一份包含所需选股字段的完整收盘截面。
func LatestDatedSnapshot(ctx context.Context, fields []string) (market.MarketQuotes, market.QuotesState, bool) {
	r := defaultResolver()
	clk := r.Clock.ForContext(ctx)
	key := resolve.Key{Date: clk.SessionDay(r.Spec.FinalizeAfter)}
	for {
		prev, ok := r.LatestStored(ctx, key)
		if !ok {
			return market.MarketQuotes{}, market.QuotesState{}, false
		}
		if closeOf(prev.Value, prev.Key.Date) && screeningFieldsPresent(prev.Value.Rows, fields) {
			return prev.Value, market.QuotesState{
				FetchedAt: prev.FetchedAt,
				Stale:     true,
			}, true
		}
		day, err := clk.ParseDay(prev.Key.Date)
		if err != nil {
			return market.MarketQuotes{}, market.QuotesState{}, false
		}
		key.Date = day.AddDate(0, 0, -1).Format(resolve.DateLayout)
	}
}

func screeningFieldsPresent(rows []market.MarketSnapshotRow, fields []string) bool {
	if len(rows) == 0 {
		return false
	}
	for _, field := range fields {
		present := 0
		for _, row := range rows {
			var value *float64
			switch field {
			case "turnover":
				value = row.Turnover
			case "float_mv":
				value = row.FloatMV
			case "total_mv":
				value = row.TotalMV
			case "pe_ttm":
				value = row.PE
			case "pe_static":
				value = row.PEStatic
			case "pb":
				value = row.PB
			case "dividend_yield":
				value = row.DividendYield
			case "main_net":
				value = row.MainNet
			case "list_date":
				if row.ListDate != "" {
					present++
				}
				continue
			default:
				return false
			}
			if value != nil {
				present++
			}
		}
		if present*2 < len(rows) {
			return false
		}
	}
	return true
}

// completeDays 这些交易日里，本地已有完整（ok）全市场行情记录的日子。
func completeDays(ctx context.Context, r *resolve.Resolver[market.MarketQuotes], dates []string) map[string]bool {
	stored, _ := r.Stored(ctx, dates)
	out := make(map[string]bool, len(stored))
	for d, env := range stored {
		if env.Status == contract.StatusOK {
			out[d] = true
		}
	}
	return out
}

// Prefetch 这些已收盘交易日（YYYY-MM-DD）里本地没有完整行情的（没打开软件的日子、只存了盘中半截的），加入后台补数：
// 按日期从在线源取（最近一个交易日先用实时行情，更早的用通达信盘后包 + 股本档案）。不阻塞；只读打开时不排。
func Prefetch(ctx context.Context, dates []string) {
	if !sources.Writable() {
		return
	}
	r := defaultResolver()
	have := completeDays(ctx, r, dates)
	var missing []resolve.Key
	for _, d := range dates {
		if s, _ := r.Clock.SettlementOf(d, r.Spec.FinalizeAfter); s == resolve.Settled && !have[d] {
			missing = append(missing, resolve.Key{Dataset: DatasetID, Date: d})
		}
	}
	r.Backfill.EnqueueFor(ctx, missing...)
}

// Coverage 这些交易日里本地已有完整行情的天数与缺的天数（选股器的覆盖统计）。
func Coverage(ctx context.Context, dates []string) (have, missing int) {
	n := len(completeDays(ctx, defaultResolver(), dates))
	return n, len(dates) - n
}

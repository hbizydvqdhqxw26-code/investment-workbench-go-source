package market

// 大盘温度：从全市场实时快照派生的大盘总览。
// 指数优先用腾讯五指数，北证50可由新浪补缺，再失败才走东财；涨跌家数与涨跌停由快照逐行计数；
// 与榜单共用同一份快照缓存（行情 15 秒），不另开取数通道；本地过期快照先返回，后台刷新。

import (
	"context"
	"fmt"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"strings"
	"time"

	"github.com/tidwall/gjson"
)

// MarketIndexQuote 一个大盘指数。
type MarketIndexQuote struct {
	Provider  string   `json:"provider,omitempty"`
	AsOf      string   `json:"as_of,omitempty"`
	Code      string   `json:"code"` // sh000001 / sz399001 / sz399006 / sh000688 / bj899050
	Name      string   `json:"name"`
	Price     *float64 `json:"price,omitempty"`
	ChangePct *float64 `json:"change_pct,omitempty"`
	ChangeAmt *float64 `json:"change_amt,omitempty"`
	Amount    *float64 `json:"amount,omitempty"` // 成交额（元）
}

// MarketOverview 大盘温度一屏。
type MarketOverview struct {
	Provider       string             `json:"provider,omitempty"`
	Indices        []MarketIndexQuote `json:"indices"`
	IndexFetchedAt string             `json:"index_fetched_at,omitempty"`

	AmountSH    *float64 `json:"amount_sh,omitempty"`
	AmountSZ    *float64 `json:"amount_sz,omitempty"`
	AmountTotal *float64 `json:"amount_total,omitempty"`
	// 两市成交额的时点与来源：取自大盘温度的分时累计（上证 + 深证综指）。
	AmountAsOf     string `json:"amount_as_of,omitempty"`
	AmountProvider string `json:"amount_provider,omitempty"`

	Up        int `json:"up"`
	Down      int `json:"down"`
	Flat      int `json:"flat"`
	Suspended int `json:"suspended"` // 无现价（停牌/未开盘）
	Unknown   int `json:"unknown"`   // 快照里没有这一只（代码表有、行情没回）

	LimitUp   int `json:"limit_up"`
	LimitDown int `json:"limit_down"`

	// 涨跌分布：11 档横条与全市场涨跌幅中位数，供「涨跌分布」组件直接用。
	// Bins 之和等于 Sample（= Up+Down+Flat），停牌/无涨跌幅不参与。
	Bins   []BreadthBin `json:"bins"`
	Median *float64     `json:"median,omitempty"`
	Sample int          `json:"sample"`

	Universe  int    `json:"universe"`
	Quoted    int    `json:"quoted"`
	Date      string `json:"date,omitempty"` // 快照交易日（YYYY-MM-DD）
	AsOf      string `json:"as_of"`
	FetchedAt string `json:"fetched_at"`
	Stale     bool   `json:"stale"`
	Error     string `json:"error,omitempty"`
	IndexErr  string `json:"index_error,omitempty"`
}

// 五个指数的东财 secid 与工作台代码。顺序即展示顺序。
var msIndexDefs = []struct {
	secid string
	code  string
}{
	{"1.000001", "sh000001"},
	{"0.399001", "sz399001"},
	{"0.399006", "sz399006"},
	{"1.000688", "sh000688"},
	{"0.899050", "bj899050"},
}

var msIndexNames = map[string]string{
	"sh000001": "上证指数",
	"sz399001": "深证成指",
	"sz399006": "创业板指",
	"sh000688": "科创50",
	"bj899050": "北证50",
}

// KnownIndexCatalog exposes the same five index identities to the local securities search.
// TrendIndexCodes 顶栏与大盘温度展示的五个指数代码（顺序即展示顺序）。
func TrendIndexCodes() []string {
	out := make([]string, 0, len(msIndexDefs))
	for _, d := range msIndexDefs {
		out = append(out, d.code)
	}
	return out
}

func KnownIndexCatalog() []UniverseSecurity {
	out := make([]UniverseSecurity, 0, len(msIndexDefs))
	for _, def := range msIndexDefs {
		out = append(out, UniverseSecurity{Code: def.code[2:], Name: msIndexNames[def.code], Market: def.code[:2]})
	}
	return out
}

func fillMarketBreadth(ov *MarketOverview, rows []MarketSnapshotRow) {
	binCounts := make([]int, len(msBreadthBinDefs))
	for i := range rows {
		r := &rows[i]
		if !msTraded(r) {
			ov.Suspended++
			continue
		}
		if r.ChangePct == nil {
			continue
		}
		switch {
		case *r.ChangePct > 0:
			ov.Up++
		case *r.ChangePct < 0:
			ov.Down++
		default:
			ov.Flat++
		}
		up, down := msLimitState(r)
		if up {
			ov.LimitUp++
		} else if down {
			ov.LimitDown++
		}
		binCounts[msBreadthBinIndex(*r.ChangePct, up, down)]++
	}
	ov.Sample = ov.Up + ov.Down + ov.Flat
	ov.Bins = msBreadthBins(binCounts)
	ov.Median = msMedianChange(rows)
	if ov.Universe > len(rows) {
		ov.Unknown = ov.Universe - len(rows)
	}
}

// FetchLiveIndexQuotes 复用现役顶栏五指数取数链，供其他全市场行情来源补齐指数。
func FetchLiveIndexQuotes(ctx context.Context) ([]MarketIndexQuote, error) {
	return fetchSecurityIndexQuotesCtx(ctx)
}

func fetchSecurityIndexQuotesCtx(ctx context.Context) ([]MarketIndexQuote, error) {
	codes := make([]string, 0, len(msIndexDefs))
	for _, def := range msIndexDefs {
		codes = append(codes, def.code)
	}
	batch := readIndexSecurityQuotes(ctx, codes)
	quotes := make(map[string]SecurityQuote, len(batch.Rows))
	for _, quote := range batch.Rows {
		quotes[quote.Code] = quote
	}
	out := make([]MarketIndexQuote, 0, len(msIndexDefs))
	var problems []string
	for _, def := range msIndexDefs {
		quote, ok := quotes[def.code]
		if !ok {
			if err := batch.Errors[def.code]; err != nil {
				problems = append(problems, fmt.Sprintf("%s %s：%v", QuoteProvider(def.code), def.code, err))
			} else {
				problems = append(problems, "缺少指数 "+def.code)
			}
			continue
		}
		q, err := securityIndexQuote(quote)
		if err != nil {
			problems = append(problems, fmt.Sprintf("指数 %s 无效：%v", def.code, err))
			continue
		}
		q.Code, q.Name = def.code, msIndexNames[def.code]
		out = append(out, q)
	}
	if len(problems) > 0 {
		return out, fmt.Errorf("%s", strings.Join(problems, "；"))
	}
	return out, nil
}

func readIndexSecurityQuotes(ctx context.Context, codes []string) SecurityQuoteBatch {
	batch := SecurityQuoteBatch{
		Rows: []SecurityQuote{}, Empty: map[string]time.Time{}, EmptyProviders: map[string]string{},
		Errors: map[string]error{}, ProviderErrors: map[string]error{},
	}
	raw, at, err := readSecurityQuoteBody(ctx, marketSourceClient, QuoteProviderTencent, codes)
	if err == nil {
		addSecurityQuoteRows(&batch, QuoteProviderTencent, codes, raw, at)
	} else {
		batch.ProviderErrors[QuoteProviderTencent] = err
		for _, code := range codes {
			batch.Errors[code] = err
		}
	}
	seen := make(map[string]bool, len(batch.Rows))
	for _, row := range batch.Rows {
		seen[row.Code] = true
	}
	var missing []string
	for _, code := range codes {
		if !seen[code] {
			missing = append(missing, code)
		}
	}
	if len(missing) == 0 {
		return batch
	}
	fallback := ReadSecurityQuotes(ctx, marketSourceClient, missing)
	batch.Rows = append(batch.Rows, fallback.Rows...)
	for code, at := range fallback.Empty {
		batch.Empty[code] = at
		delete(batch.Errors, code)
	}
	for code, err := range fallback.Errors {
		batch.Errors[code] = err
	}
	for provider, err := range fallback.ProviderErrors {
		batch.ProviderErrors[provider] = err
	}
	for _, row := range fallback.Rows {
		delete(batch.Errors, row.Code)
	}
	return batch
}

// fetchEastmoneyIndexQuotesCtx uses f13 to distinguish the two 000001 symbols.
func fetchEastmoneyIndexQuotesCtx(ctx context.Context) ([]MarketIndexQuote, error) {
	secids := make([]string, 0, len(msIndexDefs))
	for _, d := range msIndexDefs {
		secids = append(secids, d.secid)
	}
	url := "https://push2.eastmoney.com/api/qt/ulist.np/get?fltt=2&invt=2&fields=f2,f3,f4,f6,f12,f13,f124&secids=" +
		strings.Join(secids, ",")
	body, err := recordedFetch(ctx, "quotes.eastmoney", url, func(ctx context.Context) ([]byte, error) { return msOnlineGet(ctx, url) })
	if err != nil {
		return nil, err
	}
	diff := gjson.GetBytes(body, "data.diff")
	if !diff.Exists() || !diff.IsArray() {
		return nil, fmt.Errorf("指数返回没有 data.diff")
	}
	bySecid := make(map[string]MarketIndexQuote, len(msIndexDefs))
	diff.ForEach(func(_, v gjson.Result) bool {
		key := fmt.Sprintf("%d.%s", v.Get("f13").Int(), v.Get("f12").String())
		bySecid[key] = MarketIndexQuote{
			Provider:  "东方财富",
			Price:     QuoteNumber(v.Get("f2")),
			ChangePct: QuoteNumber(v.Get("f3")),
			ChangeAmt: QuoteNumber(v.Get("f4")),
			AsOf:      msFmtQuoteTS(v.Get("f124").Int()),
			Amount:    QuoteNumber(v.Get("f6")),
		}
		return true
	})
	out := make([]MarketIndexQuote, 0, len(msIndexDefs))
	var problems []string
	for _, d := range msIndexDefs {
		q, ok := bySecid[d.secid]
		if !ok {
			problems = append(problems, "缺少指数 "+d.code)
			continue
		}
		q.Code = d.code
		q.Name = msIndexNames[d.code]
		if err := validateMarketIndexQuote(q); err != nil {
			problems = append(problems, fmt.Sprintf("指数 %s：%v", d.code, err))
			continue
		}
		out = append(out, q)
	}
	if len(problems) > 0 {
		return out, fmt.Errorf("%s", strings.Join(problems, "；"))
	}
	return out, nil
}

func securityIndexQuote(quote SecurityQuote) (MarketIndexQuote, error) {
	price := marketQuoteField(quote.Fields, "当前价格")
	preClose := marketQuoteField(quote.Fields, "昨日收盘价")
	if price == nil || *price <= 0 || preClose == nil || *preClose <= 0 {
		return MarketIndexQuote{}, fmt.Errorf("缺少有效现价或昨收")
	}
	changePct := (*price / *preClose - 1) * 100
	changeAmt := *price - *preClose
	asOf, ok := contract.NormalizeAsOf(quote.Fields["日期"]+" "+quote.Fields["时间"], quote.Fields["日期"], "")
	if !ok {
		return MarketIndexQuote{}, fmt.Errorf("缺少有效行情时点")
	}
	q := MarketIndexQuote{
		Provider: quote.Provider, Price: price, ChangePct: &changePct, ChangeAmt: &changeAmt,
		Amount: marketQuoteField(quote.Fields, "成交金额"), AsOf: asOf,
	}
	if err := validateMarketIndexQuote(q); err != nil {
		return MarketIndexQuote{}, err
	}
	return q, nil
}

func validateMarketIndexQuote(q MarketIndexQuote) error {
	if q.Price == nil || *q.Price <= 0 || q.ChangePct == nil || q.ChangeAmt == nil || q.Amount == nil || *q.Amount < 0 {
		return fmt.Errorf("价格、涨跌或成交额字段不全")
	}
	if asOf, ok := contract.NormalizeAsOf(q.AsOf, "", ""); !ok || asOf != q.AsOf {
		return fmt.Errorf("行情时点无效")
	}
	return nil
}

// msAsOfDate 只采用源行情时点中的日期。
func msAsOfDate(asOf string) string {
	if normalized, ok := contract.NormalizeAsOf(asOf, "", ""); ok {
		return normalized[:10]
	}
	return ""
}

// msLimitState 与成分股、历史重建共用证券规则；行情日来自该行源时点。
func msLimitState(r *MarketSnapshotRow) (up, down bool) {
	if r.Price == nil || r.PreClose == nil {
		return false, false
	}
	date := msAsOfDate(r.AsOf)
	return AtLimitUp(*r.Price, *r.PreClose, r.Code, r.Name, date),
		AtLimitDown(*r.Price, *r.PreClose, r.Code, r.Name, date)
}

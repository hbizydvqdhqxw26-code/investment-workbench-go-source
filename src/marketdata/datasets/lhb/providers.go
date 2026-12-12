package lhb

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"

	"github.com/tidwall/gjson"
)

type Getter = market.JSONGetter

// daily_dragon_tiger in a-stock-data-pro; fixture supplied by the M1 brief.
type eastmoneyProvider struct {
	get   Getter
	clock resolve.Clock
}

func (eastmoneyProvider) Name() string { return SourceEastmoney }
func (eastmoneyProvider) Supports(req resolve.Request) (resolve.Capability, bool) {
	return resolve.Capability{Priority: 1, Timeout: 12 * time.Second, Pace: time.Second, OfflineCache: true}, req.Key.Subject == "" && req.Age >= 0 && req.Age <= 250
}

func (p eastmoneyProvider) Fetch(ctx context.Context, req resolve.Request) (DailySnapshot, resolve.Meta, error) {
	snap := DailySnapshot{Date: req.Key.Date, Rows: []Row{}, Provider: p.Name(), CoveredMarkets: []string{"sh", "sz", "bj"}}
	ctx, fetched := resolve.WithFetchRecord(ctx)
	raw := sources.Cache()
	raw.Now = p.clock.Now
	get := raw.Getter(p.Name(), req.Key.Date, req.Settlement == resolve.Settled, p.get, func(body []byte) bool {
		rows, _, err := eastmoneyRows(body, req.Key.Date)
		return err == nil && len(rows) > 0
	})
	q := url.Values{"sortColumns": {"SECURITY_CODE"}, "sortTypes": {"1"}, "pageSize": {"500"},
		"reportName": {"RPT_DAILYBILLBOARD_DETAILSNEW"},
		"columns":    {"SECUCODE,SECURITY_CODE,SECURITY_NAME_ABBR,TRADE_DATE,EXPLANATION,BILLBOARD_NET_AMT,BILLBOARD_BUY_AMT,BILLBOARD_SELL_AMT,BILLBOARD_DEAL_AMT,DEAL_AMOUNT_RATIO,DEAL_NET_RATIO"},
		"filter":     {fmt.Sprintf("(TRADE_DATE='%s')", req.Key.Date)}}
	pages := 1
	for page := 1; page <= min(pages, 5); page++ {
		if err := ctx.Err(); err != nil {
			return snap, resolve.Meta{}, err
		}
		q.Set("pageNumber", strconv.Itoa(page))
		body, err := get(ctx, "https://datacenter-web.eastmoney.com/api/data/v1/get?"+q.Encode(), "https://data.eastmoney.com/stock/tradedetail.html")
		if err != nil {
			return snap, resolve.Meta{}, err
		}
		rows, total, err := eastmoneyRows(body, req.Key.Date)
		if err != nil {
			return snap, resolve.Meta{}, err
		}
		if page == 1 {
			pages = max(1, total)
		}
		if pages > 1 && len(rows) == 0 {
			return snap, resolve.Meta{}, fmt.Errorf("eastmoney-lhb missing page %d", page)
		}
		snap.Rows = append(snap.Rows, rows...)
	}
	if pages > 5 {
		return snap, resolve.Meta{}, fmt.Errorf("eastmoney-lhb exceeds 5 pages: %d", pages)
	}
	snap.Rows = mergeRows(snap.Rows)
	return snap, resolve.Meta{Provider: p.Name(), FetchedAt: fetched.Latest()}, nil
}

func eastmoneyRows(body []byte, day string) ([]Row, int, error) {
	root := gjson.ParseBytes(body)
	data := root.Get("result.data")
	if !gjson.ValidBytes(body) || !data.IsArray() || root.Get("success").Raw == "false" {
		return nil, 0, fmt.Errorf("invalid eastmoney-lhb response")
	}
	rows := make([]Row, 0, len(data.Array()))
	for _, item := range data.Array() {
		raw := item.Get("SECUCODE").String()
		if raw == "" {
			raw = item.Get("SECURITY_CODE").String()
		}
		code, kind, ok := contract.ClassifyCode(raw)
		if !ok || kind != contract.KindStock {
			continue
		}
		date, _, _ := strings.Cut(item.Get("TRADE_DATE").String(), " ")
		if date != day {
			return nil, 0, fmt.Errorf("eastmoney-lhb date %q, expected %s", date, day)
		}
		rows = append(rows, Row{Code: code, Name: item.Get("SECURITY_NAME_ABBR").String(), TradeDate: date,
			Reason: strings.TrimSpace(item.Get("EXPLANATION").String()),
			NetBuy: market.QuoteNumber(item.Get("BILLBOARD_NET_AMT")), BuyAmt: market.QuoteNumber(item.Get("BILLBOARD_BUY_AMT")),
			SellAmt: market.QuoteNumber(item.Get("BILLBOARD_SELL_AMT")), DealAmt: market.QuoteNumber(item.Get("BILLBOARD_DEAL_AMT")),
			DealRatio: market.QuoteNumber(item.Get("DEAL_AMOUNT_RATIO")), NetRatio: market.QuoteNumber(item.Get("DEAL_NET_RATIO"))})
	}
	return rows, int(root.Get("result.pages").Int()), nil
}

// dragon_tiger_backup in a-stock-data-pro: SZSE only, cjje is in 100 million yuan.
type szseProvider struct {
	get   Getter
	clock resolve.Clock
}

func (szseProvider) Name() string { return SourceSZSE }
func (szseProvider) Supports(req resolve.Request) (resolve.Capability, bool) {
	return resolve.Capability{Priority: 2, Timeout: 12 * time.Second, OfflineCache: true}, req.Key.Subject == "" && req.Age >= 0 && req.Age <= 60
}

func (p szseProvider) Fetch(ctx context.Context, req resolve.Request) (DailySnapshot, resolve.Meta, error) {
	snap := DailySnapshot{Date: req.Key.Date, Rows: []Row{}, Provider: p.Name(), CoveredMarkets: []string{"sz"}}
	ctx, fetched := resolve.WithFetchRecord(ctx)
	raw := sources.Cache()
	raw.Now = p.clock.Now
	get := raw.Getter(p.Name(), req.Key.Date, req.Settlement == resolve.Settled, p.get, func(body []byte) bool {
		rows, _, err := szseRows(body, req.Key.Date)
		return err == nil && len(rows) > 0
	})
	q := url.Values{"SHOWTYPE": {"JSON"}, "CATALOGID": {"1842_xxpl"}, "TABKEY": {"tab1"}, "txtStart": {req.Key.Date}, "txtEnd": {req.Key.Date}}
	pages := 1
	for page := 1; page <= min(pages, 10); page++ {
		if err := ctx.Err(); err != nil {
			return snap, resolve.Meta{}, err
		}
		q.Set("PAGENO", strconv.Itoa(page))
		body, err := get(ctx, "https://www.szse.cn/api/report/ShowReport/data?"+q.Encode(), "https://www.szse.cn/disclosure/supervision/dealinfo/index.html")
		if err != nil {
			return snap, resolve.Meta{}, err
		}
		rows, total, err := szseRows(body, req.Key.Date)
		if err != nil {
			return snap, resolve.Meta{}, err
		}
		if page == 1 {
			pages = max(1, total)
		}
		if pages > 1 && len(rows) == 0 {
			return snap, resolve.Meta{}, fmt.Errorf("szse-lhb missing page %d", page)
		}
		snap.Rows = append(snap.Rows, rows...)
	}
	if pages > 10 {
		return snap, resolve.Meta{}, fmt.Errorf("szse-lhb exceeds 10 pages: %d", pages)
	}
	snap.Rows = mergeRows(snap.Rows)
	return snap, resolve.Meta{Provider: p.Name(), FetchedAt: fetched.Latest(), Issues: []contract.Issue{{
		Code: "szse_only", Severity: contract.SeverityWarn, Detail: "备源仅覆盖深交所，买卖净额与占比未提供"}}}, nil
}

func szseRows(body []byte, day string) ([]Row, int, error) {
	root := gjson.ParseBytes(body)
	data := root.Get("0.data")
	if !gjson.ValidBytes(body) || !root.IsArray() || !data.IsArray() {
		return nil, 0, fmt.Errorf("invalid szse-lhb response")
	}
	rows := make([]Row, 0, len(data.Array()))
	for _, item := range data.Array() {
		code, kind, ok := contract.ClassifyCode("sz" + strings.TrimSpace(item.Get("zqdm").String()))
		if !ok || kind != contract.KindStock {
			continue
		}
		date := item.Get("dqrq").String()
		if date != day {
			return nil, 0, fmt.Errorf("szse-lhb date %q, expected %s", date, day)
		}
		amount := market.QuoteNumber(item.Get("cjje"))
		if amount != nil {
			*amount *= 1e8
		}
		rows = append(rows, Row{Code: code, Name: item.Get("zqjc").String(), TradeDate: date,
			Reason: strings.TrimSpace(item.Get("plyy").String()), DealAmt: amount})
	}
	return rows, int(root.Get("0.metadata.pagecount").Int()), nil
}

// mergeRows retains the largest single listing's amounts, never sums duplicate listings.
func mergeRows(rows []Row) []Row {
	out := make([]Row, 0, len(rows))
	indices := map[string]int{}
	reasons := map[string][]string{}
	for _, row := range rows {
		key := row.Code + "/" + row.TradeDate
		if row.Reason != "" && !slices.Contains(reasons[key], row.Reason) {
			reasons[key] = append(reasons[key], row.Reason)
		}
		if i, ok := indices[key]; ok {
			if dealSize(row) > dealSize(out[i]) {
				out[i] = row
			}
		} else {
			indices[key] = len(out)
			out = append(out, row)
		}
	}
	for key, i := range indices {
		out[i].Reason = strings.Join(reasons[key], "；")
	}
	return out
}

func dealSize(row Row) float64 {
	if row.DealAmt != nil {
		return *row.DealAmt
	}
	var n float64
	if row.BuyAmt != nil {
		n += *row.BuyAmt
	}
	if row.SellAmt != nil {
		n += *row.SellAmt
	}
	return n
}

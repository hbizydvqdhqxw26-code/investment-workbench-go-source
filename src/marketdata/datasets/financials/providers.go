package financials

import (
	"context"
	"errors"
	"fmt"
	"net/url"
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

// Eastmoney RPT_LICO_FN_CPD (ISNEW=1), verified response supplied by the M1 brief.
// This is a current snapshot: older days must come from stored snapshots.
type eastmoneyProvider struct {
	get   Getter
	clock resolve.Clock
}

func (eastmoneyProvider) Name() string { return SourceEastmoney }
func (eastmoneyProvider) Supports(req resolve.Request) (resolve.Capability, bool) {
	return resolve.Capability{Priority: 1, Timeout: 115 * time.Second, Pace: time.Second, OfflineCache: true}, req.Key.Subject == "" && req.LatestSession
}

var errPaginationShift = errors.New("eastmoney-yjbb pagination shifted")

func (p eastmoneyProvider) Fetch(ctx context.Context, req resolve.Request) (MarketSnapshot, resolve.Meta, error) {
	snap, meta, err := p.fetchPages(ctx, req, req.Settlement == resolve.Settled)
	if errors.Is(err, errPaginationShift) && req.Settlement == resolve.Settled && !resolve.Offline(ctx) {
		// A resumed prefix can predate the current report revision. Retry the
		// entire page set without reusing or overwriting that prefix.
		return p.fetchPages(ctx, req, false)
	}
	return snap, meta, err
}

func (p eastmoneyProvider) fetchPages(ctx context.Context, req resolve.Request, cachePages bool) (MarketSnapshot, resolve.Meta, error) {
	snap := MarketSnapshot{AsOf: req.Key.Date, Rows: []Row{}, Provider: p.Name()}
	ctx, fetched := resolve.WithFetchRecord(ctx)
	raw := sources.Cache()
	raw.Now = p.clock.Now
	const pageSize, maxPages = 500, 60
	pages, count := 1, 0
	page := 1
	get := raw.Getter(p.Name(), req.Key.Date, cachePages, p.get, func(body []byte) bool {
		_, _, err := validateFinancialPage(body, page, pages, count, pageSize, maxPages)
		return err == nil
	})
	q := url.Values{"sortColumns": {"SECURITY_CODE"}, "sortTypes": {"1"}, "pageSize": {strconv.Itoa(pageSize)}, "reportName": {"RPT_LICO_FN_CPD"},
		"columns": {"SECUCODE,SECURITY_CODE,SECURITY_NAME_ABBR,REPORTDATE,NOTICE_DATE,QDATE,PUBLISHNAME,BASIC_EPS,DEDUCT_BASIC_EPS,BPS,WEIGHTAVG_ROE,TOTAL_OPERATE_INCOME,YSTZ,YSHZ,PARENT_NETPROFIT,SJLTZ,SJLHZ,XSMLL,MGJYXJJE"},
		"filter":  {`(ISNEW="1")`}}
	indices := map[string]int{}
	// Deliberately serial: no fan-out against Eastmoney's shared risk controls.
	for ; page <= pages; page++ {
		if err := ctx.Err(); err != nil {
			return snap, resolve.Meta{}, err
		}
		q.Set("pageNumber", strconv.Itoa(page))
		body, err := get(ctx, "https://datacenter-web.eastmoney.com/api/data/v1/get?"+q.Encode(), "https://data.eastmoney.com/bbsj/")
		if err != nil {
			return snap, resolve.Meta{}, fmt.Errorf("eastmoney-yjbb page %d: %w", page, err)
		}
		if err := ctx.Err(); err != nil {
			return snap, resolve.Meta{}, err
		}
		totalPages, totalCount, err := validateFinancialPage(body, page, pages, count, pageSize, maxPages)
		if err != nil {
			return snap, resolve.Meta{}, err
		}
		pages, count = totalPages, totalCount
		rows, _, err := financialRows(body)
		if err != nil {
			return snap, resolve.Meta{}, fmt.Errorf("eastmoney-yjbb page %d: %w", page, err)
		}
		for _, row := range rows {
			if i, ok := indices[row.Code]; ok {
				if row.ReportDate > snap.Rows[i].ReportDate {
					snap.Rows[i] = row
				}
			} else {
				indices[row.Code] = len(snap.Rows)
				snap.Rows = append(snap.Rows, row)
			}
		}
	}
	return snap, resolve.Meta{Provider: p.Name(), FetchedAt: fetched.Latest()}, nil
}

func validateFinancialPage(body []byte, page, wantPages, wantCount, pageSize, maxPages int) (int, int, error) {
	root := gjson.ParseBytes(body)
	pagesField, countField, data := root.Get("result.pages"), root.Get("result.count"), root.Get("result.data")
	pages, count := int(pagesField.Int()), int(countField.Int())
	if !gjson.ValidBytes(body) || !data.IsArray() || root.Get("success").Type == gjson.False || pagesField.Type != gjson.Number || pages < 1 {
		return 0, 0, fmt.Errorf("eastmoney-yjbb invalid pagination at page %d", page)
	}
	if pages > maxPages {
		return 0, 0, fmt.Errorf("eastmoney-yjbb exceeds %d pages: %d", maxPages, pages)
	}
	if page > 1 && (pages != wantPages || count != wantCount) {
		return 0, 0, fmt.Errorf("%w at page %d (pages %d->%d, count %d->%d)", errPaginationShift, page, wantPages, pages, wantCount, count)
	}
	rows := int(data.Get("#").Int())
	if rows < 1 || rows > pageSize {
		return 0, 0, fmt.Errorf("eastmoney-yjbb invalid row count at page %d: %d", page, rows)
	}
	if countField.Exists() {
		if countField.Type != gjson.Number || count < 1 || count > maxPages*pageSize ||
			pages != (count+pageSize-1)/pageSize || rows != min(pageSize, count-(page-1)*pageSize) {
			return 0, 0, fmt.Errorf("eastmoney-yjbb inconsistent page %d: rows=%d pages=%d count=%d", page, rows, pages, count)
		}
	}
	return pages, count, nil
}

func financialRows(body []byte) ([]Row, int, error) {
	root := gjson.ParseBytes(body)
	data := root.Get("result.data")
	if !gjson.ValidBytes(body) || !data.IsArray() || root.Get("success").Raw == "false" {
		return nil, 0, fmt.Errorf("invalid eastmoney-yjbb response")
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
		reportDate, _, _ := strings.Cut(item.Get("REPORTDATE").String(), " ")
		noticeDate, _, _ := strings.Cut(item.Get("NOTICE_DATE").String(), " ")
		rows = append(rows, Row{Code: code, Name: item.Get("SECURITY_NAME_ABBR").String(),
			ReportDate: reportDate, NoticeDate: noticeDate, Quarter: item.Get("QDATE").String(), Industry: item.Get("PUBLISHNAME").String(),
			EPS: market.QuoteNumber(item.Get("BASIC_EPS")), DeductEPS: market.QuoteNumber(item.Get("DEDUCT_BASIC_EPS")),
			BPS: market.QuoteNumber(item.Get("BPS")), ROE: market.QuoteNumber(item.Get("WEIGHTAVG_ROE")),
			Revenue: market.QuoteNumber(item.Get("TOTAL_OPERATE_INCOME")), RevenueYoY: market.QuoteNumber(item.Get("YSTZ")), RevenueQoQ: market.QuoteNumber(item.Get("YSHZ")),
			NetProfit: market.QuoteNumber(item.Get("PARENT_NETPROFIT")), ProfitYoY: market.QuoteNumber(item.Get("SJLTZ")), ProfitQoQ: market.QuoteNumber(item.Get("SJLHZ")),
			GrossMargin: market.QuoteNumber(item.Get("XSMLL")), OpCashPerShare: market.QuoteNumber(item.Get("MGJYXJJE"))})
	}
	return rows, int(root.Get("result.pages").Int()), nil
}

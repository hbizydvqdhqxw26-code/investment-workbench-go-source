package capability

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

type StockFundamentalsInput struct {
	Code      string `json:"code" jsonschema:"Exact Shanghai Shenzhen or Beijing A-share code"`
	StartDate string `json:"start_date,omitempty" jsonschema:"First publication date YYYY-MM-DD; defaults to 180 days before as_of inclusive"`
	AsOf      string `json:"as_of,omitempty" jsonschema:"Last Shanghai publication date YYYY-MM-DD; defaults to today"`
}

type fundamentalProfile struct {
	Name         string `json:"name"`
	CompanyName  string `json:"company_name"`
	MainBusiness string `json:"main_business"`
	Industry     string `json:"industry"`
	Source       string `json:"source"`
	ObservedAt   string `json:"observed_at"`
}

type fundamentalFinancial struct {
	PeriodEnd        string   `json:"period_end"`
	ReportType       string   `json:"report_type"`
	Scope            string   `json:"scope"`
	PublishedDate    *string  `json:"published_date"`
	FilingURL        *string  `json:"filing_url"`
	FilingSource     string   `json:"filing_source,omitempty"`
	FilingDocumentID *string  `json:"filing_document_id,omitempty"`
	Source           string   `json:"source"`
	Revenue          *float64 `json:"operating_revenue"`
	ParentProfit     *float64 `json:"parent_net_profit"`
	AdjustedProfit   *float64 `json:"adjusted_parent_net_profit"`
	RevenueYoY       *float64 `json:"operating_revenue_yoy"`
	ProfitYoY        *float64 `json:"parent_net_profit_yoy"`
}

type fundamentalDocument struct {
	disclosureRow
	Source     string  `json:"source"`
	DocumentID *string `json:"document_id,omitempty"`
}

type fundamentalState struct {
	Code           string                `json:"code"`
	Company        *fundamentalProfile   `json:"company"`
	Financial      *fundamentalFinancial `json:"financial"`
	NotableNotices []fundamentalDocument `json:"notable_notices"`
	BrokerResearch []fundamentalDocument `json:"broker_research"`
}

type fundamentalDocumentScan struct {
	Source            string    `json:"source"`
	Pages             int       `json:"pages"`
	RowsScanned       int       `json:"rows_scanned"`
	SourceTotal       int       `json:"source_total"`
	Scope             string    `json:"scope"`
	Complete          bool      `json:"complete"`
	SummarySufficient bool      `json:"summary_sufficient,omitempty"`
	Error             string    `json:"error,omitempty"`
	FetchedAt         time.Time `json:"-"`
}

const fundamentalBrokerCount = 5

var fundamentalPeriodicFiling = regexp.MustCompile(`([0-9]{4})\s*年\s*(第一季度|第三季度|半年度|年度)报告$`)
var fundamentalYearFiling = regexp.MustCompile(`([0-9]{4})\s*年度报告$`)
var fundamentalFilingRevisionSuffix = regexp.MustCompile(`[（(](?:修订版|更正版)[）)]$`)

func StockFundamentals(ctx context.Context, in StockFundamentalsInput) (Packet, error) {
	now := resolve.SystemClock().Now()
	if code, err := market.DisclosureCode(in.Code); err == nil {
		in.Code = code
	}
	p := Packet{Projection: "stock_fundamentals"}
	return stockReplay(ctx, p, in, false, func() (Packet, error) {
		return stockFundamentals(ctx, nil, now, in)
	})
}

func stockFundamentals(ctx context.Context, client *http.Client, now time.Time, in StockFundamentalsInput) (Packet, error) {
	p := Packet{Layer: "live", Provider: text("巨潮资讯 / 东方财富 F10、公告与研报"), Projection: "stock_fundamentals",
		Params: map[string]any{"code": in.Code}, Errors: map[string]string{}, Status: "unavailable",
		Units: map[string]string{"operating_revenue": contract.UnitYuan, "parent_net_profit": contract.UnitYuan,
			"adjusted_parent_net_profit": contract.UnitYuan, "operating_revenue_yoy": contract.UnitPercent, "parent_net_profit_yoy": contract.UnitPercent}}
	code, err := market.DisclosureCode(in.Code)
	if err != nil {
		p.Errors["code"] = err.Error()
		return p, nil
	}
	today := now.In(market.TradingLocation).Format(time.DateOnly)
	in.AsOf = strings.TrimSpace(in.AsOf)
	if in.AsOf == "" {
		in.AsOf = today
	}
	in.StartDate = strings.TrimSpace(in.StartDate)
	var window market.ResearchWindow
	if in.StartDate == "" {
		window, err = market.NewResearchWindow(now, in.AsOf, 180)
	} else {
		window, err = reportQueryDates(now, in.StartDate, in.AsOf, 0)
	}
	if err != nil {
		p.Errors["dates"] = err.Error()
		return p, nil
	}
	p.Params = map[string]any{"code": code, "start_date": window.StartDate, "as_of": window.EndDate}
	p.Note = text("财务为东财 F10 当前标准化报表值，累计与单季不混接。公告和研报为公开元数据；机构预测为研报原字段，不能代替实绩。历史截止查询保留日期可验证的文档记录，不能还原源的历史版本。")
	sourceCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	var notices, research []fundamentalDocument
	var noticeScans []fundamentalDocumentScan
	var researchScan fundamentalDocumentScan
	var noticeErr, researchErr, profileErr, financeErr error
	var company, finance map[string]any
	var companyAt, financeAt time.Time
	var wg sync.WaitGroup
	wg.Go(func() {
		notices, noticeScans, noticeErr = scanFundamentalNotices(sourceCtx, client, code, window)
	})
	wg.Go(func() {
		research, researchScan, researchErr = scanFundamentalDocuments(sourceCtx, client, code, window, true)
	})
	if window.EndDate == today {
		wg.Go(func() {
			company, companyAt, profileErr = market.ReadStockF10(sourceCtx, client, code, market.EastmoneyF10Company)
		})
		wg.Go(func() {
			finance, financeAt, financeErr = market.ReadStockF10(sourceCtx, client, code, market.EastmoneyF10Financial)
		})
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return Packet{}, err
	}
	state := fundamentalState{Code: code, NotableNotices: []fundamentalDocument{}, BrokerResearch: []fundamentalDocument{}}
	gaps := []string{}
	recordGap := func(key, description string) {
		p.Errors[key] = description
		gaps = append(gaps, description)
	}
	latestDoc := ""
	if noticeErr != nil {
		recordGap("notices", noticeErr.Error())
	}
	if researchErr != nil {
		recordGap("research", researchErr.Error())
	} else if !researchScan.Complete && !researchScan.SummarySufficient {
		recordGap("research", researchScan.Source+"在检查页数内未穷尽，请按主题搜索所需资料。")
	}
	if window.EndDate != today {
		recordGap("historical_f10", "东财 F10 公司概况及财务指标只提供当前读取值，历史截止查询省略这两项。")
	} else {
		if profileErr != nil {
			recordGap("company", profileErr.Error())
		} else if company != nil {
			state.Company = &fundamentalProfile{
				Name: disclosureText(company, "SECURITY_NAME_ABBR"), CompanyName: disclosureText(company, "ORG_NAME"),
				MainBusiness: disclosureText(company, "MAIN_BUSINESS"), Industry: disclosureText(company, "CSRC_INDUSTRY_NAME"),
				Source: "东方财富 F10 公司概况", ObservedAt: companyAt.Format(time.DateTime),
			}
		}
		if financeErr != nil {
			recordGap("financial", financeErr.Error())
		} else if finance != nil {
			state.Financial = fundamentalFinancialRow(finance, notices, today)
			switch {
			case state.Financial == nil:
				recordGap("financial", "东财 F10 财务行缺少有效报告期、累计口径或确切指标。")
			case state.Financial.PublishedDate == nil:
				recordGap("financial_published_date", "未能用所查公告匹配最新财务报告的披露日期。")
			}
		}
	}
	for _, row := range notices {
		latestDoc = max(latestDoc, *row.PublishedDate)
		if row.Category != nil && len(state.NotableNotices) < 8 {
			state.NotableNotices = append(state.NotableNotices, row)
		}
	}
	seenBroker := map[string]bool{}
	var unattributedResearch []fundamentalDocument
	for _, row := range research {
		latestDoc = max(latestDoc, *row.PublishedDate)
		if row.Organization == nil {
			unattributedResearch = append(unattributedResearch, row)
			continue
		}
		key := *row.Organization
		if len(state.BrokerResearch) < fundamentalBrokerCount && !seenBroker[key] {
			seenBroker[key] = true
			state.BrokerResearch = append(state.BrokerResearch, row)
		}
	}
	state.BrokerResearch = append(state.BrokerResearch, unattributedResearch[:min(len(unattributedResearch), fundamentalBrokerCount-len(state.BrokerResearch))]...)
	sortFundamentalDocuments(state.BrokerResearch)
	noticePages, fetchedAt := 0, researchScan.FetchedAt
	for _, scan := range noticeScans {
		noticePages += scan.Pages
		if scan.FetchedAt.After(fetchedAt) {
			fetchedAt = scan.FetchedAt
		}
	}
	for _, at := range []time.Time{companyAt, financeAt} {
		if at.After(fetchedAt) {
			fetchedAt = at
		}
	}
	if !fetchedAt.IsZero() {
		p.FetchedAt = text(fetchedAt.Format(time.DateTime))
	}
	if state.Company != nil || state.Financial != nil {
		latestDoc = today
	}
	p.AsOf = text(latestDoc)
	switch {
	case state.Company == nil && state.Financial == nil && noticePages == 0 && researchScan.Pages == 0:
		return p, nil
	case len(gaps) > 0:
		p.Status = "partial"
	case state.Company == nil && state.Financial == nil && len(state.NotableNotices) == 0 && len(state.BrokerResearch) == 0:
		p.Status = "empty"
	default:
		p.Status = "ok"
	}
	p.Data = &Result{CurrentState: state, Evidence: map[string]any{"notices": noticeScans, "research": researchScan}, Gaps: gaps}
	return p, nil
}

func fundamentalFinancialRow(raw map[string]any, notices []fundamentalDocument, today string) *fundamentalFinancial {
	rawPeriod := disclosureText(raw, "REPORT_DATE")
	period, _, _ := strings.Cut(rawPeriod, " ")
	if !validDay(period) || period > today {
		return nil
	}
	kind := ""
	switch period[5:] {
	case "03-31":
		kind = "第一季度"
	case "06-30":
		kind = "半年度"
	case "09-30":
		kind = "第三季度"
	case "12-31":
		kind = "年度"
	default:
		return nil
	}
	finance := &fundamentalFinancial{PeriodEnd: period, ReportType: kind, Scope: "年初至报告期末累计",
		Source: "东方财富 F10 标准化财务指标", Revenue: fundamentalNumeric(raw["TOTAL_OPERATEINCOME"]),
		ParentProfit: fundamentalNumeric(raw["PARENT_NETPROFIT"]), AdjustedProfit: fundamentalNumeric(raw["KCFJCXSYJLR"]),
		RevenueYoY: fundamentalNumeric(raw["TOTALOPERATEREVETZ"]), ProfitYoY: fundamentalNumeric(raw["PARENTNETPROFITTZ"])}
	if finance.Revenue == nil && finance.ParentProfit == nil && finance.AdjustedProfit == nil {
		return nil
	}
	for _, row := range notices {
		year, filingKind := fundamentalFilingKind(row.Title)
		if year != period[:4] || filingKind != kind || *row.PublishedDate <= period {
			continue
		}
		if finance.PublishedDate == nil || row.Source == cninfoNoticeSource && finance.FilingSource != cninfoNoticeSource ||
			row.Source == finance.FilingSource && (*row.PublishedDate < *finance.PublishedDate || *row.PublishedDate == *finance.PublishedDate && finance.FilingURL == nil) {
			finance.PublishedDate, finance.FilingURL = row.PublishedDate, row.URL
			finance.FilingSource, finance.FilingDocumentID = row.Source, row.DocumentID
		}
	}
	return finance
}

func fundamentalFilingKind(title string) (year, kind string) {
	if match := fundamentalPeriodicFiling.FindStringSubmatch(title); match != nil {
		return match[1], match[2]
	}
	if match := fundamentalYearFiling.FindStringSubmatch(title); match != nil {
		return match[1], "年度"
	}
	return "", ""
}

func fundamentalNoticeCategory(title string) string {
	if _, kind := fundamentalFilingKind(fundamentalFilingRevisionSuffix.ReplaceAllString(title, "")); kind != "" ||
		strings.Contains(title, "业绩预告") || strings.Contains(title, "业绩快报") {
		return "财务披露"
	}
	for _, kind := range []struct{ category, keywords string }{
		{"经营事项", "重大合同|项目中标|收到中标通知|收购资产|投资设立|资产重组"},
		{"资本事项", "利润分配|分红方案|权益分派|股份回购|回购股份"},
		{"风险事项", "风险提示|异常波动|监管措施|立案调查|行政处罚"},
	} {
		for _, keyword := range strings.Split(kind.keywords, "|") {
			if strings.Contains(title, keyword) {
				return kind.category
			}
		}
	}
	return ""
}

func fundamentalNumeric(value any) *float64 {
	var number float64
	switch v := value.(type) {
	case float64:
		number = v
	case string:
		var err error
		number, err = strconv.ParseFloat(strings.TrimSpace(v), 64)
		if err != nil {
			return nil
		}
	default:
		return nil
	}
	if math.IsInf(number, 0) || math.IsNaN(number) {
		return nil
	}
	return &number
}

const cninfoNoticeSource = "巨潮资讯"

func scanFundamentalNotices(ctx context.Context, client *http.Client, code string, window market.ResearchWindow) ([]fundamentalDocument, []fundamentalDocumentScan, error) {
	primary := fundamentalDocumentScan{Source: cninfoNoticeSource, Scope: "请求窗口的公告标题、披露日期和链接"}
	page, err := market.ReadCNINFOStockNotices(ctx, client, code, window.StartDate, window.EndDate)
	var found []fundamentalDocument
	if err != nil {
		primary.Error = err.Error()
	} else {
		primary.Pages, primary.RowsScanned, primary.SourceTotal, primary.Complete = 1, len(page.Documents), page.Total, !page.More && len(page.Documents) == page.Total
		primary.FetchedAt = resolve.SystemClock().Now().In(market.TradingLocation)
		for _, doc := range page.Documents {
			found = append(found, fundamentalDocument{disclosureRow: disclosureRow{Code: code, Title: doc.Title, PublishedDate: text(doc.Date),
				ID: text(doc.DocumentID), URL: text(doc.URL), Category: text(fundamentalNoticeCategory(doc.Title))},
				Source: primary.Source, DocumentID: text(doc.DocumentID)})
		}
		if primary.Complete {
			sortFundamentalDocuments(found)
			return found, []fundamentalDocumentScan{primary}, nil
		}
	}
	fallbackRows, fallback, fallbackErr := scanFundamentalDocuments(ctx, client, code, window, false)
	seen := make(map[string]bool)
	noticeKey := func(row fundamentalDocument) string {
		return *row.PublishedDate + " " + strings.ReplaceAll(row.Title, "：", ":")
	}
	for _, row := range found {
		seen[noticeKey(row)] = true
	}
	for _, row := range fallbackRows {
		key := noticeKey(row)
		if !seen[key] {
			seen[key] = true
			found = append(found, row)
		}
	}
	sortFundamentalDocuments(found)
	if fallbackErr != nil {
		fallback.Error = fallbackErr.Error()
	}
	scans := []fundamentalDocumentScan{primary, fallback}
	if fallbackErr != nil {
		return found, scans, fmt.Errorf("巨潮资讯未覆盖完整请求窗口，%w", fallbackErr)
	}
	if !fallback.Complete {
		return found, scans, fmt.Errorf("巨潮资讯与东方财富公告在检查页数内未穷尽，请按主题搜索所需资料")
	}
	return found, scans, nil
}

func sortFundamentalDocuments(rows []fundamentalDocument) {
	sort.SliceStable(rows, func(i, j int) bool { return *rows[i].PublishedDate > *rows[j].PublishedDate })
}

func scanFundamentalDocuments(ctx context.Context, client *http.Client, code string, window market.ResearchWindow, research bool) ([]fundamentalDocument, fundamentalDocumentScan, error) {
	current := fundamentalDocumentScan{Source: "东方财富公告", Scope: "标题、日期和链接；源总数为该证券全部公告"}
	size, maxPages := 50, 4
	if research {
		current.Source, current.Scope = "东方财富研报", "标题、机构、评级和源预测字段；摘要优先取最近的不同机构"
		size, maxPages = 10, 2
	}
	var found []fundamentalDocument
	seen := make(map[string]bool)
	knownInstitutions := make(map[string]bool)
	orderOK, previousDate := true, "9999-12-31"
	skipped := 0
	for i := 1; i <= maxPages; i++ {
		var page market.DisclosurePage
		var err error
		if research {
			page, err = market.ReadStockResearchReports(ctx, client, code, window, i, size)
		} else {
			page, err = market.ReadStockNotices(ctx, client, []string{code}, i, size)
		}
		if err != nil {
			sortFundamentalDocuments(found)
			return found, current, fmt.Errorf("%s第 %d 页：%w", current.Source, i, err)
		}
		current.Pages, current.RowsScanned = i, current.RowsScanned+len(page.Rows)+page.OutsideWindow
		current.SourceTotal, current.FetchedAt = page.Total, page.FetchedAt
		skipped += page.OutsideWindow
		for _, raw := range page.Rows {
			row, rawDate, ok := disclosureItem(code, raw, research)
			published, _, dateOK := market.DisclosurePublicationDate(rawDate, page.FetchedAt)
			if !ok || !dateOK || row.Title == "" {
				skipped++
				orderOK = false
				continue
			}
			if previousDate < published {
				orderOK = false
			}
			previousDate = published
			key := published + " " + row.Title
			if row.ID != nil {
				key = *row.ID
			}
			if published < window.StartDate || published > window.EndDate || seen[key] {
				continue
			}
			seen[key], row.PublishedDate = true, text(published)
			if !research {
				row.Category = text(fundamentalNoticeCategory(row.Title))
			} else if row.Organization != nil {
				knownInstitutions[*row.Organization] = true
			}
			var documentID *string
			if row.ID != nil {
				documentID = text(market.EastmoneyStockDocumentID(*row.ID))
			}
			found = append(found, fundamentalDocument{disclosureRow: row, Source: current.Source, DocumentID: documentID})
		}
		if i*size >= current.SourceTotal || (!research && orderOK && previousDate < window.StartDate) {
			current.Complete = true
			break
		}
		if research && orderOK && skipped == 0 && len(knownInstitutions) >= fundamentalBrokerCount {
			current.SummarySufficient = true
			break
		}
	}
	sortFundamentalDocuments(found)
	if skipped != 0 {
		current.Complete = false
		return found, current, fmt.Errorf("%s有 %d 条记录未能核实证券、标题或请求窗口", current.Source, skipped)
	}
	return found, current, nil
}

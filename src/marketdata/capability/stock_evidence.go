package capability

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

const stockEvidenceTool = "stock_evidence_search"

type StockEvidenceInput struct {
	Code       string `json:"code,omitempty" jsonschema:"One A-share stock code for search, e.g. sh601188"`
	Query      string `json:"query,omitempty" jsonschema:"One literal Chinese or English search term"`
	StartDate  string `json:"start_date,omitempty" jsonschema:"Inclusive Shanghai disclosure date; defaults to the last 365 days"`
	EndDate    string `json:"end_date,omitempty" jsonschema:"Inclusive Shanghai disclosure date; defaults to today"`
	DocumentID string `json:"document_id,omitempty" jsonschema:"Read this document_id from a search hit instead of searching"`
	Page       int    `json:"page,omitempty" jsonschema:"Page to read. Prefer read_page in a search hit, or start at page 1"`
}

type stockEvidenceCoverage struct {
	NoticeSource       string `json:"announcement_source,omitempty"`
	NoticeCandidates   *int   `json:"notice_source_matches"`
	NoticeTitlesRead   int    `json:"notice_titles_scanned"`
	NoticeHasMore      bool   `json:"notice_has_more"`
	ReportScanned      int    `json:"research_titles_scanned"`
	ReportHasMore      bool   `json:"research_has_more"`
	NoticeBodiesRead   int    `json:"notice_bodies_scanned"`
	NoticeBodyFailures int    `json:"notice_bodies_unavailable"`
}

func StockEvidence(ctx context.Context, in StockEvidenceInput) (Packet, error) {
	in.Query, in.DocumentID = strings.TrimSpace(in.Query), strings.TrimSpace(in.DocumentID)
	if code, err := market.DisclosureCode(in.Code); err == nil {
		in.Code = code
	}
	if in.DocumentID != "" && in.Page == 0 {
		in.Page = 1
	}
	return stockReplay(ctx, Packet{Projection: stockEvidenceTool}, in, false, func() (Packet, error) {
		return stockEvidenceQuery(ctx, in)
	})
}

func stockEvidenceQuery(ctx context.Context, in StockEvidenceInput) (Packet, error) {
	p := Packet{Layer: "live", Projection: stockEvidenceTool,
		Provider: text("巨潮资讯 / 东方财富"), Params: map[string]any{}, Errors: map[string]string{}}
	if in.DocumentID != "" {
		if in.Query != "" {
			p.Status, p.Errors["query"] = "unavailable", "搜索和原文读取请分开调用"
			return p, nil
		}
		return readSelectedStockEvidence(ctx, p, in)
	}
	code, err := market.DisclosureCode(in.Code)
	if err != nil {
		p.Status, p.Errors["code"] = "unavailable", err.Error()
		return p, nil
	}
	if length := len([]rune(in.Query)); length < 1 || length > 80 {
		p.Status, p.Errors["query"] = "unavailable", "搜索关键词须为 1 至 80 个字符"
		return p, nil
	}
	now, end := resolve.SystemClock().Now(), strings.TrimSpace(in.EndDate)
	if end == "" {
		end = now.In(market.TradingLocation).Format(time.DateOnly)
	}
	var window market.ResearchWindow
	if start := strings.TrimSpace(in.StartDate); start != "" {
		window, err = reportQueryDates(now, start, end, 0)
	} else {
		window, err = market.NewResearchWindow(now, end, 365)
	}
	if err != nil {
		p.Status, p.Errors["window"] = "unavailable", err.Error()
		return p, nil
	}
	p.Params = map[string]any{"code": code, "query": in.Query, "start_date": window.StartDate, "end_date": window.EndDate}
	p.FetchedAt = text(now.In(market.TradingLocation).Format(contract.AsOfDateTimeLayout))
	p.Note = text("搜索返回资料入口。命中正文的 read_page 是定位页，可继续传 document_id 和 page 读取原文。")

	type searchResult struct {
		hits     []market.StockEvidenceDocument
		coverage stockEvidenceCoverage
		err      error
	}
	noticeResult := make(chan searchResult, 1)
	go func() {
		hits, coverage, err := searchNoticeEvidence(ctx, code, in.Query, window)
		noticeResult <- searchResult{hits, coverage, err}
	}()
	reports, reportCoverage, reportErr := searchResearchEvidence(ctx, code, in.Query, window)
	notices := <-noticeResult
	if ctx.Err() != nil {
		return Packet{}, ctx.Err()
	}
	if notices.err != nil {
		p.Errors["announcements"] = notices.err.Error()
	}
	if reportErr != nil {
		p.Errors["research"] = reportErr.Error()
	}
	coverage := notices.coverage
	coverage.ReportScanned, coverage.ReportHasMore = reportCoverage.ReportScanned, reportCoverage.ReportHasMore
	hits := append(notices.hits, reports...)
	if hits == nil {
		hits = []market.StockEvidenceDocument{}
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].Date > hits[j].Date })
	const maxHits = 20
	moreHits := len(hits) > maxHits
	if moreHits {
		hits = hits[:maxHits]
	}
	gaps := []string{"公告按关键词和有限的定期报告正文搜索；东方财富研报仅检索已取得的标题。零命中仅说明本次范围内未找到。"}
	if coverage.NoticeSource == "东方财富公告" {
		gaps = append(gaps, "巨潮公告查询未完成，使用东方财富公告目录和原件镜像补查。")
	}
	if coverage.NoticeHasMore || coverage.ReportHasMore {
		gaps = append(gaps, "来源还有未检查的列表记录。")
	}
	if coverage.NoticeBodyFailures != 0 {
		gaps = append(gaps, "有公告 PDF 的正文无法读取。")
	}
	if moreHits {
		gaps = append(gaps, "这里只显示最近 20 条命中，可缩短日期范围或细化关键词。")
	}
	switch {
	case len(hits) == 0 && notices.err != nil && reportErr != nil:
		p.Status = "unavailable"
		return p, nil
	case len(p.Errors) != 0 || coverage.NoticeBodyFailures != 0 || coverage.NoticeHasMore || coverage.ReportHasMore || moreHits:
		p.Status = "partial"
	case len(hits) == 0:
		p.Status = "empty"
	default:
		p.Status = "ok"
	}
	if len(hits) != 0 {
		p.AsOf = text(hits[0].Date)
	}
	p.Data = &Result{CurrentState: hits, Evidence: coverage, Gaps: gaps}
	return p, nil
}

func searchNoticeEvidence(ctx context.Context, code, query string, window market.ResearchWindow) ([]market.StockEvidenceDocument, stockEvidenceCoverage, error) {
	catalogCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	hits, periodic, coverage, err := searchCNINFOEvidence(catalogCtx, code, query, window)
	if err != nil {
		fallbackHits, fallbackReports, fallbackCoverage, fallbackErr := searchEastmoneyNotices(ctx, code, query, window)
		if fallbackErr == nil && len(hits) == 0 && len(periodic) == 0 {
			hits, periodic, coverage = fallbackHits, fallbackReports, fallbackCoverage
		}
		if fallbackErr != nil {
			err = errors.Join(err, fallbackErr)
		}
	}
	return searchNoticeBodies(ctx, hits, periodic, coverage, query, err)
}

func searchCNINFOEvidence(ctx context.Context, code, query string, window market.ResearchWindow) ([]market.StockEvidenceDocument, []market.StockEvidenceDocument, stockEvidenceCoverage, error) {
	coverage := stockEvidenceCoverage{NoticeSource: "巨潮资讯"}
	stock, err := market.ResolveCNINFOStock(ctx, nil, code)
	if err != nil {
		return nil, nil, coverage, err
	}
	type periodicResult struct {
		page market.StockEvidencePage
		err  error
	}
	periodicCh := make(chan periodicResult, 1)
	go func() {
		page, err := market.ReadCNINFOStockEvidence(ctx, nil, stock, window.StartDate, window.EndDate, "", true)
		periodicCh <- periodicResult{page, err}
	}()
	exact, searchErr := market.ReadCNINFOStockEvidence(ctx, nil, stock, window.StartDate, window.EndDate, query, false)
	var hits []market.StockEvidenceDocument
	if searchErr == nil {
		coverage.NoticeCandidates, coverage.NoticeHasMore = &exact.Total, exact.More
		for _, doc := range exact.Documents {
			doc.MatchedIn = "source_search"
			if evidenceContains(doc.Title, query) {
				doc.MatchedIn = "title"
			}
			hits = append(hits, doc)
		}
	}
	periodic := <-periodicCh
	coverage.NoticeHasMore = coverage.NoticeHasMore || periodic.page.More
	return hits, periodic.page.Documents, coverage, errors.Join(searchErr, periodic.err)
}

func searchEastmoneyNotices(ctx context.Context, code, query string, window market.ResearchWindow) ([]market.StockEvidenceDocument, []market.StockEvidenceDocument, stockEvidenceCoverage, error) {
	coverage := stockEvidenceCoverage{NoticeSource: "东方财富公告"}
	const pageSize = 50
	page, err := market.ReadStockNotices(ctx, nil, []string{code}, 1, pageSize)
	if err != nil {
		return nil, nil, coverage, fmt.Errorf("东方财富公告查询：%w", err)
	}
	coverage.NoticeHasMore = page.Total > pageSize
	var hits, periodic []market.StockEvidenceDocument
	for _, raw := range page.Rows {
		row, dateRaw, matches := disclosureItem(code, raw, false)
		date, _, dated := market.DisclosurePublicationDate(dateRaw, page.FetchedAt)
		if !matches || !dated || row.ID == nil || row.URL == nil || date < window.StartDate || date > window.EndDate {
			continue
		}
		coverage.NoticeTitlesRead++
		doc := market.StockEvidenceDocument{DocumentID: market.EastmoneyStockDocumentID(*row.ID), Title: row.Title,
			Date: date, Source: coverage.NoticeSource, URL: *row.URL}
		if evidenceContains(row.Title, query) {
			doc.MatchedIn = "title"
			hits = append(hits, doc)
		}
		if strings.HasSuffix(row.Title, "年度报告") || strings.HasSuffix(row.Title, "季度报告") {
			periodic = append(periodic, doc)
		}
	}
	return hits, periodic, coverage, nil
}

func searchNoticeBodies(ctx context.Context, hits, reports []market.StockEvidenceDocument, coverage stockEvidenceCoverage, query string, sourceErr error) ([]market.StockEvidenceDocument, stockEvidenceCoverage, error) {
	for _, doc := range hits {
		if doc.MatchedIn == "title" {
			return hits, coverage, sourceErr
		}
	}
	seen := make(map[string]int)
	for i, hit := range hits {
		if hit.DocumentID != "" {
			seen[hit.DocumentID] = i
		}
	}
	type bodyResult struct {
		doc market.StockEvidenceDocument
		err error
	}
	var pending []chan bodyResult
	for _, doc := range reports {
		if doc.DocumentID == "" || isReportCompanion(doc.Title) {
			continue
		}
		if len(pending) == 4 {
			break
		}
		ch := make(chan bodyResult, 1)
		pending = append(pending, ch)
		go func() {
			pages, _, err := market.ReadStockEvidencePages(ctx, nil, doc.DocumentID, 1, 0)
			for i, page := range pages {
				if evidenceContains(page, query) {
					doc.MatchedIn, doc.ReadPage = "body", i+1
					break
				}
			}
			ch <- bodyResult{doc, err}
		}()
	}
	for _, ch := range pending {
		body := <-ch
		if body.err != nil {
			coverage.NoticeBodyFailures++
			continue
		}
		coverage.NoticeBodiesRead++
		doc := body.doc
		if doc.ReadPage == 0 {
			continue
		}
		if idx, duplicate := seen[doc.DocumentID]; duplicate {
			hits[idx] = doc
		} else {
			seen[doc.DocumentID] = len(hits)
			hits = append(hits, doc)
		}
	}
	return hits, coverage, sourceErr
}

func isReportCompanion(title string) bool {
	for _, suffix := range []string{"摘要", "提示性公告", "审计报告", "说明会", "董事会"} {
		if strings.Contains(title, suffix) {
			return true
		}
	}
	return false
}

func searchResearchEvidence(ctx context.Context, code, query string, window market.ResearchWindow) ([]market.StockEvidenceDocument, stockEvidenceCoverage, error) {
	var hits []market.StockEvidenceDocument
	var coverage stockEvidenceCoverage
	const pageSize = 30
	page, err := market.ReadStockResearchReports(ctx, nil, code, window, 1, pageSize)
	if err != nil {
		return nil, coverage, err
	}
	coverage.ReportScanned, coverage.ReportHasMore = len(page.Rows), page.Total > pageSize
	for _, raw := range page.Rows {
		row, dateRaw, matches := disclosureItem(code, raw, true)
		if !matches || !evidenceContains(row.Title, query) || row.URL == nil {
			continue
		}
		date, _, ok := market.DisclosurePublicationDate(dateRaw, page.FetchedAt)
		if ok && row.ID != nil {
			hits = append(hits, market.StockEvidenceDocument{DocumentID: market.EastmoneyStockDocumentID(*row.ID), Title: row.Title,
				Date: date, Source: "东方财富研报", URL: *row.URL, MatchedIn: "title"})
		}
	}
	return hits, coverage, nil
}

func evidenceContains(content, keyword string) bool {
	// PDF extraction sometimes inserts whitespace within Chinese words.
	fold := func(s string) string {
		return strings.Map(func(r rune) rune {
			if unicode.IsSpace(r) {
				return -1
			}
			return unicode.ToLower(r)
		}, s)
	}
	return strings.Contains(fold(content), fold(keyword))
}

func readSelectedStockEvidence(ctx context.Context, p Packet, in StockEvidenceInput) (Packet, error) {
	page := in.Page
	if page == 0 {
		page = 1
	}
	p.Params = map[string]any{"document_id": in.DocumentID, "page": page}
	p.Note = text("以下为来源原文。模型应按需要读取后续页。")
	pages, sourceURL, err := market.ReadStockEvidencePages(ctx, nil, in.DocumentID, page, page)
	if err != nil {
		if ctx.Err() != nil {
			return Packet{}, ctx.Err()
		}
		p.Status, p.Errors["document"] = "unavailable", err.Error()
		p.Params["url"] = sourceURL
		return p, nil
	}
	content := strings.Join(pages, "\n")
	if content == "" {
		p.Status, p.Errors["document"] = "unavailable", fmt.Sprintf("第 %d 页未提取到文本，可打开原件核对扫描页。", page)
		p.Params["url"] = sourceURL
		return p, nil
	}
	now := resolve.SystemClock().Now().In(market.TradingLocation)
	p.FetchedAt = text(now.Format(contract.AsOfDateTimeLayout))
	p.Status = "ok"
	gaps := []string{}
	chars := []rune(content)
	const maxChars = 18000
	if len(chars) > maxChars {
		content = string(chars[:maxChars])
		p.Status = "partial"
		gaps = append(gaps, "当前原文页超出返回长度，只显示开头；可打开原件。")
	}
	p.Data = &Result{CurrentState: map[string]any{"url": sourceURL, "page": page, "text": content}, Gaps: gaps}
	return p, nil
}

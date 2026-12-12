package capability

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

type StockDisclosuresInput struct {
	Code  string `json:"code" jsonschema:"One Shanghai, Shenzhen or Beijing stock code, e.g. sh600519 or 600519.SH"`
	Page  int    `json:"page,omitempty" jsonschema:"Page number beginning at 1 (default 1)"`
	Limit int    `json:"limit,omitempty" jsonschema:"Rows per page, 1 to 10 (default 10)"`
}

type StockResearchReportsInput struct {
	StockDisclosuresInput
	Days      int    `json:"days,omitempty" jsonschema:"Inclusive calendar days 1 to 365, alternative to start_date"`
	StartDate string `json:"start_date,omitempty" jsonschema:"Inclusive Shanghai publication date YYYY-MM-DD; set end_date with it"`
	EndDate   string `json:"end_date,omitempty" jsonschema:"Inclusive Shanghai publication date YYYY-MM-DD; defaults to today only with days"`
}

type disclosureRow struct {
	Code          string           `json:"code"`
	Title         string           `json:"title"`
	PublishedDate *string          `json:"published_date"`
	ID            *string          `json:"id"`
	URL           *string          `json:"url"`
	Category      *string          `json:"category,omitempty"`
	Organization  *string          `json:"organization,omitempty"`
	Rating        *string          `json:"rating,omitempty"`
	Research      *researchDetails `json:"research,omitempty"`
}

type researchDetails struct {
	PreviousRating *string `json:"previous_rating"`
	RatingChange   any     `json:"rating_change"`
	EPSThisYear    any     `json:"eps_this_year"`
	EPSNextYear    any     `json:"eps_next_year"`
	PEThisYear     any     `json:"pe_this_year"`
	PENextYear     any     `json:"pe_next_year"`
	TargetHigh     any     `json:"target_high"`
	TargetLow      any     `json:"target_low"`
	Researcher     *string `json:"researcher"`
}

type disclosureEvidence struct {
	Total    int    `json:"total_rows"`
	Returned int    `json:"returned_rows"`
	HasMore  bool   `json:"has_more"`
	NextPage *int   `json:"next_page"`
	Endpoint string `json:"endpoint"`
}

func StockNotices(ctx context.Context, in StockDisclosuresInput) Packet {
	p, query := prepareDisclosures("stock_notices", in)
	if p.Status != "" {
		return p
	}
	packet, _ := stockReplay(ctx, p, query, false, func() (Packet, error) {
		result, err := market.ReadStockNotices(ctx, nil, []string{query.Code}, query.Page, query.Limit)
		return disclosurePacket(p, query, result, err, false), nil
	})
	return packet
}

func StockResearchReports(ctx context.Context, in StockResearchReportsInput) Packet {
	p, query := prepareDisclosures("stock_research_reports", in.StockDisclosuresInput)
	if p.Status != "" {
		return p
	}
	in.StartDate, in.EndDate = strings.TrimSpace(in.StartDate), strings.TrimSpace(in.EndDate)
	window, err := reportQueryDates(resolve.SystemClock().Now(), in.StartDate, in.EndDate, in.Days)
	coverage := &queryWindow{Requested: queryDates{in.StartDate, in.EndDate}}
	p.Params["window"] = coverage
	if err != nil {
		p.Status, p.Errors["window"] = "unavailable", err.Error()
		return p
	}
	coverage.Requested = queryDates{window.StartDate, window.EndDate}
	coverage.Page = &coverage.Requested
	if in.Days != 0 {
		p.Params["days"] = in.Days
	}
	p.Params["start_date"] = window.StartDate
	p.Params["end_date"] = window.EndDate
	in.StockDisclosuresInput = query
	packet, _ := stockReplay(ctx, p, in, false, func() (Packet, error) {
		result, err := market.ReadStockResearchReports(ctx, nil, query.Code, window, query.Page, query.Limit)
		return disclosurePacket(p, query, result, err, true), nil
	})
	return packet
}

func reportQueryDates(now time.Time, startDate, endDate string, days int) (market.ResearchWindow, error) {
	if startDate == "" && days != 0 {
		return market.NewResearchWindow(now, endDate, days)
	}
	if startDate == "" || endDate == "" || days != 0 {
		return market.ResearchWindow{}, fmt.Errorf("请提供 start_date 和 end_date，或明确提供 days")
	}
	start, err := time.Parse(time.DateOnly, startDate)
	if err != nil || startDate > endDate {
		return market.ResearchWindow{}, fmt.Errorf("start_date 须为不晚于 end_date 的 YYYY-MM-DD 日期")
	}
	end, err := time.Parse(time.DateOnly, endDate)
	if err != nil {
		return market.ResearchWindow{}, fmt.Errorf("end_date 须为 YYYY-MM-DD 日期")
	}
	return market.NewResearchWindow(now, endDate, int(end.Sub(start)/(24*time.Hour))+1)
}

func prepareDisclosures(projection string, in StockDisclosuresInput) (Packet, StockDisclosuresInput) {
	p := Packet{Layer: "live", Provider: text("东方财富"), Projection: projection,
		Params: map[string]any{}, Errors: map[string]string{}}
	var err error
	in.Code, err = market.DisclosureCode(in.Code)
	if err != nil {
		p.Status, p.Errors["code"] = "unavailable", err.Error()
		return p, in
	}
	if in.Limit == 0 {
		in.Limit = 10
	}
	if in.Page == 0 {
		in.Page = 1
	}
	if in.Limit < 1 || in.Limit > 10 || in.Page < 1 || in.Page > 100000 {
		p.Status, p.Errors["page"] = "unavailable", "limit 须在 1 至 10 之间，page 须在 1 至 100000 之间"
		return p, in
	}
	p.Params = map[string]any{"code": in.Code, "page": in.Page, "limit": in.Limit}
	return p, in
}

func disclosurePacket(p Packet, query StockDisclosuresInput, page market.DisclosurePage, err error, research bool) Packet {
	if err != nil {
		p.Status, p.Errors["eastmoney"] = "unavailable", err.Error()
		return p
	}
	p.FetchedAt = text(page.FetchedAt.Format(contract.AsOfDateTimeLayout))
	rows := make([]disclosureRow, 0, len(page.Rows))
	latest, note := "", "列表为东财在线查询时所见。as_of 为本页最新发布日期，列表内容及页序可能随源更新。"
	unknownDates := 0
	if research {
		p.Units = map[string]string{"target_high": "元", "target_low": "元"}
		note += "EPS、PE、目标价与评级变动保留研报源字段；EPS/PE 为机构预测，rating_change 为来源原始编码。"
	}
	for _, item := range page.Rows {
		row, dateRaw, matches := disclosureItem(query.Code, item, research)
		if !matches || row.Title == "" {
			continue
		}
		date, reason, ok := market.DisclosurePublicationDate(dateRaw, page.FetchedAt)
		if ok {
			row.PublishedDate = &date
			latest = max(latest, date)
		} else {
			unknownDates++
			note = contract.AsOfNote(note, dateRaw, reason)
		}
		rows = append(rows, row)
	}
	p.Note, p.AsOf = text(note), text(latest)
	p.Status = "ok"
	gaps := []string{}
	if page.OutsideWindow > 0 {
		message := fmt.Sprintf("本页有 %d 条研报的发布日期超出范围或无法验证", page.OutsideWindow)
		p.Errors["window_rows"] = message
		gaps = append(gaps, message)
	}
	if len(rows) != len(page.Rows) {
		message := fmt.Sprintf("本页有 %d 条缺少标题或未确认证券身份", len(page.Rows)-len(rows))
		p.Errors["rows"] = message
		gaps = append(gaps, message)
	}
	if unknownDates > 0 {
		message := fmt.Sprintf("本页有 %d 条公告的发布日期无法验证", unknownDates)
		p.Errors["published_date"] = message
		gaps = append(gaps, message)
	}
	if len(gaps) > 0 {
		if len(rows) == 0 {
			p.Status = "unavailable"
			return p
		}
		p.Status = "partial"
	} else if len(rows) == 0 {
		p.Status = "empty"
	}
	evidence := disclosureEvidence{Total: page.Total, Returned: len(rows), Endpoint: page.Endpoint}
	if query.Page*query.Limit < page.Total {
		next := query.Page + 1
		evidence.HasMore, evidence.NextPage = true, &next
	}
	if window, ok := p.Params["window"].(*queryWindow); ok {
		window.Rows = len(rows)
		for _, row := range rows {
			if row.PublishedDate != nil {
				window.observe(*row.PublishedDate)
			}
		}
		if evidence.NextPage != nil {
			window.ContinueWith = map[string]any{"page": *evidence.NextPage, "limit": query.Limit,
				"start_date": window.Requested.StartDate, "end_date": window.Requested.EndDate}
		}
		window.Complete = query.Page == 1 && !evidence.HasMore && p.Status != "partial"
	}
	p.Data = &Result{CurrentState: rows, Evidence: evidence, Gaps: gaps}
	return p
}

func disclosureItem(code string, item map[string]any, research bool) (disclosureRow, string, bool) {
	row := disclosureRow{Code: code, Title: disclosureText(item, "title")}
	if research {
		id := disclosureText(item, "infoCode")
		row.ID, row.URL = text(id), text(market.DisclosureDetailURL(code, id, true))
		row.Organization = text(disclosureText(item, "orgSName"))
		row.Rating = text(disclosureText(item, "emRatingName"))
		row.Research = &researchDetails{
			PreviousRating: text(disclosureText(item, "lastEmRatingName")),
			RatingChange:   disclosureScalar(item["ratingChange"]),
			EPSThisYear:    disclosureScalar(item["predictThisYearEps"]),
			EPSNextYear:    disclosureScalar(item["predictNextYearEps"]),
			PEThisYear:     disclosureScalar(item["predictThisYearPe"]),
			PENextYear:     disclosureScalar(item["predictNextYearPe"]),
			TargetHigh:     disclosureScalar(item["indvAimPriceT"]),
			TargetLow:      disclosureScalar(item["indvAimPriceL"]),
			Researcher:     text(disclosureText(item, "researcher")),
		}
		return row, disclosureText(item, "publishDate"), disclosureText(item, "stockCode") == code[2:]
	}
	id := disclosureText(item, "art_code")
	row.ID, row.URL = text(id), text(market.DisclosureDetailURL(code, id, false))
	columns, _ := item["columns"].([]any)
	if len(columns) > 0 {
		col, _ := columns[0].(map[string]any)
		row.Category = text(disclosureText(col, "column_name"))
	}
	codes, _ := item["codes"].([]any)
	for _, raw := range codes {
		security, _ := raw.(map[string]any)
		if disclosureText(security, "stock_code") == code[2:] {
			return row, disclosureText(item, "notice_date"), true
		}
	}
	return row, "", false
}

func disclosureText(item map[string]any, name string) string {
	value, _ := item[name].(string)
	return strings.TrimSpace(value)
}

func disclosureScalar(value any) any {
	switch value := value.(type) {
	case string:
		if strings.TrimSpace(value) != "" {
			return value
		}
	case float64:
		return value
	}
	return nil
}

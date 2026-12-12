package capability

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
)

const policyNewsProvider = "部委网站 / 本机政策归档"

type PolicyNewsArchiveInput struct {
	StartDate string `json:"start_date" jsonschema:"First publication date YYYY-MM-DD inclusive"`
	EndDate   string `json:"end_date" jsonschema:"Last publication date YYYY-MM-DD inclusive"`
	Source    string `json:"source,omitempty" jsonschema:"Exact archived source name"`
	Keyword   string `json:"keyword,omitempty" jsonschema:"Literal text to find in the title"`
	Limit     int    `json:"limit,omitempty" jsonschema:"Page size 1 to 50; default 30"`
	Cursor    string `json:"cursor,omitempty" jsonschema:"Pass the previous page next_cursor with the same filters"`
}

type policyNewsItem struct {
	ID        int64   `json:"id"`
	Title     string  `json:"title"`
	URL       string  `json:"url"`
	Date      string  `json:"date"`
	Source    string  `json:"source"`
	FetchedAt *string `json:"fetched_at"`
}

type policyNewsPage struct {
	TotalMatches  int     `json:"total_matches"`
	Returned      int     `json:"returned"`
	HasMore       bool    `json:"has_more"`
	NextCursor    *string `json:"next_cursor"`
	BodyAvailable bool    `json:"body_available"`
}

type policyNewsCursor struct {
	Query [sha256.Size]byte
	Date  string
	ID    int64
}

func (s AnomalySource) PolicyNewsArchive(ctx context.Context, in PolicyNewsArchiveInput) (Packet, error) {
	in.Source = strings.TrimSpace(in.Source)
	in.Keyword = strings.TrimSpace(in.Keyword)
	if in.Limit == 0 {
		in.Limit = 30
	}
	p := Packet{
		Layer: "frozen", Provider: text(policyNewsProvider), Projection: "policy_news_archive", Status: "unavailable",
		Params: map[string]any{"start_date": in.StartDate, "end_date": in.EndDate, "source": in.Source, "keyword": in.Keyword, "limit": in.Limit},
		Errors: map[string]string{},
		Note:   text("date 为来源标示的发布日期，仅到日。fetched_at 使用首次入库时点 created_at 并转为上海时间。归档可能含后续补采。"),
		Units:  map[string]string{"total_matches": contract.UnitRecord, "returned": contract.UnitRecord},
	}
	window := &queryWindow{Requested: queryDates{in.StartDate, in.EndDate}}
	p.Params["window"] = window
	switch {
	case !validDay(in.StartDate) || !validDay(in.EndDate) || in.EndDate < in.StartDate:
		p.Errors["date_range"] = "请填写按先后顺序排列的发布日期 YYYY-MM-DD"
	case in.Limit < 1 || in.Limit > 50:
		p.Errors["limit"] = "分页大小须为 1 到 50"
	}
	filter, _ := json.Marshal([4]string{in.StartDate, in.EndDate, in.Source, in.Keyword})
	queryKey := sha256.Sum256(filter)
	var cursor policyNewsCursor
	if in.Cursor != "" {
		raw, err := base64.RawURLEncoding.DecodeString(in.Cursor)
		if len(in.Cursor) > 1024 || err != nil || json.Unmarshal(raw, &cursor) != nil || cursor.Query != queryKey ||
			!validDay(cursor.Date) || cursor.Date < in.StartDate || cursor.Date > in.EndDate || cursor.ID < 1 {
			p.Errors["cursor"] = "请使用同一查询条件返回的 next_cursor"
		}
		p.Params["cursor"] = in.Cursor
	}
	if len(p.Errors) > 0 {
		return p, nil
	}
	window.Page = &window.Requested
	page, items, err := readPolicyNewsPage(ctx, s.HistoryDB, in, cursor)
	if err != nil {
		if ctx.Err() != nil {
			return Packet{}, ctx.Err()
		}
		p.Errors["policy_news"] = err.Error()
		return p, nil
	}
	page.Returned = len(items)
	window.Rows = len(items)
	p.Status = "ok"
	gaps := []string{"库内只保存标题和原文链接，正文不在归档。", "覆盖范围反映已入库的条目。历史当时的可见信息集未知。"}
	if len(items) == 0 {
		p.Status = "empty"
	}
	if page.HasMore {
		last := items[len(items)-1]
		raw, _ := json.Marshal(policyNewsCursor{Query: queryKey, Date: last.Date, ID: last.ID})
		page.NextCursor = text(base64.RawURLEncoding.EncodeToString(raw))
		window.ContinueWith = map[string]any{"cursor": *page.NextCursor, "limit": in.Limit}
	}
	for _, item := range items {
		window.observe(item.Date)
		if p.AsOf == nil {
			p.AsOf = text(item.Date)
		}
		if item.FetchedAt == nil {
			p.Status = "partial"
			p.Errors["fetched_at"] = "部分条目的首次入库时间无法识别"
		} else if p.FetchedAt == nil || *item.FetchedAt > *p.FetchedAt {
			p.FetchedAt = item.FetchedAt
		}
	}
	if p.Errors["fetched_at"] != "" {
		gaps = append(gaps, p.Errors["fetched_at"])
	}
	window.Complete = in.Cursor == "" && !page.HasMore && p.Status != "partial"
	p.Data = &Result{CurrentState: page, Process: items, Evidence: map[string]string{"table": "policy_news", "order": "date DESC, id DESC"}, Gaps: gaps}
	return p, nil
}

func readPolicyNewsPage(ctx context.Context, path string, in PolicyNewsArchiveInput, cursor policyNewsCursor) (policyNewsPage, []policyNewsItem, error) {
	var page policyNewsPage
	db, err := openArchiveSQLite(path)
	if err != nil {
		return page, nil, err
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return page, nil, err
	}
	defer tx.Rollback()
	filter := " FROM policy_news WHERE deleted_at IS NULL AND date BETWEEN ? AND ?"
	args := []any{in.StartDate, in.EndDate}
	if in.Source != "" {
		filter += " AND source = ?"
		args = append(args, in.Source)
	}
	if in.Keyword != "" {
		filter += " AND instr(title, ?) > 0"
		args = append(args, in.Keyword)
	}
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*)"+filter, args...).Scan(&page.TotalMatches); err != nil {
		return page, nil, err
	}
	if cursor.ID > 0 {
		filter += " AND (date, id) < (?, ?)"
		args = append(args, cursor.Date, cursor.ID)
	}
	const selectFields = "SELECT id, title, url, date, source, COALESCE(CAST(created_at AS TEXT), '')"
	rows, err := tx.QueryContext(ctx, selectFields+filter+" ORDER BY date DESC, id DESC LIMIT ?", append(args, in.Limit+1)...)
	if err != nil {
		return page, nil, err
	}
	defer rows.Close()
	items := make([]policyNewsItem, 0, in.Limit)
	for rows.Next() {
		if len(items) == in.Limit {
			page.HasMore = true
			break
		}
		var item policyNewsItem
		var createdAt string
		if err := rows.Scan(&item.ID, &item.Title, &item.URL, &item.Date, &item.Source, &createdAt); err != nil {
			return page, nil, err
		}
		if !validDay(item.Date) {
			return page, nil, fmt.Errorf("归档条目 %d 的发布日期无效", item.ID)
		}
		item.FetchedAt = policyNewsFetchedAt(createdAt)
		items = append(items, item)
	}
	return page, items, rows.Err()
}

func policyNewsFetchedAt(raw string) *string {
	if at, ok := normalizeArchiveTimestamp(raw, market.TradingLocation); ok {
		return &at
	}
	return nil
}

type policyNewsSourceCoverage struct {
	Name string `json:"name"`
	Rows int    `json:"policy_news_rows"`
}

type policyNewsCoverage struct {
	Sources          []policyNewsSourceCoverage `json:"sources"`
	Status           string                     `json:"status"`
	Tool             string                     `json:"tool"`
	Rows             *int                       `json:"policy_news_rows"`
	StartDate        *string                    `json:"start_date"`
	EndDate          *string                    `json:"end_date"`
	BodyAvailable    bool                       `json:"body_available"`
	CoverageComplete bool                       `json:"coverage_complete"`
}

func readPolicyNewsCoverage(ctx context.Context, path string) (policyNewsCoverage, error) {
	result := policyNewsCoverage{Status: "unconfigured", Tool: "policy_news_archive"}
	if path == "" {
		return result, nil
	}
	result.Status = "unavailable"
	db, err := openArchiveSQLite(path)
	if err != nil {
		return result, err
	}
	defer db.Close()
	result.Sources = []policyNewsSourceCoverage{}
	const query = `SELECT COALESCE(source, ''), COUNT(*), MIN(date), MAX(date)
		FROM policy_news WHERE deleted_at IS NULL GROUP BY COALESCE(source, '') ORDER BY COALESCE(source, '')`
	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	count := 0
	for rows.Next() {
		var source policyNewsSourceCoverage
		var first, last *string
		if err := rows.Scan(&source.Name, &source.Rows, &first, &last); err != nil {
			return result, err
		}
		count += source.Rows
		if first != nil && (result.StartDate == nil || *first < *result.StartDate) {
			result.StartDate = first
		}
		if last != nil && (result.EndDate == nil || *last > *result.EndDate) {
			result.EndDate = last
		}
		if source.Name != "" {
			result.Sources = append(result.Sources, source)
		}
	}
	if err := rows.Err(); err != nil {
		return result, err
	}
	result.Rows = &count
	result.Status = "ok"
	if count == 0 {
		result.Status = "empty"
	}
	return result, nil
}

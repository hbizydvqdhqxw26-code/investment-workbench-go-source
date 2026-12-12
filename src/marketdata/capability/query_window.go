package capability

import (
	"fmt"
	"time"
)

type queryDates struct {
	StartDate string `json:"start_date"`
	EndDate   string `json:"end_date"`
}

// queryWindow distinguishes dates queried from dates actually returned. Missing
// dates are unknown (null) for event lists without a daily observation schedule.
type queryWindow struct {
	Requested            queryDates     `json:"requested"`
	Page                 *queryDates    `json:"page"`
	Actual               *queryDates    `json:"actual"`
	Rows                 int            `json:"rows"`
	MissingDates         []string       `json:"missing_dates"`
	CalendarUnknownDates []string       `json:"calendar_unknown_dates,omitempty"`
	Complete             bool           `json:"complete"`
	ContinueWith         map[string]any `json:"continue_with"`
}

func (w *queryWindow) observe(date string) {
	if date == "" {
		return
	}
	if w.Actual == nil {
		w.Actual = &queryDates{date, date}
		return
	}
	w.Actual.StartDate = min(w.Actual.StartDate, date)
	w.Actual.EndDate = max(w.Actual.EndDate, date)
}

func (w *queryWindow) coversRequest() bool {
	return w.Page != nil && *w.Page == w.Requested && w.ContinueWith == nil
}

func historyPage(start, end, before string, pageDays, maxDays int, location *time.Location) (*queryWindow, error) {
	w := &queryWindow{Requested: queryDates{start, end}}
	first, firstErr := time.ParseInLocation(time.DateOnly, start, location)
	last, lastErr := time.ParseInLocation(time.DateOnly, end, location)
	if firstErr != nil || lastErr != nil || last.Before(first) {
		return w, fmt.Errorf("须提供有效的上海起止日期 YYYY-MM-DD，首尾包含")
	}
	if pageDays < 0 || pageDays > maxDays {
		return w, fmt.Errorf("page_days 须在 1 至 %d 之间", maxDays)
	}
	if before != "" {
		cursor, err := time.ParseInLocation(time.DateOnly, before, location)
		if err != nil || !cursor.After(first) {
			return w, fmt.Errorf("before 须为晚于 start_date 的排他日期 YYYY-MM-DD")
		}
		if !last.Before(cursor) {
			last = cursor.AddDate(0, 0, -1)
		}
	}
	if pageDays > 0 {
		if pageStart := last.AddDate(0, 0, 1-pageDays); pageStart.After(first) {
			first = pageStart
			w.ContinueWith = map[string]any{"before": first.Format(time.DateOnly), "page_days": pageDays}
		}
	} else if !last.Before(first.AddDate(0, 0, maxDays)) {
		return w, fmt.Errorf("单次查询最多 %d 天，长区间请指定 page_days", maxDays)
	}
	w.Page = &queryDates{first.Format(time.DateOnly), last.Format(time.DateOnly)}
	return w, nil
}

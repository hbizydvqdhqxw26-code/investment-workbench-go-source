package capability

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/anomaly"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/board"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

type DesktopStockChange struct {
	Time       string  `json:"time"`
	Code       string  `json:"code"`
	Name       string  `json:"name"`
	ChangeType int     `json:"change_type"`
	TypeName   string  `json:"type_name"`
	ChangePct  float64 `json:"change_pct"`
	Industry   string  `json:"industry,omitempty"`
	Concept    string  `json:"concept,omitempty"`
}

// desktopChanges 把异动数据集的 Change 换成桌面视图行（capability 不再经 data 层的 Hook 拿异动流）。
func desktopChanges(rows []anomaly.Change) []DesktopStockChange {
	out := make([]DesktopStockChange, 0, len(rows))
	for _, r := range rows {
		out = append(out, DesktopStockChange{Time: r.Time, Code: r.Code, Name: r.Name,
			ChangeType: r.ChangeType, TypeName: r.TypeName, ChangePct: r.ChangeRate, Industry: r.Industry, Concept: r.Concept})
	}
	return out
}

// sectorAnchorsFn 取财联社板块异动锚点并按板块名过滤（names 为空不过滤）；测试替换它模拟上游。
var sectorAnchorsFn = func(ctx context.Context, date string, names ...string) ([]DesktopSectorAnchor, error) {
	res, err := board.SectorAnchors(ctx, date)
	rows := make([]DesktopSectorAnchor, 0, len(res))
	for _, row := range res {
		matches := len(names) == 0
		for _, name := range names {
			if board.SameName(name, row.SymbolName) {
				matches = true
				break
			}
		}
		if !matches {
			continue
		}
		rows = append(rows, DesktopSectorAnchor{Code: row.SymbolCode, Name: row.SymbolName,
			ArticleID: row.ArticleID, Time: row.CTime, Direction: row.Float})
	}
	return rows, err
}

type DesktopSectorAnchor struct {
	Code      string `json:"symbol_code"`
	Name      string `json:"symbol_name"`
	ArticleID int    `json:"article_id"`
	Time      string `json:"time"`
	Direction string `json:"direction"`
	Title     string `json:"title,omitempty"`
	Brief     string `json:"brief,omitempty"`
}

type DesktopTelegraphRow struct {
	SourceID string
	Source   string
	Time     string
	Title    string
	Content  string
	URL      string
	IsRed    bool
	// BodyStatus 正文状态（complete / pending / unavailable），空按 complete。
	BodyStatus string
}

type DesktopBoardView struct {
	State                     map[string]any
	Provider, AsOf, FetchedAt string
	Errors                    map[string]string
	Empty                     bool
}

type boardResonanceRow struct {
	Board      string               `json:"board"`
	Total      int                  `json:"total"`
	Bullish    int                  `json:"bullish"`
	Bearish    int                  `json:"bearish"`
	Net        int                  `json:"net"`
	LatestTime string               `json:"latest_time"`
	TopStocks  []DesktopStockChange `json:"top_stocks"`
}

func (s AnomalySource) boardResonancePacket(ctx context.Context, in AnomalyInput) Packet {
	limit := min(in.Limit, 50)
	if limit <= 0 {
		limit = 20
	}
	clk := resolve.SystemClock().ForContext(ctx)
	day := normYMD10(in.Date)
	if day == "" {
		day = clk.Today()
	}
	p := Packet{Layer: resolve.LayerLive, Projection: "anomaly_process", Status: contract.StatusUnavailable,
		Params: map[string]any{"view": "board_resonance", "date": day, "limit": limit},
		Errors: map[string]string{}, Note: text("同一行业 5 分钟内至少 3 只不同个股聚合；total 为个股数，bullish、bearish 和 net 按异动条数计算。")}
	if !validDay(day) {
		p.Errors["date"] = "交易日须为 YYYY-MM-DD 或 YYYYMMDD"
		return p
	}
	rows := []boardResonanceRow{}
	anchors := []DesktopSectorAnchor{}
	gaps := []string{}
	covered, failed := 0, 0
	var found []DesktopSectorAnchor
	var anchorErr error
	var wg sync.WaitGroup
	if !resolve.Offline(ctx) {
		wg.Go(func() { found, anchorErr = sectorAnchorsFn(ctx, day) })
	}
	trading, known := clk.IsTradingDay(day)
	switch {
	case resolve.Offline(ctx) || day != clk.Today():
		changes, err := readBoardChanges(ctx, s.HistoryDB, day)
		if err != nil {
			failed++
			gaps = append(gaps, err.Error())
		} else {
			covered++
			rows = aggregateBoardChanges(changes, day)
			p.Layer = resolve.LayerFrozen
			p.Provider = text("stock_change_history")
		}
	case known && !trading || clk.PhaseAt(0) == resolve.PhaseBeforeOpen:
		gaps = append(gaps, "当日休市或尚未开盘")
		covered++
	default:
		env := anomaly.Changes(ctx, nil, 0, 200)
		if !env.HasValue() {
			failed++
			gaps = append(gaps, "东财个股异动不可用")
		} else {
			covered++
			if env.Status == contract.StatusStale {
				gaps = append(gaps, "东财个股异动为陈旧回退快照")
			}
			changes := desktopChanges(env.Value.Rows)
			rows = aggregateBoardChanges(changes, day)
			if len(changes) == 0 {
				gaps = append(gaps, "当日个股异动流为空")
			} else if len(rows) == 0 {
				gaps = append(gaps, "最近 200 条个股异动中没有符合共振条件的行业")
			}
		}
	}
	wg.Wait()
	switch {
	case resolve.Offline(ctx):
		gaps = append(gaps, "离线模式未请求财联社锚点")
	default:
		if anchorErr != nil {
			failed++
			gaps = append(gaps, "财联社板块锚点："+anchorErr.Error())
		} else {
			covered++
			anchors = anchorsForDay(found, day)
			if len(anchors) == 0 {
				gaps = append(gaps, "没有可确认日期的同日财联社板块锚点")
			}
		}
	}
	if covered == 0 {
		for i, gap := range gaps {
			p.Errors[fmt.Sprintf("source_%d", i+1)] = gap
		}
		return p
	}
	if p.Provider == nil {
		p.Provider = text("eastmoney-stock-changes + cls-sector-anchors")
	}
	p.Units = map[string]string{"total": contract.UnitHouse, "bullish": contract.UnitCall,
		"bearish": contract.UnitCall, "net": contract.UnitCall, "change_pct": contract.UnitPercent}
	p.AsOf = text(day)
	p.Status = contract.StatusOK
	if len(rows)+len(anchors) == 0 && failed == 0 {
		p.Status = contract.StatusEmpty
	} else if len(gaps) > 0 {
		p.Status = contract.StatusPartial
	}
	shownAnchors := anchors[:min(limit, len(anchors))]
	enrichSectorAnchors(ctx, s.HistoryDB, shownAnchors)
	p.Data = &Result{CurrentState: map[string]any{"board_resonance": rows[:min(limit, len(rows))],
		"sector_anchors": shownAnchors}, Gaps: gaps}
	return p
}

func readBoardChanges(ctx context.Context, path, day string) ([]DesktopStockChange, error) {
	db, err := openArchiveSQLite(path)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	rows, err := db.QueryContext(ctx, `SELECT change_time, stock_code, COALESCE(stock_name,''), change_type,
		COALESCE(type_name,''), COALESCE(change_rate,0), COALESCE(industry,''), COALESCE(concept,'')
		FROM stock_change_history WHERE change_date = ? ORDER BY change_time, id`, day)
	if err != nil {
		return nil, fmt.Errorf("stock_change_history: %w", err)
	}
	defer rows.Close()
	out := []DesktopStockChange{}
	for rows.Next() {
		var row DesktopStockChange
		if err := rows.Scan(&row.Time, &row.Code, &row.Name, &row.ChangeType, &row.TypeName, &row.ChangePct, &row.Industry, &row.Concept); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

func anchorsForDay(rows []DesktopSectorAnchor, day string) []DesktopSectorAnchor {
	out := make([]DesktopSectorAnchor, 0, len(rows))
	for _, row := range rows {
		if normYMD10(row.Time) != day || len(strings.TrimSpace(row.Time)) <= len(time.DateOnly) {
			continue
		}
		out = append(out, row)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Time > out[j].Time })
	return out
}

func aggregateBoardChanges(changes []DesktopStockChange, day string) []boardResonanceRow {
	type timed struct {
		DesktopStockChange
		seconds int
		used    bool
	}
	groups := map[string][]timed{}
	for _, row := range changes {
		board := strings.TrimSpace(row.Industry)
		at := normalizedTime(row.Time, day)
		if board == "" || row.Code == "" || at == nil || len(*at) != len(contract.AsOfDateTimeLayout) || normYMD10(*at) != day {
			continue
		}
		t, err := time.Parse(contract.AsOfDateTimeLayout, *at)
		if err == nil {
			row.Time = t.Format(time.TimeOnly)
			groups[board] = append(groups[board], timed{DesktopStockChange: row, seconds: t.Hour()*3600 + t.Minute()*60 + t.Second()})
		}
	}
	out := []boardResonanceRow{}
	for board, rows := range groups {
		sort.SliceStable(rows, func(i, j int) bool { return rows[i].seconds > rows[j].seconds })
		for i := range rows {
			if rows[i].used {
				continue
			}
			indices := []int{}
			codes := map[string]bool{}
			for j := i; j < len(rows) && rows[i].seconds-rows[j].seconds <= 5*60; j++ {
				if !rows[j].used {
					indices = append(indices, j)
					codes[contract.BareCode(rows[j].Code)] = true
				}
			}
			if len(codes) < 3 {
				rows[i].used = true
				continue
			}
			item := boardResonanceRow{Board: board, Total: len(codes), LatestTime: rows[i].Time}
			candidates := make([]DesktopStockChange, 0, len(indices))
			for _, j := range indices {
				rows[j].used = true
				row := rows[j].DesktopStockChange
				switch row.ChangeType {
				case 4, 16, 32, 64, 8193, 8201, 8202, 8207, 8209, 8211, 8213, 8215:
					item.Bullish++
				case 8, 128, 8194, 8203, 8204, 8208, 8210, 8212, 8214, 8216:
					item.Bearish++
				}
				candidates = append(candidates, row)
			}
			item.Net = item.Bullish - item.Bearish
			sort.SliceStable(candidates, func(i, j int) bool { return math.Abs(candidates[i].ChangePct) > math.Abs(candidates[j].ChangePct) })
			seen := map[string]bool{}
			for _, row := range candidates {
				key := contract.BareCode(row.Code)
				if !seen[key] {
					item.TopStocks = append(item.TopStocks, row)
					seen[key] = true
				}
				if len(item.TopStocks) == 5 {
					break
				}
			}
			out = append(out, item)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].LatestTime != out[j].LatestTime {
			return out[i].LatestTime > out[j].LatestTime
		}
		return out[i].Board < out[j].Board
	})
	return out
}

package capability

import (
	"context"
	"slices"
	"sort"
	"sync"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/pools"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

type rotationCounts struct {
	Name          string    `json:"name"`
	TotalZT       int       `json:"total_zt"`
	LatestCount   int       `json:"latest_count"`
	Daily         []int     `json:"daily"`
	DailySharePct []float64 `json:"daily_share_pct"`
}

type rotationTheme struct {
	rotationCounts
	PeakCount     int            `json:"peak_count"`
	PeakDate      string         `json:"peak_date"`
	DailyMaxBoard []int          `json:"daily_max_board"`
	LatestLeader  *poolBriefItem `json:"latest_leader,omitempty"`
}

func poolThemeSeriesPacket(ctx context.Context, p Packet, day string, days int) Packet {
	if days == 0 {
		days = 10
	}
	p.Params["days"] = days
	p.Units = map[string]string{"zt": contract.UnitHouse, "zb": contract.UnitHouse, "dt": contract.UnitHouse,
		"total_zt": contract.UnitHouse, "daily_share_pct": contract.UnitPercent, "max_board": contract.UnitCall}
	if days < 1 || days > 15 {
		p.Errors["days"] = "days 须为 1 至 15"
		return p
	}
	p.Note = text("题材沿用 by_theme 的首个涨停原因分组；每日占比以当日已返回涨停池为分母。")
	current := rotationSnapshot(ctx, day)
	if day == "" {
		day = normYMD10(current.Date)
	}
	p.Params["date"] = text(day)
	p.Provider, p.FetchedAt = text(current.Provider), normalizedTime(current.FetchedAt, "")
	dates := []string{day}
	gaps := []string{}
	if days > 1 && day != "" {
		var err error
		dates, err = resolve.SystemClock().ForContext(ctx).TradingDaysBack(day, days)
		if err != nil {
			gaps = append(gaps, err.Error())
			if len(dates) == 0 {
				dates = []string{day}
			}
		}
	}
	snapshots := make([]market.PoolSnapshot, 0, len(dates))
	slices.Reverse(dates)
	fetched := make([]market.PoolSnapshot, len(dates))
	var wg sync.WaitGroup
	slots := make(chan struct{}, 4)
	for i, d := range dates {
		if !validDay(d) {
			continue
		}
		if d == day {
			fetched[i] = current
			continue
		}
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			fetched[i] = rotationSnapshot(ctx, d)
		})
	}
	wg.Wait()
	for i, d := range dates {
		if !validDay(d) {
			continue
		}
		snap := fetched[i]
		if normYMD10(snap.Date) != d || snap.Status == contract.StatusUnavailable || snap.ZT == nil {
			gaps = append(gaps, d+" 涨停池不可用")
			continue
		}
		if snap.Status == contract.StatusPartial || snap.Status == contract.StatusStale || snap.ZB == nil || snap.DT == nil || snap.YZT == nil {
			gaps = append(gaps, d+" 四池覆盖不完整")
		}
		snap.Date = d
		snapshots = append(snapshots, snap)
	}
	if len(snapshots) == 0 && current.Status != contract.StatusEmpty {
		p.Errors["source"] = firstText(current.Note, "窗口内没有可用的四池快照")
		return p
	}
	switch {
	case len(snapshots) == 0:
		p.Status = contract.StatusEmpty
	case current.Status == contract.StatusStale:
		p.Status = contract.StatusStale
	case len(gaps) > 0:
		p.Status = contract.StatusPartial
	default:
		p.Status = contract.StatusOK
	}
	if len(snapshots) > 0 {
		p.AsOf = text(snapshots[len(snapshots)-1].Date)
	}
	p.Data = &Result{CurrentState: buildPoolThemeSeries(snapshots), Gaps: gaps}
	return p
}

func rotationSnapshot(ctx context.Context, day string) market.PoolSnapshot {
	if day != "" {
		if snap, ok := pools.SettledOn(ctx, day); ok {
			return snap
		}
		if resolve.Offline(ctx) {
			return market.PoolSnapshot{}
		}
	}
	return poolSnapshotFn(ctx, day)
}

func buildPoolThemeSeries(snapshots []market.PoolSnapshot) map[string]any {
	n := len(snapshots)
	dates := make([]string, n)
	totals := make([]map[string]any, n)
	themes := map[string]*rotationTheme{}
	industries := map[string]*rotationCounts{}
	for i, snap := range snapshots {
		dates[i] = snap.Date
		d := derivedOf(snap)
		maxBoard := snap.Counts.MaxBoard
		for _, r := range snap.ZT {
			if r.BoardCount != nil && *r.BoardCount > maxBoard {
				maxBoard = *r.BoardCount
			}
		}
		if d != nil {
			for _, b := range toPoolThemeBuckets(d.Themes, 1) {
				row := themes[b.Name]
				if row == nil {
					row = &rotationTheme{rotationCounts: rotationCounts{
						Name: b.Name, Daily: make([]int, n), DailySharePct: make([]float64, n),
					}, DailyMaxBoard: make([]int, n)}
					themes[b.Name] = row
				}
				row.TotalZT += b.Count
				row.Daily[i], row.DailySharePct[i], row.DailyMaxBoard[i] = b.Count, b.SharePct, b.MaxBoard
				if b.Count >= row.PeakCount {
					row.PeakCount, row.PeakDate = b.Count, snap.Date
				}
				if i == n-1 && len(b.Members) > 0 {
					leader := b.Members[0]
					row.LatestCount, row.LatestLeader = b.Count, &leader
				}
				maxBoard = max(maxBoard, b.MaxBoard)
			}
		}
		totals[i] = map[string]any{"date": snap.Date, "zt": len(snap.ZT), "max_board": maxBoard}
		for key, rows := range map[string][]market.PoolStock{"zb": snap.ZB, "dt": snap.DT} {
			totals[i][key] = nil
			if rows != nil {
				totals[i][key] = len(rows)
			}
		}
		if d != nil {
			for _, b := range toPoolIndustryBuckets(d.Industries, 0) {
				row := industries[b.Name]
				if row == nil {
					row = &rotationCounts{Name: b.Name, Daily: make([]int, n), DailySharePct: make([]float64, n)}
					industries[b.Name] = row
				}
				row.TotalZT += b.Count
				row.Daily[i], row.DailySharePct[i] = b.Count, b.SharePct
				if i == n-1 {
					row.LatestCount = b.Count
				}
			}
		}
	}
	themeRows := make([]*rotationTheme, 0, len(themes))
	for _, row := range themes {
		themeRows = append(themeRows, row)
	}
	industryRows := make([]*rotationCounts, 0, len(industries))
	for _, row := range industries {
		industryRows = append(industryRows, row)
	}
	before := func(a, b *rotationCounts) bool {
		if a.TotalZT != b.TotalZT {
			return a.TotalZT > b.TotalZT
		}
		if a.LatestCount != b.LatestCount {
			return a.LatestCount > b.LatestCount
		}
		return a.Name < b.Name
	}
	sort.Slice(themeRows, func(i, j int) bool { return before(&themeRows[i].rotationCounts, &themeRows[j].rotationCounts) })
	sort.Slice(industryRows, func(i, j int) bool { return before(industryRows[i], industryRows[j]) })

	// 保留窗口累计前 12 题材，同时把最新一日新爆发的前 5（且 >=2 只）题材并入，避免首日主线被多日累计截断。
	keptThemes := make([]*rotationTheme, 0, min(len(themeRows), 17))
	seenTheme := make(map[string]bool, 17)
	for _, row := range themeRows[:min(len(themeRows), 12)] {
		keptThemes = append(keptThemes, row)
		seenTheme[row.Name] = true
	}
	latestThemes := make([]*rotationTheme, 0, len(themeRows))
	for _, row := range themeRows {
		if row.LatestCount >= 2 {
			latestThemes = append(latestThemes, row)
		}
	}
	sort.Slice(latestThemes, func(i, j int) bool {
		if latestThemes[i].LatestCount != latestThemes[j].LatestCount {
			return latestThemes[i].LatestCount > latestThemes[j].LatestCount
		}
		return before(&latestThemes[i].rotationCounts, &latestThemes[j].rotationCounts)
	})
	for _, row := range latestThemes[:min(len(latestThemes), 5)] {
		if !seenTheme[row.Name] {
			keptThemes = append(keptThemes, row)
			seenTheme[row.Name] = true
		}
	}

	keptIndustries := make([]*rotationCounts, 0, min(len(industryRows), 13))
	seenInd := make(map[string]bool, 13)
	for _, row := range industryRows[:min(len(industryRows), 10)] {
		keptIndustries = append(keptIndustries, row)
		seenInd[row.Name] = true
	}
	latestInds := make([]*rotationCounts, 0, len(industryRows))
	for _, row := range industryRows {
		if row.LatestCount >= 2 {
			latestInds = append(latestInds, row)
		}
	}
	sort.Slice(latestInds, func(i, j int) bool {
		if latestInds[i].LatestCount != latestInds[j].LatestCount {
			return latestInds[i].LatestCount > latestInds[j].LatestCount
		}
		return before(latestInds[i], latestInds[j])
	})
	for _, row := range latestInds[:min(len(latestInds), 3)] {
		if !seenInd[row.Name] {
			keptIndustries = append(keptIndustries, row)
			seenInd[row.Name] = true
		}
	}

	return map[string]any{
		"dates": dates, "daily_totals": totals,
		"themes": keptThemes, "industries": keptIndustries,
	}
}

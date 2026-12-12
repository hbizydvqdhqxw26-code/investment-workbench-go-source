package product

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// 移交唯一写者之前，按域对照旧库（用户显式指定的 stock.db）与独立归档的采集水位：
// 各自的首末日期、最近若干天逐日行数，以及只有一边有数据的日子。两边都只读。

// CompareDay 某一天两边的行数。
type CompareDay struct {
	Date    string `json:"date"`
	Legacy  int64  `json:"legacy_rows"`
	Archive int64  `json:"archive_rows"`
}

// CompareTable 一张归档表的对照。
type CompareTable struct {
	LegacyStart  string       `json:"legacy_start,omitempty"`
	LegacyEnd    string       `json:"legacy_end,omitempty"`
	ArchiveStart string       `json:"archive_start,omitempty"`
	ArchiveEnd   string       `json:"archive_end,omitempty"`
	Days         []CompareDay `json:"days"`
	LegacyOnly   []string     `json:"legacy_only_dates"`
	ArchiveOnly  []string     `json:"archive_only_dates"`
	Gap          string       `json:"gap,omitempty"`
	// BySource 快讯按来源分列：桌面与独立产品各采哪几源不同时，合计行数对不上不代表漏采。
	BySource map[string]CompareTable `json:"by_source,omitempty"`
}

// CompareArchive 对照旧库与 dir 下的 archive.db 最近 days 个有数据的日期。
func CompareArchive(ctx context.Context, dir, source string, days int) (map[string]CompareTable, error) {
	result := make(map[string]CompareTable, len(archiveTables))
	archive := filepath.Join(dir, ArchiveName)
	if _, err := os.Stat(archive); err != nil {
		return result, fmt.Errorf("独立归档不存在：%w", err)
	}
	source, err := filepath.Abs(source)
	if err != nil {
		return result, err
	}
	snapshot, cleanup, err := copyArchiveSnapshot(ctx, source)
	if err != nil {
		return result, err
	}
	defer cleanup()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		return result, err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	for alias, path := range map[string]string{"legacy": snapshot, "archive": archive} {
		file := filepath.ToSlash(path)
		if !strings.HasPrefix(file, "/") {
			file = "/" + file
		}
		uri := (&url.URL{Scheme: "file", Path: file, RawQuery: "mode=ro"}).String()
		if _, err := db.ExecContext(ctx, "ATTACH DATABASE ? AS "+alias, uri); err != nil {
			return result, fmt.Errorf("打开 %s：%w", alias, err)
		}
	}
	for _, table := range archiveTables {
		cmp, err := compareTable(ctx, db, table, days, "")
		if err != nil {
			return result, fmt.Errorf("%s：%w", table.name, err)
		}
		if table.name == "telegraph_list" && cmp.Gap == "" {
			if cmp.BySource, err = compareSources(ctx, db, table, days); err != nil {
				return result, fmt.Errorf("%s：%w", table.name, err)
			}
		}
		result[table.name] = cmp
	}
	return result, nil
}

// compareSources 对两边出现过的每个来源各对照一次。
func compareSources(ctx context.Context, db *sql.DB, table archiveTable, days int) (map[string]CompareTable, error) {
	rows, err := db.QueryContext(ctx, "SELECT source FROM legacy."+table.name+" WHERE "+table.identity+
		" UNION SELECT source FROM archive."+table.name+" WHERE "+table.identity)
	if err != nil {
		return nil, err
	}
	var sources []string
	for rows.Next() {
		var source string
		if err := rows.Scan(&source); err != nil {
			rows.Close()
			return nil, err
		}
		sources = append(sources, source)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	out := make(map[string]CompareTable, len(sources))
	for _, source := range sources {
		cmp, err := compareTable(ctx, db, table, days, source)
		if err != nil {
			return nil, err
		}
		out[source] = cmp
	}
	return out, nil
}

// compareTable 对照一张表；source 非空时只算该来源的行。
func compareTable(ctx context.Context, db *sql.DB, table archiveTable, days int, source string) (CompareTable, error) {
	filter := table.identity
	var args []any
	if source != "" {
		filter += " AND source = ?"
		args = append(args, source)
	}
	cmp := CompareTable{Days: []CompareDay{}, LegacyOnly: []string{}, ArchiveOnly: []string{}}
	counts := map[string]*CompareDay{}
	var order []string
	for _, side := range []string{"legacy", "archive"} {
		var exists int
		if err := db.QueryRowContext(ctx, "SELECT count(*) FROM "+side+".sqlite_master WHERE type = 'table' AND name = ?", table.name).
			Scan(&exists); err != nil {
			return cmp, err
		}
		if exists == 0 {
			cmp.Gap = strings.TrimPrefix(cmp.Gap+"；"+side+" 没有该表", "；")
			continue
		}
		var start, end string
		bounds := "SELECT coalesce(min(" + table.date + "), ''), coalesce(max(" + table.date + "), '') FROM " + side + "." + table.name +
			" WHERE " + filter
		if err := db.QueryRowContext(ctx, bounds, args...).Scan(&start, &end); err != nil {
			return cmp, err
		}
		if side == "legacy" {
			cmp.LegacyStart, cmp.LegacyEnd = start, end
		} else {
			cmp.ArchiveStart, cmp.ArchiveEnd = start, end
		}
		rows, err := db.QueryContext(ctx, "SELECT "+table.date+" AS d, count(*) FROM "+side+"."+table.name+
			" WHERE "+filter+" AND ("+table.date+") IS NOT NULL GROUP BY d ORDER BY d DESC LIMIT ?", append(args, days)...)
		if err != nil {
			return cmp, err
		}
		for rows.Next() {
			var date string
			var n int64
			if err := rows.Scan(&date, &n); err != nil {
				rows.Close()
				return cmp, err
			}
			day, ok := counts[date]
			if !ok {
				day = &CompareDay{Date: date}
				counts[date] = day
				order = append(order, date)
			}
			if side == "legacy" {
				day.Legacy = n
			} else {
				day.Archive = n
			}
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			return cmp, err
		}
	}
	// 两边最近 days 天的并集按日期降序，只留最近 days 天。
	slices.Sort(order)
	slices.Reverse(order)
	if len(order) > days {
		order = order[:days]
	}
	for _, date := range order {
		day := *counts[date]
		cmp.Days = append(cmp.Days, day)
		switch {
		case day.Legacy > 0 && day.Archive == 0:
			cmp.LegacyOnly = append(cmp.LegacyOnly, date)
		case day.Archive > 0 && day.Legacy == 0:
			cmp.ArchiveOnly = append(cmp.ArchiveOnly, date)
		}
	}
	return cmp, nil
}

package capability

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/index"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"

	"gorm.io/gorm"
)

type dailyArchiveCoverage struct {
	Source     string `json:"source"`
	StartDate  string `json:"start_date"`
	EndDate    string `json:"end_date"`
	Samples    int    `json:"samples"`
	SampleUnit string `json:"sample_unit"`
}

func readDailyArchiveCoverage(ctx context.Context, path string) (stocks, indices []dailyArchiveCoverage, problems error) {
	stocks, indices = []dailyArchiveCoverage{}, []dailyArchiveCoverage{}
	if path == "" {
		return stocks, indices, nil
	}
	for _, name := range []string{path, filepath.Join(filepath.Dir(path), "tdx-daily.sqlite")} {
		if _, err := os.Stat(name); errors.Is(err, os.ErrNotExist) {
			continue
		}
		db, err := openArchiveSQLite(name)
		if err != nil {
			problems = errors.Join(problems, err)
			continue
		}
		for _, query := range []struct {
			table, date, where, provider string
			args                         []any
			dest                         *[]dailyArchiveCoverage
		}{
			{"tdx_daily_bars", "trade_date", "", "tdx-cache", nil, &stocks},
			{"tdx_index_daily", "trade_date", "", "tdx-index-cache", nil, &indices},
			{"resolve_records", "date", " WHERE dataset = ? AND finalized = 1", index.DatasetID, []any{index.DatasetID}, &indices},
		} {
			sample := dailyArchiveCoverage{Source: query.provider, SampleUnit: "security_day"}
			stmt := "SELECT COALESCE(MIN(" + query.date + "),''), COALESCE(MAX(" + query.date + "),''), COUNT(*) FROM " + query.table + query.where
			err := db.QueryRowContext(ctx, stmt, query.args...).Scan(&sample.StartDate, &sample.EndDate, &sample.Samples)
			if err != nil && !strings.Contains(err.Error(), "no such table") {
				problems = errors.Join(problems, err)
			}
			if err == nil && sample.Samples > 0 {
				*query.dest = append(*query.dest, sample)
			}
		}
		_ = db.Close()
	}
	dao, closeDB, err := OpenHistoryReadOnly(path)
	defer closeDB()
	if err != nil {
		return stocks, indices, problems
	}
	cache := resolve.RawCache{Store: resolve.NewReadOnlyGormStore(func() *gorm.DB { return dao })}
	for _, query := range []struct {
		index bool
		name  string
		dest  *[]dailyArchiveCoverage
	}{
		{false, "tdx-day-package", &stocks},
		{true, "tdx-index-day-package", &indices},
	} {
		dates, err := sources.ArchivedTDXDates(ctx, cache, query.index)
		if err != nil && !errors.Is(err, resolve.ErrNoStore) {
			problems = errors.Join(problems, err)
		}
		if len(dates) > 0 {
			*query.dest = append(*query.dest, dailyArchiveCoverage{
				Source: query.name, StartDate: dates[len(dates)-1], EndDate: dates[0],
				Samples: len(dates), SampleUnit: "package_day",
			})
		}
	}
	return stocks, indices, problems
}

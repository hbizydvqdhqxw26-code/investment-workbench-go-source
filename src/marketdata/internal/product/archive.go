package product

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/atomicfile"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/screener"
)

const (
	ArchiveName = "archive.db"
	BoardsName  = "dynamic-boards.json"
)

type archiveTable struct {
	name, columns, optional, date, schema, identity string
}

var archiveTables = []archiveTable{
	{"futures_position_daily", "variety contract trade_date source settle_price long_position long_change short_position short_change net_position index_close index_change basis main_observed first_seen_at updated_at index_source index_fetched_at",
		"index_source index_fetched_at", "trade_date", `variety TEXT, contract TEXT, trade_date TEXT, source TEXT, settle_price REAL,
		long_position INTEGER, long_change INTEGER, short_position INTEGER, short_change INTEGER, net_position INTEGER,
		index_close REAL, index_change REAL, basis REAL, main_observed INTEGER, first_seen_at TEXT, updated_at TEXT,
		index_source TEXT, index_fetched_at TEXT, UNIQUE(contract, trade_date)`,
		"contract <> '' AND trade_date = date(trade_date)"},
	{"fund_flow_daily", "board_type code name trade_date net_inflow last_snap_time complete updated_at",
		"updated_at", "trade_date", `board_type TEXT, code TEXT, name TEXT, trade_date TEXT, net_inflow INTEGER,
		last_snap_time TEXT, complete INTEGER, updated_at TEXT, UNIQUE(board_type, code, trade_date)`,
		"board_type IN ('industry','concept') AND code <> '' AND trade_date = date(trade_date)"},
	{"policy_news", "title url date source deleted_at created_at updated_at",
		"created_at updated_at", "date", `title TEXT, url TEXT UNIQUE, date TEXT, source TEXT, deleted_at TEXT,
		created_at TEXT, updated_at TEXT`, "url <> '' AND date = date(date)"},
	{"telegraph_list", "time data_time title content is_red url source source_id deleted_at created_at updated_at body_status",
		"created_at updated_at body_status",
		`COALESCE(
			date(data_time, '+8 hours'),
			CASE
				WHEN instr(data_time, ' +') >= 20 THEN date(substr(data_time, 1, 19) || substr(data_time, instr(data_time, ' +') + 1, 3) || ':' || substr(data_time, instr(data_time, ' +') + 4, 2), '+8 hours')
				WHEN instr(data_time, ' -') >= 20 THEN date(substr(data_time, 1, 19) || substr(data_time, instr(data_time, ' -') + 1, 3) || ':' || substr(data_time, instr(data_time, ' -') + 4, 2), '+8 hours')
			END,
			CASE WHEN length(time) >= 10 AND substr(time, 1, 10) = date(substr(time, 1, 10)) THEN substr(time, 1, 10) END
		)`,
		`time TEXT, data_time TEXT, title TEXT, content TEXT, is_red INTEGER, url TEXT, source TEXT, source_id TEXT,
		deleted_at TEXT, created_at TEXT, updated_at TEXT, body_status TEXT, UNIQUE(source, source_id)`,
		"source <> ''"},
	{"stock_change_history", "change_date change_time stock_code stock_name market change_type type_name volume price change_rate amount industry concept created_at",
		"market created_at", "change_date", `change_date TEXT, change_time TEXT, stock_code TEXT COLLATE NOCASE, stock_name TEXT,
		market INTEGER, change_type INTEGER, type_name TEXT, volume INTEGER, price REAL, change_rate REAL,
		amount REAL, industry TEXT, concept TEXT, created_at TEXT,
		UNIQUE(change_date, change_time, stock_code, change_type, volume, price, change_rate, amount)`,
		"change_date = date(change_date) AND change_time <> '' AND stock_code <> '' AND change_type IS NOT NULL AND volume IS NOT NULL AND price IS NOT NULL AND change_rate IS NOT NULL AND amount IS NOT NULL"},
}

func openWritableArchive(ctx context.Context, dir string) (*sql.DB, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	var db *sql.DB
	err := retryDatabaseBusy(ctx, func(ctx context.Context) error {
		var err error
		_, db, err = sqliteDB(ctx, filepath.Join(dir, ArchiveName), true)
		if err != nil {
			return err
		}
		if err := initArchive(ctx, db); err != nil {
			db.Close()
			return err
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("打开独立归档：%w", err)
	}
	return db, nil
}

func initArchive(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, table := range archiveTables {
		ddl := "CREATE TABLE IF NOT EXISTS " + table.name + " (id INTEGER PRIMARY KEY, " + table.schema + ")"
		if _, err := tx.ExecContext(ctx, ddl); err != nil {
			return err
		}
	}
	for _, ddl := range []string{
		jobsDDL,
		`CREATE INDEX IF NOT EXISTS archive_flow_date ON fund_flow_daily(trade_date)`,
		`CREATE INDEX IF NOT EXISTS archive_policy_date ON policy_news(date)`,
		`CREATE INDEX IF NOT EXISTS archive_telegraph_date ON telegraph_list(data_time)`,
		`CREATE INDEX IF NOT EXISTS archive_telegraph_source_id ON telegraph_list(source_id)`,
		`CREATE INDEX IF NOT EXISTS archive_anomaly_code_date ON stock_change_history(stock_code,change_date)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS archive_telegraph_legacy ON telegraph_list(
			COALESCE(source,''), COALESCE(data_time,''), COALESCE(time,''), COALESCE(title,''), COALESCE(content,''), COALESCE(url,''))
			WHERE source_id IS NULL`,
	} {
		if _, err := tx.ExecContext(ctx, ddl); err != nil {
			return err
		}
	}
	return tx.Commit()
}

type ArchiveImportReport struct {
	DryRun        bool                          `json:"dry_run"`
	Tables        map[string]ArchiveImportTable `json:"tables"`
	BoardsSeen    int                           `json:"boards_seen"`
	BoardsWritten int                           `json:"boards_written"`
	BoardsSkipped int                           `json:"boards_skipped"`
	Gaps          []string                      `json:"-"`
}

type ArchiveImportTable struct {
	Seen    int64  `json:"rows_seen"`
	Written int64  `json:"rows_written"`
	Skipped int64  `json:"rows_skipped"`
	Start   string `json:"start_date,omitempty"`
	End     string `json:"end_date,omitempty"`
}

// ImportArchive reads only the explicitly supplied inputs and writes to the standalone profile.
func ImportArchive(ctx context.Context, dir, source, boards string, dryRun bool) (ArchiveImportReport, error) {
	report := ArchiveImportReport{DryRun: dryRun, Tables: make(map[string]ArchiveImportTable), Gaps: []string{}}
	var boardBytes []byte
	if boards != "" {
		var err error
		boardBytes, err = os.ReadFile(boards)
		if err != nil {
			return report, err
		}
		var doc *screener.DynamicBoardsDocument[*screener.DynamicBoardState]
		if err := json.Unmarshal(boardBytes, &doc); err != nil || doc == nil || doc.Boards == nil {
			return report, errors.New("动态板块文件必须是含 boards 数组的 dynamic-boards.json")
		}
		report.BoardsSeen = len(doc.Boards)
	}
	source, err := filepath.Abs(source)
	if err != nil {
		return report, err
	}
	source, err = filepath.EvalSymlinks(source)
	if err != nil {
		return report, err
	}
	from, err := os.Stat(source)
	if err != nil {
		return report, err
	}
	if !from.Mode().IsRegular() {
		return report, errors.New("源 SQLite 必须是普通文件")
	}
	for _, name := range []string{DatabaseName, ArchiveName, BoardsName} {
		to, err := os.Stat(filepath.Join(dir, name))
		if err == nil && os.SameFile(from, to) {
			return report, errors.New("源 SQLite 与独立资料目录中的目标文件相同")
		}
	}
	snapshot, cleanup, err := copyArchiveSnapshot(ctx, source)
	if err != nil {
		return report, err
	}
	defer cleanup()

	var db *sql.DB
	if dryRun {
		db, err = sql.Open("sqlite", ":memory:")
		if err == nil {
			db.SetMaxOpenConns(1)
		}
	} else {
		db, err = openWritableArchive(ctx, dir)
	}
	if err != nil {
		return report, err
	}
	defer db.Close()
	file := filepath.ToSlash(snapshot)
	if !strings.HasPrefix(file, "/") {
		file = "/" + file
	}
	uri := (&url.URL{Scheme: "file", Path: file, RawQuery: "mode=ro"}).String()
	if _, err := db.ExecContext(ctx, "ATTACH DATABASE ? AS legacy", uri); err != nil {
		return report, fmt.Errorf("打开源库快照：%w", err)
	}
	for _, table := range archiveTables {
		row, gap, err := importArchiveTable(ctx, db, table, dryRun)
		if err != nil {
			return report, fmt.Errorf("%s：%w", table.name, err)
		}
		report.Tables[table.name] = row
		if gap != "" {
			report.Gaps = append(report.Gaps, table.name+"："+gap)
		}
	}
	if boardBytes != nil && !dryRun {
		err = importArchiveBoards(ctx, db, filepath.Join(dir, BoardsName), boardBytes, &report)
	}
	return report, err
}

func importArchiveTable(ctx context.Context, db *sql.DB, table archiveTable, dryRun bool) (ArchiveImportTable, string, error) {
	var row ArchiveImportTable
	cols, err := db.QueryContext(ctx, "SELECT name FROM pragma_table_info(?, 'legacy')", table.name)
	if err != nil {
		return row, "", err
	}
	available := make(map[string]bool)
	for cols.Next() {
		var name string
		if err := cols.Scan(&name); err != nil {
			cols.Close()
			return row, "", err
		}
		available[name] = true
	}
	if err := cols.Err(); err != nil {
		return row, "", err
	}
	if len(available) == 0 {
		return row, "源库没有该表", nil
	}
	var columns []string
	optional := strings.Fields(table.optional)
	for _, name := range strings.Fields(table.columns) {
		if available[name] {
			columns = append(columns, name)
			continue
		}
		if !slices.Contains(optional, name) {
			return row, "源库缺列 " + name, nil
		}
	}
	dateSQL := "SELECT count(*), count(CASE WHEN " + table.identity + " THEN 1 END), " +
		"coalesce(min(CASE WHEN " + table.identity + " THEN " + table.date + " END), ''), " +
		"coalesce(max(CASE WHEN " + table.identity + " THEN " + table.date + " END), '') FROM legacy." + table.name
	var eligible int64
	if err := db.QueryRowContext(ctx, dateSQL).Scan(&row.Seen, &eligible, &row.Start, &row.End); err != nil {
		return row, "", err
	}
	var gap string
	if eligible < row.Seen {
		row.Skipped = row.Seen - eligible
		gap = fmt.Sprintf("%d 行缺少有效归档身份或日期", row.Skipped)
	}
	if dryRun || eligible == 0 {
		return row, gap, nil
	}
	fields := strings.Join(columns, ", ")
	selection := fields
	if table.name == "telegraph_list" {
		selection = strings.ReplaceAll(selection, "source_id", "NULLIF(source_id,'')")
	}
	statement := "INSERT INTO " + table.name + " (" + fields + ") SELECT " + selection + " FROM legacy." + table.name +
		" WHERE " + table.identity + " ORDER BY rowid ON CONFLICT DO NOTHING"
	res, err := db.ExecContext(ctx, statement)
	if err != nil {
		return row, "", err
	}
	row.Written, err = res.RowsAffected()
	row.Skipped = row.Seen - row.Written
	return row, gap, err
}

func importArchiveBoards(ctx context.Context, db *sql.DB, path string, raw []byte, report *ArchiveImportReport) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	existing, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		if err := atomicfile.Write(path, bytes.NewReader(raw), 0o600); err != nil {
			return err
		}
		report.BoardsWritten = report.BoardsSeen
	case err != nil:
		return err
	default:
		report.BoardsSkipped = report.BoardsSeen
		if !bytes.Equal(existing, raw) {
			report.Gaps = append(report.Gaps, "独立目录已有不同的 dynamic-boards.json，保留现有板块文件")
		}
	}
	return tx.Commit()
}

// SQLite may update the original SHM even with mode=ro. Copy a stable generation
// of the database and its journal before letting SQLite attach the copy.
func copyArchiveSnapshot(ctx context.Context, source string) (string, func(), error) {
	dir, err := os.MkdirTemp("", "guanlan-archive-import-")
	if err != nil {
		return "", nil, err
	}
	cleanup := func() { os.RemoveAll(dir) }
	target := filepath.Join(dir, "snapshot.db")
	suffixes := []string{"", "-wal", "-journal"}
	for range 3 {
		first := make([]string, len(suffixes))
		for i, suffix := range suffixes {
			first[i], err = hashArchiveFile(ctx, source+suffix, target+suffix)
			if err != nil {
				cleanup()
				return "", nil, err
			}
		}
		stable := true
		for i, suffix := range suffixes {
			hash, err := hashArchiveFile(ctx, source+suffix, "")
			if err != nil {
				cleanup()
				return "", nil, err
			}
			stable = stable && hash == first[i]
		}
		if stable && first[0] != "" {
			return target, cleanup, nil
		}
	}
	cleanup()
	return "", nil, errors.New("源库正在变更，未取得一致快照，请稍后重试")
}

func hashArchiveFile(ctx context.Context, source, target string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	input, err := os.Open(source)
	if errors.Is(err, os.ErrNotExist) {
		if target != "" {
			if err := os.Remove(target); err != nil && !errors.Is(err, os.ErrNotExist) {
				return "", err
			}
		}
		return "", nil
	}
	if err != nil {
		return "", err
	}
	defer input.Close()
	hash := sha256.New()
	var writer io.Writer = hash
	if target != "" {
		output, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
		if err != nil {
			return "", err
		}
		defer output.Close()
		writer = io.MultiWriter(output, hash)
	}
	buf := make([]byte, 256*1024)
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		n, err := input.Read(buf)
		if _, writeErr := writer.Write(buf[:n]); writeErr != nil {
			return "", writeErr
		}
		if err == io.EOF {
			return string(hash.Sum(nil)), nil
		}
		if err != nil {
			return "", err
		}
	}
}

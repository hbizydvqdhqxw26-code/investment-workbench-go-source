package product

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/atomicfile"
)

// ExportManifest 写在导出目录的 manifest.json，说明这份可携带资料的来源版本与范围。
type ExportManifest struct {
	Product       string                        `json:"product"`
	Version       string                        `json:"version"`
	SchemaVersion int                           `json:"schema_version"`
	ExportedAt    string                        `json:"exported_at"`
	StartDate     string                        `json:"start_date,omitempty"`
	EndDate       string                        `json:"end_date,omitempty"`
	Tables        map[string]ArchiveImportTable `json:"tables"`
	Boards        bool                          `json:"dynamic_boards"`
	Restore       string                        `json:"restore"`
}

// ExportArchive 把独立归档按上海日期范围导出到 target 目录：archive.db（只含归档表，不含本机任务记录）、
// 可选的 dynamic-boards.json 与 manifest.json。target 不能已有这些文件。恢复用 data import。
func ExportArchive(ctx context.Context, db *sql.DB, boards, target, start, end, version, exportedAt string) (ExportManifest, error) {
	manifest := ExportManifest{
		Product: DirName, Version: version, SchemaVersion: SchemaVersion, ExportedAt: exportedAt,
		StartDate: start, EndDate: end, Tables: map[string]ArchiveImportTable{},
	}
	if db == nil {
		return manifest, errors.New("独立归档不存在或不可读")
	}
	target, err := filepath.Abs(target)
	if err != nil {
		return manifest, err
	}
	if err := os.MkdirAll(target, 0o700); err != nil {
		return manifest, err
	}
	for _, name := range []string{ArchiveName, BoardsName, "manifest.json"} {
		if _, err := os.Stat(filepath.Join(target, name)); err == nil {
			return manifest, fmt.Errorf("导出目录已有 %s，请换一个空目录", name)
		} else if !errors.Is(err, os.ErrNotExist) {
			return manifest, err
		}
	}
	tmp, err := os.CreateTemp(target, ".archive-export-*.db")
	if err != nil {
		return manifest, err
	}
	tmpPath := tmp.Name()
	tmp.Close()
	os.Remove(tmpPath)
	defer os.Remove(tmpPath)
	// VACUUM INTO 在一个读事务里取一致快照，采集进程同时写入也不会拿到半截数据。
	if _, err := db.ExecContext(ctx, "VACUUM INTO ?", tmpPath); err != nil {
		return manifest, fmt.Errorf("导出快照：%w", err)
	}
	out, err := sql.Open("sqlite", tmpPath)
	if err != nil {
		return manifest, err
	}
	err = trimExport(ctx, out, start, end, manifest.Tables)
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return manifest, err
	}
	var boardBytes []byte
	if boards != "" {
		if boardBytes, err = os.ReadFile(boards); err != nil && !errors.Is(err, os.ErrNotExist) {
			return manifest, err
		}
	}
	manifest.Boards = boardBytes != nil
	manifest.Restore = "guanlan-data data import --from-stock-db " + filepath.Join(target, ArchiveName)
	if manifest.Boards {
		manifest.Restore += " --boards-file " + filepath.Join(target, BoardsName)
	}
	raw, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return manifest, err
	}
	if err := os.Rename(tmpPath, filepath.Join(target, ArchiveName)); err != nil {
		return manifest, err
	}
	if manifest.Boards {
		if err := atomicfile.Write(filepath.Join(target, BoardsName), bytes.NewReader(boardBytes), 0o600); err != nil {
			return manifest, err
		}
	}
	return manifest, atomicfile.Write(filepath.Join(target, "manifest.json"), bytes.NewReader(append(raw, '\n')), 0o600)
}

func trimExport(ctx context.Context, db *sql.DB, start, end string, tables map[string]ArchiveImportTable) error {
	if _, err := db.ExecContext(ctx, "DROP TABLE IF EXISTS collect_jobs"); err != nil {
		return err
	}
	for _, table := range archiveTables {
		if start != "" || end != "" {
			lower, upper := start, end
			if lower == "" {
				lower = "0000-01-01"
			}
			if upper == "" {
				upper = "9999-12-31"
			}
			// 缺日期的行无法判断是否在范围内，按范围导出时不带。
			if _, err := db.ExecContext(ctx, "DELETE FROM "+table.name+" WHERE ("+table.date+") IS NULL OR ("+table.date+") NOT BETWEEN ? AND ?",
				lower, upper); err != nil {
				return fmt.Errorf("%s：%w", table.name, err)
			}
		}
		var row ArchiveImportTable
		if err := db.QueryRowContext(ctx, "SELECT count(*), coalesce(min("+table.date+"), ''), coalesce(max("+table.date+"), '') FROM "+table.name).
			Scan(&row.Seen, &row.Start, &row.End); err != nil {
			return fmt.Errorf("%s：%w", table.name, err)
		}
		row.Written = row.Seen
		tables[table.name] = row
	}
	_, err := db.ExecContext(ctx, "VACUUM")
	return err
}

package workflow

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/atomicfile"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"go-stock/backend/apppath"

	"github.com/google/uuid"
	_ "modernc.org/sqlite"
)

const scriptContract = "json-stdio-v1"

var fileID = regexp.MustCompile("^[a-z0-9][a-z0-9_-]{0,79}$")

// Store keeps authoritative records in files. SQLite only indexes records that can be read back.
type Store struct {
	root string
	db   *sql.DB
	now  func() time.Time
}

type indexEntry struct {
	kind, day, id, summary string
}

type scriptManifest struct {
	ID       string   `json:"id"`
	Language Language `json:"language"`
	Contract string   `json:"contract"`
	SHA256   string   `json:"sha256"`
}

// OpenStore rebuilds the index from files, including after an interrupted index update.
func OpenStore(ctx context.Context, root string, now func() time.Time) (*Store, error) {
	if root == "" {
		return nil, errors.New("workflow workspace is required")
	}
	if now == nil {
		now = resolve.SystemClock().Now
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", filepath.Join(root, "index.sqlite"))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &Store{root: root, db: db, now: now}
	if err := s.RebuildIndex(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) lock(ctx context.Context, fn func() error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return apppath.WithFileLock(filepath.Join(s.root, "index.sqlite"), func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		return fn()
	})
}

func validID(id string) bool {
	if !fileID.MatchString(id) {
		return false
	}
	switch id {
	case "con", "prn", "aux", "nul", "com0", "com1", "com2", "com3", "com4", "com5", "com6", "com7", "com8", "com9",
		"lpt0", "lpt1", "lpt2", "lpt3", "lpt4", "lpt5", "lpt6", "lpt7", "lpt8", "lpt9":
		return false
	}
	return true
}

func validateDay(day string) error {
	t, err := time.Parse(time.DateOnly, day)
	if err != nil || t.Format(time.DateOnly) != day {
		return fmt.Errorf("invalid workflow date %q", day)
	}
	return nil
}

func (s *Store) reviewPath(day string, paths ...string) string {
	return filepath.Join(append([]string{s.root, "reviews", day}, paths...)...)
}

func readJSON[T any](path string) (T, error) {
	var item T
	raw, err := os.ReadFile(path)
	if err != nil {
		return item, err
	}
	if err := json.Unmarshal(raw, &item); err != nil {
		return item, fmt.Errorf("%s: %w", path, err)
	}
	return item, nil
}

func writeJSON(path string, value any) error {
	raw, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	return atomicfile.Write(path, bytes.NewReader(append(raw, '\n')), 0o600)
}

const indexSchema = "CREATE TABLE IF NOT EXISTS workflow_index (" +
	"kind TEXT NOT NULL, day TEXT NOT NULL, id TEXT NOT NULL, summary TEXT NOT NULL, PRIMARY KEY(kind, day, id));" +
	"CREATE UNIQUE INDEX IF NOT EXISTS workflow_run_ids ON workflow_index(id) WHERE kind = 'run';"

const indexInsert = "INSERT INTO workflow_index(kind, day, id, summary) VALUES (?, ?, ?, ?)"

func (s *Store) RebuildIndex(ctx context.Context) error {
	return s.lock(ctx, func() error { return s.rebuildIndex(ctx) })
}

func (s *Store) rebuildIndex(ctx context.Context) error {
	err := func() error {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if _, err := tx.ExecContext(ctx, indexSchema); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM workflow_index"); err != nil {
			return err
		}
		err = filepath.WalkDir(s.root, func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.Type().IsRegular() && entry.Name() == "timeline.jsonl" {
				rel, err := filepath.Rel(s.root, path)
				if err != nil {
					return err
				}
				parts := strings.Split(filepath.ToSlash(rel), "/")
				if len(parts) == 3 && parts[0] == "reviews" {
					if err := validateDay(parts[1]); err != nil {
						return err
					}
					events, err := readTimeline(path, parts[1])
					if err != nil {
						return err
					}
					for _, event := range events {
						item := timelineIndex(event)
						if _, err := tx.ExecContext(ctx, indexInsert, item.kind, item.day, item.id, item.summary); err != nil {
							return err
						}
					}
					return nil
				}
			}
			item, err := s.readIndexEntry(path, entry, ctx)
			if err != nil || item == nil {
				return err
			}
			_, err = tx.ExecContext(ctx, indexInsert, item.kind, item.day, item.id, item.summary)
			return err
		})
		if err != nil {
			return err
		}
		return tx.Commit()
	}()
	if err == nil {
		_ = os.Remove(s.pendingIndexPath())
	}
	return err
}

func (s *Store) readIndexEntry(path string, entry fs.DirEntry, ctx context.Context) (*indexEntry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !entry.Type().IsRegular() {
		return nil, nil
	}
	rel, err := filepath.Rel(s.root, path)
	if err != nil {
		return nil, err
	}
	parts := strings.Split(filepath.ToSlash(rel), "/")
	name := entry.Name()
	switch {
	case len(parts) == 2 && parts[0] == "workflows" && strings.HasSuffix(name, ".json"):
		wf, err := readJSON[Workflow](path)
		if err != nil {
			return nil, err
		}
		if !validID(wf.ID) || wf.ID+".json" != name {
			return nil, fmt.Errorf("workflow ID does not match %s", rel)
		}
		return &indexEntry{kind: "workflow", id: wf.ID, summary: wf.Title}, nil
	case len(parts) == 2 && parts[0] == "scripts" && strings.HasSuffix(name, ".meta.json"):
		id := strings.TrimSuffix(name, ".meta.json")
		script, err := s.readScriptFile(id)
		if err != nil {
			return nil, err
		}
		return &indexEntry{kind: "script", id: id, summary: string(script.Language)}, nil
	case len(parts) >= 3 && parts[0] == "reviews":
		return s.reviewIndexEntry(path, parts)
	}
	return nil, nil
}

func (s *Store) reviewIndexEntry(path string, parts []string) (*indexEntry, error) {
	day := parts[1]
	switch {
	case len(parts) == 3 && parts[2] == "report.md":
		if err := validateDay(day); err != nil {
			return nil, err
		}
		return &indexEntry{kind: "report", day: day}, nil
	case len(parts) == 4 && parts[2] == "runs" && strings.HasSuffix(parts[3], ".json"):
		run, err := readJSON[Run](path)
		if err != nil {
			return nil, err
		}
		if err := validateDay(day); err != nil {
			return nil, err
		}
		if !validID(run.ID) || run.ID+".json" != parts[3] || run.Day != day {
			return nil, fmt.Errorf("run identity does not match %s", path)
		}
		return &indexEntry{kind: "run", day: day, id: run.ID, summary: string(run.Status)}, nil
	}
	return nil, nil
}

func (s *Store) pendingIndexPath() string {
	return filepath.Join(s.root, "index.pending")
}

func (s *Store) indexPending() (bool, error) {
	_, err := os.Stat(s.pendingIndexPath())
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

func (s *Store) ensureIndex(ctx context.Context) error {
	pending, err := s.indexPending()
	if err != nil || !pending {
		return err
	}
	return s.rebuildIndex(ctx)
}

// commitFile is called under the workspace lock. The marker covers process
// interruption between the file replacement and the derived index update.
func (s *Store) commitFile(ctx context.Context, entry indexEntry, write func() error) error {
	pending, err := s.indexPending()
	if err != nil {
		return err
	}
	if !pending {
		if err := atomicfile.Write(s.pendingIndexPath(), strings.NewReader(""), 0o600); err != nil {
			return err
		}
	}
	if err := write(); err != nil {
		return err
	}
	if !pending {
		_, err := s.db.ExecContext(context.WithoutCancel(ctx),
			indexInsert+" ON CONFLICT(kind, day, id) DO UPDATE SET summary=excluded.summary",
			entry.kind, entry.day, entry.id, entry.summary)
		if err == nil {
			_ = os.Remove(s.pendingIndexPath())
		}
	}
	// The file is committed. A failed index update is repaired before the next
	// indexed read and must not cause a caller to retry the file mutation.
	return nil
}

func (s *Store) workflowPath(id string) string {
	return filepath.Join(s.root, "workflows", id+".json")
}

func (s *Store) GetWorkflow(ctx context.Context, id string) (Workflow, error) {
	if !validID(id) {
		return Workflow{}, fmt.Errorf("invalid workflow ID %q", id)
	}
	var wf Workflow
	err := s.lock(ctx, func() error {
		var err error
		wf, err = readJSON[Workflow](s.workflowPath(id))
		return err
	})
	return wf, err
}

func (s *Store) ListWorkflows(ctx context.Context) ([]Workflow, error) {
	workflows := []Workflow{}
	err := s.lock(ctx, func() error {
		if err := s.ensureIndex(ctx); err != nil {
			return err
		}
		rows, err := s.db.QueryContext(ctx, "SELECT id FROM workflow_index WHERE kind = 'workflow' ORDER BY id")
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				return err
			}
			if !validID(id) {
				return fmt.Errorf("invalid indexed workflow ID %q", id)
			}
			wf, err := readJSON[Workflow](s.workflowPath(id))
			if err != nil {
				return err
			}
			workflows = append(workflows, wf)
		}
		return rows.Err()
	})
	return workflows, err
}

func (s *Store) SaveWorkflow(ctx context.Context, wf Workflow) error {
	if !validID(wf.ID) || strings.TrimSpace(wf.Title) == "" {
		return errors.New("workflow requires a valid ID and a title")
	}
	return s.lock(ctx, func() error { return s.writeWorkflow(ctx, wf) })
}

func (s *Store) writeWorkflow(ctx context.Context, wf Workflow) error {
	return s.commitFile(ctx, indexEntry{kind: "workflow", id: wf.ID, summary: wf.Title},
		func() error { return writeJSON(s.workflowPath(wf.ID), wf) })
}

func (s *Store) GetRun(ctx context.Context, id string) (Run, error) {
	if !validID(id) {
		return Run{}, fmt.Errorf("invalid run ID %q", id)
	}
	var run Run
	err := s.lock(ctx, func() error {
		if err := s.ensureIndex(ctx); err != nil {
			return err
		}
		var day string
		err := s.db.QueryRowContext(ctx, "SELECT day FROM workflow_index WHERE kind = 'run' AND id = ?", id).Scan(&day)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("run %q: %w", id, fs.ErrNotExist)
		}
		if err != nil {
			return err
		}
		if err := validateDay(day); err != nil {
			return err
		}
		run, err = readJSON[Run](s.reviewPath(day, "runs", id+".json"))
		return err
	})
	return run, err
}

func (s *Store) saveRun(ctx context.Context, run Run) error {
	if !validID(run.ID) {
		return fmt.Errorf("invalid run ID %q", run.ID)
	}
	if err := validateDay(run.Day); err != nil {
		return err
	}
	return s.lock(ctx, func() error {
		return s.writeRun(ctx, run)
	})
}

func (s *Store) writeRun(ctx context.Context, run Run) error {
	return s.commitFile(ctx, indexEntry{kind: "run", day: run.Day, id: run.ID, summary: string(run.Status)},
		func() error { return writeJSON(s.reviewPath(run.Day, "runs", run.ID+".json"), run) })
}

// RecoverInterruptedRuns is for startup of the exclusive desktop runner,
// before it starts new runs. Ordinary readers never infer state about workers.
func (s *Store) RecoverInterruptedRuns(ctx context.Context) error {
	return s.lock(ctx, func() error {
		if err := s.ensureIndex(ctx); err != nil {
			return err
		}
		paths, err := s.interruptedRunPaths(ctx)
		if err != nil {
			return err
		}
		now := s.now().In(market.TradingLocation)
		for _, path := range paths {
			run, err := readJSON[Run](path)
			if err != nil {
				return err
			}
			if run.Status != RunRunning {
				continue
			}
			run.Status = RunFailed
			run.FinishedAt = &now
			run.Error = "desktop exited before the run finished"
			if err := s.writeRun(ctx, run); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Store) interruptedRunPaths(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx,
		"SELECT day, id FROM workflow_index WHERE kind = 'run' AND summary = ? ORDER BY day, id", RunRunning)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var paths []string
	for rows.Next() {
		var day, id string
		if err := rows.Scan(&day, &id); err != nil {
			return nil, err
		}
		if err := validateDay(day); err != nil {
			return nil, err
		}
		if !validID(id) {
			return nil, fmt.Errorf("invalid indexed run ID %q", id)
		}
		paths = append(paths, s.reviewPath(day, "runs", id+".json"))
	}
	return paths, rows.Err()
}

func (s *Store) GetDailyReviewDoc(ctx context.Context, day string) (string, error) {
	if err := validateDay(day); err != nil {
		return "", err
	}
	var raw []byte
	err := s.lock(ctx, func() error {
		var err error
		raw, err = os.ReadFile(s.reviewPath(day, "report.md"))
		return err
	})
	return string(raw), err
}

func (s *Store) saveReport(ctx context.Context, day, report string) error {
	if err := validateDay(day); err != nil {
		return err
	}
	return s.lock(ctx, func() error {
		return s.commitFile(ctx, indexEntry{kind: "report", day: day}, func() error {
			return atomicfile.Write(s.reviewPath(day, "report.md"), strings.NewReader(report), 0o600)
		})
	})
}

func extension(language Language) (string, error) {
	switch language {
	case LanguageNode:
		return ".mjs", nil
	case LanguagePython:
		return ".py", nil
	default:
		return "", fmt.Errorf("unsupported workflow script language %q", language)
	}
}

func hashScript(body string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(body))) }

func (s *Store) scriptPath(id, ext string) string {
	return filepath.Join(s.root, "scripts", id+ext)
}

func (s *Store) readScriptFile(id string) (Script, error) {
	if !validID(id) {
		return Script{}, fmt.Errorf("invalid script ID %q", id)
	}
	meta, err := readJSON[scriptManifest](s.scriptPath(id, ".meta.json"))
	if err != nil {
		return Script{}, err
	}
	ext, err := extension(meta.Language)
	if err != nil {
		return Script{}, err
	}
	path := s.scriptPath(id, ext)
	raw, err := os.ReadFile(path)
	if err != nil {
		return Script{}, err
	}
	if meta.ID != id || meta.Contract != scriptContract || meta.SHA256 != hashScript(string(raw)) {
		return Script{}, fmt.Errorf("script manifest does not match %s", path)
	}
	return Script{ID: id, Language: meta.Language, Body: string(raw)}, nil
}

func (s *Store) readScript(ctx context.Context, id string) (Script, error) {
	var item Script
	err := s.lock(ctx, func() error {
		var err error
		item, err = s.readScriptFile(id)
		return err
	})
	return item, err
}

func (s *Store) writeScript(ctx context.Context, script Script) error {
	if !validID(script.ID) || strings.TrimSpace(script.Body) == "" {
		return errors.New("script requires a valid ID and a body")
	}
	ext, err := extension(script.Language)
	if err != nil {
		return err
	}
	metaPath := s.scriptPath(script.ID, ".meta.json")
	existing, err := readJSON[scriptManifest](metaPath)
	meta := scriptManifest{ID: script.ID, Language: script.Language, Contract: scriptContract, SHA256: hashScript(script.Body)}
	if err == nil && existing != meta {
		return fmt.Errorf("script ID %q is already in use", script.ID)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return s.commitFile(ctx, indexEntry{kind: "script", id: script.ID, summary: string(script.Language)}, func() error {
		if err := atomicfile.Write(s.scriptPath(script.ID, ext), strings.NewReader(script.Body), 0o600); err != nil {
			return err
		}
		return writeJSON(metaPath, meta)
	})
}

func newID() string { return uuid.NewString() }

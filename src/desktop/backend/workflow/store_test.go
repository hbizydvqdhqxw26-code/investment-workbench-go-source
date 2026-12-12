package workflow

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
)

func fixedClock() time.Time {
	return time.Date(2026, time.November, 26, 2, 30, 12, 0, time.UTC)
}

func openTestStore(t *testing.T, root string) *Store {
	t.Helper()
	s, err := OpenStore(context.Background(), root, fixedClock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestStoreRebuildFromFiles(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	s := openTestStore(t, root)
	wf := Workflow{ID: "review", Title: "复盘", Nodes: []Node{{ID: "start", Kind: NodeTrigger}}}
	if err := s.SaveWorkflow(ctx, wf); err != nil {
		t.Fatal(err)
	}
	script := Script{ID: "calc", Language: LanguageNode, Body: "console.log('{}')"}
	if err := s.lock(ctx, func() error { return s.writeScript(ctx, script) }); err != nil {
		t.Fatal(err)
	}
	run := Run{ID: "first", Day: "2026-11-26", WorkflowID: "review", Status: RunSucceeded}
	if err := s.saveRun(ctx, run); err != nil {
		t.Fatal(err)
	}
	if err := s.saveReport(ctx, run.Day, "# 精确复盘\n"); err != nil {
		t.Fatal(err)
	}
	note, err := s.AppendTimelineNote(ctx, TimelineNote{Text: "缩量", Snapshot: json.RawMessage("{\"median\":-0.18}")})
	if err != nil {
		t.Fatal(err)
	}

	for _, name := range []string{"workflows/review.json", "scripts/calc.mjs", "scripts/calc.meta.json", "reviews/2026-11-26/timeline.jsonl", "reviews/2026-11-26/report.md", "reviews/2026-11-26/runs/first.json"} {
		if _, err := os.Stat(filepath.Join(root, name)); err != nil {
			t.Fatalf("missing file truth %s: %v", name, err)
		}
	}

	readAll := func(s *Store) string {
		t.Helper()
		items, err := s.ListWorkflows(ctx)
		if err != nil || len(items) != 1 || items[0].Title != "复盘" {
			t.Fatalf("workflows = %#v, %v", items, err)
		}
		gotRun, err := s.GetRun(ctx, "first")
		if err != nil || gotRun.WorkflowID != "review" || gotRun.Status != RunSucceeded {
			t.Fatalf("run = %#v, %v", gotRun, err)
		}
		gotScript, err := s.readScript(ctx, "calc")
		if err != nil || gotScript != script {
			t.Fatalf("script = %#v, %v", gotScript, err)
		}
		report, err := s.GetDailyReviewDoc(ctx, run.Day)
		if err != nil || report != "# 精确复盘\n" {
			t.Fatalf("report = %q, %v", report, err)
		}
		timeline, err := s.ListTimelineEvents(ctx, run.Day)
		if err != nil || len(timeline) != 1 || timeline[0].ID != note.ID || timeline[0].Text != "缩量" {
			t.Fatalf("timeline = %#v, %v", timeline, err)
		}

		rows, err := s.db.Query("SELECT kind, day, id, summary FROM workflow_index ORDER BY kind, day, id")
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var snapshot string
		for rows.Next() {
			var kind, day, id, summary string
			if err := rows.Scan(&kind, &day, &id, &summary); err != nil {
				t.Fatal(err)
			}
			snapshot += fmt.Sprintf("%s/%s/%s/%s\n", kind, day, id, summary)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return snapshot
	}
	before := readAll(s)
	if before != "report/2026-11-26//\nrun/2026-11-26/first/succeeded\nscript//calc/node\ntimeline/2026-11-26/"+note.ID+"/note\nworkflow//review/复盘\n" {
		t.Fatalf("unexpected initial index: %s", before)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, "index.sqlite")); err != nil {
		t.Fatal(err)
	}
	rebuilt := openTestStore(t, root)
	if after := readAll(rebuilt); before != after {
		t.Fatalf("rebuilt index differs:\nbefore %s\nafter %s", before, after)
	}
	if _, err := rebuilt.GetRun(ctx, "missing"); !errors.Is(err, sql.ErrNoRows) && !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing run = %v", err)
	}
}

func TestTimelineFreezesSnapshotAndSerializesWriters(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	first, second := openTestStore(t, root), openTestStore(t, root)
	snapshot := json.RawMessage("{\"median\":-0.18}")
	event, err := first.AppendTimelineNote(ctx, TimelineNote{Text: "观察", Entities: []string{"600000"}, Snapshot: snapshot})
	if err != nil {
		t.Fatal(err)
	}
	snapshot[0] = '['
	event.Snapshot[0] = '['
	const writes = 12
	var group sync.WaitGroup
	errs := make(chan error, writes)
	for i := range writes {
		store := first
		if i%2 == 0 {
			store = second
		}
		group.Go(func() {
			_, err := store.AppendTimelineNote(ctx, TimelineNote{Text: fmt.Sprintf("note %d", i)})
			errs <- err
		})
	}
	group.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	items, err := second.ListTimelineEvents(ctx, "2026-11-26")
	if err != nil || len(items) != writes+1 {
		t.Fatalf("notes = %d, %v", len(items), err)
	}
	got := items[0]
	if string(got.Snapshot) != "{\"median\":-0.18}" || got.At.Format(time.RFC3339) != fixedClock().In(market.TradingLocation).Format(time.RFC3339) || got.Entities[0] != "600000" {
		t.Fatalf("snapshot thawed or assigned to wrong date: %#v", got)
	}
	if _, err := first.AppendTimelineNote(ctx, TimelineNote{Text: "invalid", Snapshot: json.RawMessage("{")}); err == nil {
		t.Fatal("accepted invalid JSON snapshot")
	}
	if _, err := first.ListTimelineEvents(ctx, "../invalid"); err == nil {
		t.Fatal("accepted invalid date")
	}
}

package workflow

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
)

// ReviewSection is the Markdown output contract for a report source node. Drill
// targets are retained in the per-section guanlan-source metadata for the UI.
type ReviewSection struct {
	Markdown     string            `json:"markdown"`
	DrillTargets []json.RawMessage `json:"drill_targets,omitempty"`
}

func (r *Runner) executeOutput(ctx context.Context, run Run, node Node, input NodeInput) (json.RawMessage, error) {
	switch node.Output {
	case OutputReport:
		doc := buildReviewDoc(run, node, input)
		if err := r.store.saveReport(ctx, run.Day, doc); err != nil {
			return nil, err
		}
		return json.Marshal(ReviewSection{Markdown: doc})
	case OutputTimeline:
		note := TimelineNote{Text: node.Title}
		if len(node.Config) > 0 {
			if err := json.Unmarshal(node.Config, &note); err != nil {
				return nil, err
			}
		}
		if strings.TrimSpace(note.Text) == "" {
			note.Text = node.ID
		}
		if len(note.Snapshot) == 0 {
			raw, err := json.Marshal(input.Upstream)
			if err != nil {
				return nil, err
			}
			note.Snapshot = raw
		}
		event, err := r.store.appendTimeline(ctx, TimelineEvent{
			Day: run.Day, At: r.store.now().In(market.TradingLocation), Kind: TimelineOutput,
			RunID: run.ID, NodeID: node.ID, TimelineNote: note,
		})
		if err != nil {
			return nil, err
		}
		raw, err := json.Marshal(event)
		if err == nil {
			// The event is a UI notification. The saved timeline is authoritative.
			r.opts.Emit(ctx, EventTimeline, event)
		}
		return raw, err
	default:
		return nil, fmt.Errorf("unknown workflow output %q", node.Output)
	}
}

func buildReviewDoc(run Run, node Node, input NodeInput) string {
	var doc strings.Builder
	fmt.Fprintf(&doc, "# %s 复盘\n", run.Day)
	for _, id := range node.DependsOn {
		raw := input.Upstream[id]
		var section ReviewSection
		if err := json.Unmarshal(raw, &section); err != nil || strings.TrimSpace(section.Markdown) == "" {
			var text string
			if err := json.Unmarshal(raw, &text); err != nil || text == "" {
				// A fixed indented code block prevents JSON data escaping its block.
				text = "    " + strings.ReplaceAll(string(raw), "\n", "\n    ")
			}
			section.Markdown = text
		}
		metadata, _ := json.Marshal(struct {
			RunID        string            `json:"run_id"`
			NodeID       string            `json:"node_id"`
			DrillTargets []json.RawMessage `json:"drill_targets,omitempty"`
		}{RunID: run.ID, NodeID: id, DrillTargets: section.DrillTargets})
		fmt.Fprintf(&doc, "\n<!-- guanlan-source %s -->\n\n%s\n", metadata, section.Markdown)
	}
	return doc.String()
}

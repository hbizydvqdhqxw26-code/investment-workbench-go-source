package workflow

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/atomicfile"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
)

func (s *Store) AppendTimelineNote(ctx context.Context, note TimelineNote) (TimelineEvent, error) {
	now := s.now().In(market.TradingLocation)
	return s.appendTimeline(ctx, TimelineEvent{Day: now.Format(time.DateOnly), At: now, Kind: TimelineManual, TimelineNote: note})
}

func (s *Store) appendTimeline(ctx context.Context, event TimelineEvent) (TimelineEvent, error) {
	if err := validateDay(event.Day); err != nil {
		return TimelineEvent{}, err
	}
	if strings.TrimSpace(event.Text) == "" {
		return TimelineEvent{}, errors.New("timeline text is required")
	}
	if len(event.Snapshot) != 0 && !json.Valid(event.Snapshot) {
		return TimelineEvent{}, errors.New("timeline snapshot is not valid JSON")
	}
	event.ID = newID()
	event.Snapshot = slices.Clone(event.Snapshot)
	event.Entities = slices.Clone(event.Entities)
	raw, err := json.Marshal(event)
	if err != nil {
		return TimelineEvent{}, err
	}
	err = s.lock(ctx, func() error {
		path := s.reviewPath(event.Day, "timeline.jsonl")
		previous, err := os.ReadFile(path)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if len(previous) > 0 && previous[len(previous)-1] != '\n' {
			previous = append(previous, '\n')
		}
		next := append(append(previous, raw...), '\n')
		return s.commitFile(ctx, timelineIndex(event), func() error {
			return atomicfile.Write(path, bytes.NewReader(next), 0o600)
		})
	})
	return event, err
}

func timelineIndex(event TimelineEvent) indexEntry {
	return indexEntry{kind: "timeline", day: event.Day, id: event.ID, summary: string(event.Kind)}
}

func readTimeline(path, day string) ([]TimelineEvent, error) {
	result := []TimelineEvent{}
	content, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return result, nil
	}
	if err != nil {
		return nil, err
	}
	for i, line := range bytes.Split(content, []byte{'\n'}) {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var event TimelineEvent
		if err := json.Unmarshal(line, &event); err != nil {
			return nil, fmt.Errorf("%s line %d: %w", path, i+1, err)
		}
		if !validID(event.ID) || event.Day != day {
			return nil, fmt.Errorf("%s line %d: mismatched timeline identity", path, i+1)
		}
		result = append(result, event)
	}
	return result, nil
}

func (s *Store) ListTimelineEvents(ctx context.Context, day string) ([]TimelineEvent, error) {
	if err := validateDay(day); err != nil {
		return nil, err
	}
	var events []TimelineEvent
	err := s.lock(ctx, func() error {
		var err error
		events, err = readTimeline(s.reviewPath(day, "timeline.jsonl"), day)
		return err
	})
	return events, err
}

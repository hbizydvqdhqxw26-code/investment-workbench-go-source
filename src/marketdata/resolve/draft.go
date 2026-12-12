package resolve

import (
	"context"
	"log"
	"slices"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
)

const defaultDraftWriteInterval = 15 * time.Second

type draftWrite struct {
	at       time.Time
	pending  bool
	complete bool
}

func (r *Resolver[T]) writeDraft(ctx context.Context, env Envelope[T]) {
	store := r.Store
	if !Writable(store) {
		return
	}
	now := r.Clock.Now()
	day := now.In(r.Clock.Location).Format(DateLayout)
	if env.Key.Date != day {
		return
	}
	isComplete := env.Status == contract.StatusOK || env.Status == contract.StatusEmpty
	interval := r.Spec.DraftWriteInterval
	if interval <= 0 {
		interval = defaultDraftWriteInterval
	}
	r.draftMu.Lock()
	if r.draftDay != day {
		r.draftDay = day
		r.drafts = make(map[Key]*draftWrite)
	}
	if last := r.drafts[env.Key]; last != nil {
		// Never downgrade a previously complete intraday draft with a partial observation.
		if last.complete && !isComplete {
			r.draftMu.Unlock()
			return
		}
		if last.pending || (now.Sub(last.at) < interval && !(isComplete && !last.complete)) {
			r.draftMu.Unlock()
			return
		}
	}
	write := &draftWrite{at: now, pending: true, complete: isComplete}
	r.drafts[env.Key] = write
	r.draftMu.Unlock()
	finished := func(err error) {
		r.draftMu.Lock()
		if err != nil {
			write.at = time.Time{}
			write.complete = false
		}
		write.pending = false
		r.draftMu.Unlock()
		if err != nil {
			log.Printf("resolve draft %s: %v", env.Key, err)
		}
	}

	// Take a snapshot before the value is published to memo readers and callers.
	rec, err := envelopeRecord(env, false)
	if err != nil {
		finished(err)
		return
	}
	rec.IntradayDraft = true
	rec.Issues = slices.Clone(rec.Issues)
	go func() {
		work, cancel := context.WithTimeout(context.WithoutCancel(ctx), r.Spec.budget())
		defer cancel()
		finished(store.Put(work, rec))
	}()
}

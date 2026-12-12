package resolve

import "sync/atomic"

type CommitEvent struct {
	Dataset   string `json:"dataset"`
	Subject   string `json:"subject,omitempty"`
	Date      string `json:"date,omitempty"`
	Params    string `json:"params,omitempty"`
	Layer     string `json:"layer"`
	Status    string `json:"status"`
	AsOf      string `json:"asOf,omitempty"`
	FetchedAt string `json:"fetchedAt,omitempty"`
	Version   int64  `json:"version"`
}

var onCommit atomic.Pointer[func(CommitEvent)]
var commitVersion atomic.Int64

// SetOnCommit installs the process-wide listener. Restore registrations in reverse order.
func SetOnCommit(fn func(CommitEvent)) (restore func()) {
	next := &fn
	previous := onCommit.Swap(next)
	return func() { onCommit.CompareAndSwap(next, previous) }
}

func notifyCommit[T any](env Envelope[T]) {
	version := commitVersion.Add(1)
	listener := onCommit.Load()
	if listener == nil || *listener == nil {
		return
	}
	ev := CommitEvent{
		Dataset: env.Key.Dataset, Subject: env.Key.Subject, Date: env.Key.Date, Params: env.Key.Params,
		Layer: env.Layer, Status: env.Status, AsOf: env.AsOf, FetchedAt: env.FetchedAt, Version: version,
	}
	go func() {
		if onCommit.Load() == listener {
			(*listener)(ev)
		}
	}()
}

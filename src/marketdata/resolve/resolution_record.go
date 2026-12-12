package resolve

import (
	"context"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
)

type InputState string

const (
	InputFinalized InputState = "finalized"
	InputDraft     InputState = "draft"
	InputOnline    InputState = "online"
	InputMissing   InputState = "missing"
)

type InputObservation struct {
	Key   Key        `json:"key"`
	State InputState `json:"state"`
}

// ResolutionReport 是一次原查询的输入账。Inputs 记下沿途探到的每个键（含兜底链上没用上的）；
// NeedOnline 只列影响结果的缺项：原查询的包已是 ok（完整）时，探到却缺的键说明另有来源补齐了，不算要联网补的。
type ResolutionReport struct {
	Inputs       []InputObservation `json:"inputs"`
	NeedOnline   []Key              `json:"need_online"`
	Written      []Key              `json:"written"`
	ResultStatus string             `json:"result_status,omitempty"`
}

type ResolutionRecord struct {
	mu     sync.Mutex
	inputs map[Key]InputState
	writes map[Key]struct{}
	result string
}

type resolutionRecordKey struct{}
type preparingKey struct{}

func WithResolutionRecord(ctx context.Context) (context.Context, *ResolutionRecord) {
	record := &ResolutionRecord{inputs: make(map[Key]InputState), writes: make(map[Key]struct{})}
	return context.WithValue(ctx, resolutionRecordKey{}, record), record
}

func WithPreparation(ctx context.Context) context.Context {
	return context.WithValue(ctx, preparingKey{}, true)
}

// Preparing signals that the caller waits for existing fetchers to fill inputs.
func Preparing(ctx context.Context) bool {
	on, _ := ctx.Value(preparingKey{}).(bool)
	return on && !Offline(ctx)
}

func (r *ResolutionRecord) Report() ResolutionReport {
	r.mu.Lock()
	defer r.mu.Unlock()
	order := func(a, b Key) int { return strings.Compare(a.String(), b.String()) }
	out := ResolutionReport{
		Inputs: make([]InputObservation, 0, len(r.inputs)), NeedOnline: []Key{},
		Written: slices.SortedFunc(maps.Keys(r.writes), order),
	}
	out.ResultStatus = r.result
	for _, k := range slices.SortedFunc(maps.Keys(r.inputs), order) {
		state := r.inputs[k]
		out.Inputs = append(out.Inputs, InputObservation{Key: k, State: state})
		if (state == InputMissing || state == InputDraft) && r.result != contract.StatusOK {
			if _, written := r.writes[k]; !written {
				out.NeedOnline = append(out.NeedOnline, k)
			}
		}
	}
	if out.Written == nil {
		out.Written = []Key{}
	}
	return out
}

// RecordResult 记下原查询最终 C06 包的 status（CLI 与 Go 客户端在拿到包后调用）。
func RecordResult(ctx context.Context, status string) {
	if r, ok := ctx.Value(resolutionRecordKey{}).(*ResolutionRecord); ok {
		r.mu.Lock()
		r.result = status
		r.mu.Unlock()
	}
}

func RecordInput(ctx context.Context, key Key, state InputState) {
	if r, ok := ctx.Value(resolutionRecordKey{}).(*ResolutionRecord); ok {
		r.mu.Lock()
		defer r.mu.Unlock()
		priority := []InputState{InputMissing, InputDraft, InputOnline, InputFinalized}
		if slices.Index(priority, state) > slices.Index(priority, r.inputs[key]) {
			r.inputs[key] = state
		}
	}
}

func recordWrite(ctx context.Context, key Key) {
	if r, ok := ctx.Value(resolutionRecordKey{}).(*ResolutionRecord); ok {
		r.mu.Lock()
		r.writes[key] = struct{}{}
		r.mu.Unlock()
	}
}

func recordEnvelope[T any](ctx context.Context, key Key, env Envelope[T]) {
	switch {
	case env.Status == contract.StatusUnavailable || env.Status == "":
		RecordInput(ctx, key, InputMissing)
	case env.Status == contract.StatusPartial || env.Status == contract.StatusStale || env.Layer == LayerMemo:
		RecordInput(ctx, key, InputDraft)
	case env.Layer == LayerFrozen || env.Provider == "" || Offline(ctx):
		RecordInput(ctx, key, InputFinalized)
	default:
		RecordInput(ctx, key, InputOnline)
	}
}

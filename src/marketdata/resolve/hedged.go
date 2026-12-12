package resolve

import (
	"context"
	"errors"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
)

var errHedgeDone = errors.New("本轮已选定结果")

type candidate[T any] struct {
	provider Provider[T]
	cap      Capability
}

type outcome[T any] struct {
	idx     int
	value   T
	meta    Meta
	verdict Verdict
	err     error
	kind    string
	elapsed time.Duration
}

func (o *outcome[T]) accepted() bool { return o.kind == "ok" || o.kind == "empty" }
func (o *outcome[T]) usable() bool   { return o.kind == "ok" || o.kind == "partial" || o.kind == "empty" }

// runHedged 按优先级审阅候选结果（由 K 线 chooseOnlineKLineProvider 泛化而来）：
//   - 先启动最高优先级；它超过 lead 仍未返回，就并行启动下一个（对冲），但仍按优先级顺序采纳；
//   - 完整（ok）或确认为空（empty）的结果立即采纳；只是部分可用（partial）的先记为后备，继续看后面有没有完整的；
//   - 某个源失败就立刻启动下一个，不等 lead；
//   - 总预算（ctx）到期时，返回已到达结果里优先级最高的可用者。
func runHedged[T any](ctx context.Context, cands []candidate[T], req Request, spec DatasetSpec[T],
	breaker *Breaker, now func() time.Time) (*outcome[T], []Attempt, []contract.Issue) {
	n := len(cands)
	if n == 0 {
		return nil, nil, nil
	}
	lead := spec.Lead
	if lead <= 0 {
		lead = 2 * time.Second
	}
	// 本轮选定结果后取消其余在途请求，原因记为 errHedgeDone：这类取消不算来源失败，不进熔断。
	ctx, finish := context.WithCancelCause(ctx)
	outs := make([]*outcome[T], n)
	doneCh := make(chan *outcome[T], n)
	cancels := make([]context.CancelFunc, 0, n)
	defer func() {
		finish(errHedgeDone)
		for _, cancel := range cancels {
			cancel()
		}
	}()
	started := 0
	start := func() {
		i := started
		started++
		c := cands[i]
		cctx, cancel := ctx, context.CancelFunc(func() {})
		if c.cap.Timeout > 0 {
			cctx, cancel = context.WithTimeout(ctx, c.cap.Timeout)
		}
		cancels = append(cancels, cancel)
		go func() {
			t0 := time.Now()
			value, meta, err := c.provider.Fetch(cctx, req)
			o := &outcome[T]{idx: i, value: value, meta: meta, err: err, elapsed: time.Since(t0)}
			switch {
			case err != nil && (errors.Is(err, context.DeadlineExceeded) || cctx.Err() != nil):
				o.kind = "timeout"
			case err != nil:
				o.kind = "error"
			default:
				o.verdict = spec.Validate(req, value)
				switch {
				case !o.verdict.Usable:
					o.kind = "invalid"
				case o.verdict.Empty:
					o.kind = "empty"
				case o.verdict.Complete:
					o.kind = "ok"
				default:
					o.kind = "partial"
				}
			}
			// 被对冲取消（errHedgeDone）、调用方取消、处于离线模式（Offline）或仅本地缓存未命中（ErrNotCached）均不代表在线上游故障，不得计入在线熔断。
			cause := context.Cause(ctx)
			if cause != errHedgeDone && !errors.Is(cause, context.Canceled) && !Offline(ctx) && !errors.Is(o.err, ErrNotCached) {
				breaker.Record(c.provider.Name(), o.kind != "error" && o.kind != "timeout", now())
			}
			doneCh <- o
		}()
	}

	var fallback *outcome[T]
	considerFallback := func(o *outcome[T]) {
		if o == nil || !o.usable() {
			return
		}
		if fallback == nil || (spec.Prefer != nil && spec.Prefer(req, o.value, fallback.value)) {
			fallback = o
		}
	}
	tried := func() []Attempt {
		out := make([]Attempt, 0, started)
		for i := 0; i < started; i++ {
			a := Attempt{Provider: cands[i].provider.Name(), Outcome: "pending"}
			if o := outs[i]; o != nil {
				a.Outcome, a.Millis = o.kind, o.elapsed.Milliseconds()
				if o.err != nil {
					a.Detail = o.err.Error()
				} else if len(o.verdict.Issues) > 0 {
					a.Detail = IssueText(o.verdict.Issues)
				}
			}
			out = append(out, a)
		}
		return out
	}
	failedIssues := func() []contract.Issue {
		if fallback != nil {
			return nil
		}
		var issues []contract.Issue
		for _, o := range outs {
			if o != nil {
				issues = append(issues, o.verdict.Issues...)
			}
		}
		return issues
	}

	start()
	timer := time.NewTimer(lead)
	defer timer.Stop()
	next := 0
	for {
		for next < started && outs[next] != nil {
			o := outs[next]
			if o.accepted() {
				return o, tried(), nil
			}
			considerFallback(o)
			next++
		}
		if next >= n {
			return fallback, tried(), failedIssues()
		}
		if next == started {
			start()
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timer.Reset(lead)
		}
		select {
		case o := <-doneCh:
			outs[o.idx] = o
		case <-timer.C:
			if started < n {
				start()
			}
			timer.Reset(lead)
		case <-ctx.Done():
			// 预算到期：把已经到达的结果收进来，按优先级取最好的。
		drain:
			for {
				select {
				case o := <-doneCh:
					outs[o.idx] = o
				default:
					break drain
				}
			}
			for i := 0; i < started; i++ {
				if o := outs[i]; o != nil && o.accepted() {
					return o, tried(), nil
				}
			}
			for i := 0; i < started; i++ {
				considerFallback(outs[i])
			}
			return fallback, tried(), failedIssues()
		}
	}
}

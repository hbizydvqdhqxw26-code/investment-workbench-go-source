package resolve

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

// 换库后：排队中的旧补数不再执行，正在执行的那一个 ctx 被取消。
func TestInvalidateBackfillsDropsQueuedAndCancelsInFlight(t *testing.T) {
	started := make(chan context.Context, 1)
	release := make(chan struct{})
	var filled atomic.Int32
	b := NewBackfiller(10*time.Millisecond, func(ctx context.Context, key Key) {
		filled.Add(1)
		if key.Date == "2026-11-19" {
			started <- ctx
			<-release
		}
	})
	b.Enqueue(Key{Dataset: "t", Date: "2026-11-19"}, Key{Dataset: "t", Date: "2026-11-20"})

	inFlight := <-started
	InvalidateBackfills()
	if inFlight.Err() == nil {
		t.Fatal("换库后正在执行的补数 ctx 没有被取消")
	}
	close(release)
	b.Wait()
	if n := filled.Load(); n != 1 {
		t.Fatalf("换库后排队中的旧补数仍执行了：共执行 %d 次，want 1", n)
	}

	// 换库后重新排同一天：必须照常执行，不被旧的去重记录挡住。
	b.Enqueue(Key{Dataset: "t", Date: "2026-11-20"})
	b.Wait()
	if n := filled.Load(); n != 2 {
		t.Fatalf("换库后重新入队的补数没有执行：共执行 %d 次，want 2", n)
	}
}

// 后台任务出发后才排补数：出发时拿的 ctx 属于旧代，路上换过库，排下的补数整批丢弃。
func TestEnqueueForDropsKeysDecidedBeforeInvalidation(t *testing.T) {
	var filled atomic.Int32
	b := NewBackfiller(0, func(context.Context, Key) { filled.Add(1) })

	ctx := BackfillContext()
	InvalidateBackfills() // 任务还在路上时换了库
	if ctx.Err() == nil {
		t.Fatal("换库后旧代的后台 ctx 没有被取消")
	}
	b.EnqueueFor(ctx, Key{Dataset: "t", Date: "2026-11-20"})
	b.Wait()
	if n := filled.Load(); n != 0 {
		t.Fatalf("换库前决定、换库后才入队的补数仍执行了 %d 次", n)
	}

	b.EnqueueFor(BackfillContext(), Key{Dataset: "t", Date: "2026-11-20"})
	b.Wait()
	if n := filled.Load(); n != 1 {
		t.Fatalf("当前代的补数没有执行：%d 次，want 1", n)
	}
}

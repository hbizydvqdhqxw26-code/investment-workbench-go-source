package resolve

import (
	"context"
	"sync"
	"time"
)

// 后台补数的「代」：进程内所有 Backfiller 共用。换库（sources.Configure / Use）时调用
// InvalidateBackfills 换代：排队中的旧代补数直接丢弃，正在执行的那一个 ctx 被取消，
// 免得旧库发现的缺口用新库（或测试替换的取数函数）去补。
var (
	backfillGenMu sync.Mutex
	backfillGen   uint64
)

var backfillCtx, backfillCancel = context.WithCancel(context.Background())

// InvalidateBackfills 作废此前排下的全部后台补数（换库时调用）。
func InvalidateBackfills() {
	backfillGenMu.Lock()
	defer backfillGenMu.Unlock()
	backfillCancel()
	backfillGen++
	backfillCtx, backfillCancel = context.WithCancel(context.Background())
}

// BackfillGeneration 当前代号：异步排补数的调用方先记下，真正入队前比对，换过代就不排。
func BackfillGeneration() uint64 {
	backfillGenMu.Lock()
	defer backfillGenMu.Unlock()
	return backfillGen
}

type backfillGenKey struct{}

// BackfillContext 异步决定排补数的后台任务用的 ctx：带上出发时的代号，换库时被取消。
// 经 EnqueueFor 入队的补数按出发时的代号归属——任务路上耗时再久，换过库也会被丢弃。
func BackfillContext() context.Context {
	gen, ctx := currentBackfill()
	return context.WithValue(ctx, backfillGenKey{}, gen)
}

func currentBackfill() (uint64, context.Context) {
	backfillGenMu.Lock()
	defer backfillGenMu.Unlock()
	return backfillGen, backfillCtx
}

// Backfiller 后台补数队列：请求路径发现历史缺口只 Enqueue，立即返回 partial；
// 这里串行、限速地把缺口补进定稿库。补数绝不占用交互请求的预算。
type Backfiller struct {
	pace time.Duration
	fill func(ctx context.Context, key Key)

	mu      sync.Mutex
	queue   []queuedKey
	queued  map[string]uint64 // key → 入队时的代号
	running bool
	idle    *sync.Cond
}

type queuedKey struct {
	key Key
	gen uint64
}

func NewBackfiller(pace time.Duration, fill func(ctx context.Context, key Key)) *Backfiller {
	b := &Backfiller{pace: pace, fill: fill, queued: map[string]uint64{}}
	b.idle = sync.NewCond(&b.mu)
	return b
}

// Enqueue 去重入队；队列空闲时启动一个后台 worker。
func (b *Backfiller) Enqueue(keys ...Key) {
	b.enqueue(BackfillGeneration(), keys)
}

// EnqueueFor 按 ctx 出发时的代号入队（ctx 来自 BackfillContext）；出发后换过库就整批丢弃。
func (b *Backfiller) EnqueueFor(ctx context.Context, keys ...Key) {
	gen, ok := ctx.Value(backfillGenKey{}).(uint64)
	if !ok {
		gen = BackfillGeneration()
	}
	if gen != BackfillGeneration() {
		return
	}
	b.enqueue(gen, keys)
}

func (b *Backfiller) enqueue(gen uint64, keys []Key) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, k := range keys {
		id := k.String()
		if g, ok := b.queued[id]; ok && g == gen {
			continue
		}
		b.queued[id] = gen
		b.queue = append(b.queue, queuedKey{key: k, gen: gen})
	}
	if !b.running && len(b.queue) > 0 {
		b.running = true
		go b.work()
	}
}

func (b *Backfiller) work() {
	for {
		b.mu.Lock()
		if len(b.queue) == 0 {
			b.running = false
			b.idle.Broadcast()
			b.mu.Unlock()
			return
		}
		item := b.queue[0]
		b.queue = b.queue[1:]
		b.mu.Unlock()

		gen, ctx := currentBackfill()
		stale := item.gen != gen
		if !stale {
			b.fill(ctx, item.key)
		}

		b.mu.Lock()
		if g, ok := b.queued[item.key.String()]; ok && g == item.gen {
			delete(b.queued, item.key.String())
		}
		b.mu.Unlock()
		if b.pace > 0 && !stale {
			time.Sleep(b.pace)
		}
	}
}

// Wait 阻塞到队列清空（测试与命令行导入用；请求路径禁止调用）。
func (b *Backfiller) Wait() {
	b.mu.Lock()
	defer b.mu.Unlock()
	for b.running {
		b.idle.Wait()
	}
}

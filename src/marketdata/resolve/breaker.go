package resolve

import (
	"sync"
	"time"
)

// Breaker 按来源名熔断：连续失败 Threshold 次后打开 Cooldown，期间直接跳过该源（零等待）。
// 这是治「卡死」的根本——上游封 IP、网络断开时，不再让每个请求白等一个超时。
type Breaker struct {
	Threshold int
	Cooldown  time.Duration

	mu    sync.Mutex
	state map[string]*breakerState
}

type breakerState struct {
	failures  int
	openUntil time.Time
}

// NewBreaker 默认连续 3 次失败熔断 2 分钟。
func NewBreaker() *Breaker {
	return &Breaker{Threshold: 3, Cooldown: 2 * time.Minute, state: map[string]*breakerState{}}
}

func (b *Breaker) entry(name string) *breakerState {
	if b.state == nil {
		b.state = map[string]*breakerState{}
	}
	st := b.state[name]
	if st == nil {
		st = &breakerState{}
		b.state[name] = st
	}
	return st
}

// Allow 此刻能否调用该源。
func (b *Breaker) Allow(name string, now time.Time) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return !now.Before(b.entry(name).openUntil)
}

// Record 记一次结果。只有网络/上游错误算失败；「确实没有」与校验不过不算。
func (b *Breaker) Record(name string, ok bool, now time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	st := b.entry(name)
	if ok {
		st.failures, st.openUntil = 0, time.Time{}
		return
	}
	st.failures++
	if st.failures >= b.Threshold {
		st.openUntil = now.Add(b.Cooldown)
		st.failures = 0
	}
}

// DefaultBreaker 所有数据集共享：同一个源（如东财）在一个数据集里挂了，其它数据集也应立即避开。
var DefaultBreaker = NewBreaker()

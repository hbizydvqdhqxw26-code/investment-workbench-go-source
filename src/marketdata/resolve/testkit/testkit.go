// Package testkit 解析器场景测试工具：假日历、假时钟、脚本化假来源、内存定稿库。
// 每个取数修复都应该用它复现「问题发生时的时刻与各源状态」（AGENTS.md 第 6 条）。
package testkit

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

// Shanghai 测试统一使用的时区。
var Shanghai = time.FixedZone("CST", 8*3600)

// Calendar 周末休市 + 指定节假日；Unknown=true 模拟日历不可用。
type Calendar struct {
	Holidays map[string]bool // YYYY-MM-DD
	Unknown  bool
}

func (c Calendar) IsTradingDay(day time.Time) (bool, bool) {
	if c.Unknown {
		return true, false
	}
	day = day.In(Shanghai)
	if day.Weekday() == time.Saturday || day.Weekday() == time.Sunday {
		return false, true
	}
	return !c.Holidays[day.Format(time.DateOnly)], true
}

// Clock 可拨动的假时钟。
type Clock struct {
	mu  sync.Mutex
	now time.Time
}

// At 构造一个指向上海本地时刻的假时钟，例如 At("2026-11-20 10:30")。
func At(local string) *Clock {
	t, err := time.ParseInLocation("2006-01-02 15:04", local, Shanghai)
	if err != nil {
		panic(err)
	}
	return &Clock{now: t}
}

func (c *Clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *Clock) Set(local string) {
	t, err := time.ParseInLocation("2006-01-02 15:04", local, Shanghai)
	if err != nil {
		panic(err)
	}
	c.mu.Lock()
	c.now = t
	c.mu.Unlock()
}

func (c *Clock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

// ResolveClock 把假时钟和假日历组合成解析器时钟。
func ResolveClock(c *Clock, cal Calendar) resolve.Clock {
	return resolve.Clock{Now: c.Now, Calendar: cal, Location: Shanghai}
}

// Provider 脚本化假来源。
type Provider[T any] struct {
	ID       string
	Priority int
	Timeout  time.Duration
	// Accept 决定是否支持该请求（默认全部支持）。
	Accept func(resolve.Request) bool
	// Reply 返回值；Delay 模拟慢源（尊重 ctx）。
	Reply func(resolve.Request) (T, resolve.Meta, error)
	Delay time.Duration

	calls atomic.Int32
}

func (p *Provider[T]) Name() string { return p.ID }

func (p *Provider[T]) Supports(req resolve.Request) (resolve.Capability, bool) {
	if p.Accept != nil && !p.Accept(req) {
		return resolve.Capability{}, false
	}
	return resolve.Capability{Priority: p.Priority, Timeout: p.Timeout}, true
}

func (p *Provider[T]) Fetch(ctx context.Context, req resolve.Request) (T, resolve.Meta, error) {
	p.calls.Add(1)
	if p.Delay > 0 {
		select {
		case <-time.After(p.Delay):
		case <-ctx.Done():
			var zero T
			return zero, resolve.Meta{}, ctx.Err()
		}
	}
	return p.Reply(req)
}

// Calls 被调用次数。
func (p *Provider[T]) Calls() int { return int(p.calls.Load()) }

// Fixed 一个按「主体|日期」给固定值的来源（夹具就是这些日子的在线结果）；没有夹具的日子不认领（不算来源失败）。
// 离线读取同样返回这些值——相当于原始数据已经在本地。
func Fixed[T any](id string, byKey map[string]T) *Provider[T] {
	return &Provider[T]{ID: id, Accept: func(req resolve.Request) bool {
		_, ok := byKey[req.Key.Subject+"|"+req.Key.Date]
		return ok
	}, Reply: func(req resolve.Request) (T, resolve.Meta, error) {
		if v, ok := byKey[req.Key.Subject+"|"+req.Key.Date]; ok {
			return v, resolve.Meta{Provider: id}, nil
		}
		var zero T
		return zero, resolve.Meta{}, fmt.Errorf("测试：%s %s 没有夹具", req.Key.Subject, req.Key.Date)
	}}
}

// Put 把一份收盘日的记录写进 Store；basis 是算它的公式版本（数据集的 Spec().Basis）。
func Put[T any](t testing.TB, store resolve.Store, key resolve.Key, value T, provider, basis string) {
	t.Helper()
	payload, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Put(context.Background(), resolve.Record{Key: key, Payload: payload, Status: "ok", Provider: provider, Basis: basis, Finalized: true}); err != nil {
		t.Fatal(err)
	}
}

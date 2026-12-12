package resolve_test

import (
	"context"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
)

// slowSource 等到被取消才返回（模拟主源已出结果后被取消的备源）。
type slowSource struct{ name string }

func (s slowSource) Name() string { return s.name }
func (s slowSource) Supports(resolve.Request) (resolve.Capability, bool) {
	return resolve.Capability{Priority: 2}, true
}
func (s slowSource) Fetch(ctx context.Context, _ resolve.Request) (sample, resolve.Meta, error) {
	<-ctx.Done()
	return sample{}, resolve.Meta{}, ctx.Err()
}

// 熔断按来源名全局共享：主源先给出结果后，被取消的备源不能记成超时，否则几次下来健康的备源被误熔断。
func TestCancelledHedgeIsNotRecordedAsFailure(t *testing.T) {
	clk := testkit.At("2026-11-23 10:30")
	primary := &testkit.Provider[sample]{ID: "primary", Delay: 120 * time.Millisecond, Reply: func(resolve.Request) (sample, resolve.Meta, error) {
		return sample{N: 1, Complete: true}, resolve.Meta{}, nil
	}}
	breaker := resolve.NewBreaker()
	for i := 0; i < 5; i++ {
		r := resolve.New(spec(), testkit.ResolveClock(clk, testkit.Calendar{}), nil, 0, primary, slowSource{name: "backup"})
		r.Breaker = breaker
		if env := r.Resolve(context.Background(), resolve.Key{Date: friday}); env.Value.N != 1 {
			t.Fatalf("round %d: %+v", i, env)
		}
	}
	if !breaker.Allow("backup", clk.Now()) {
		t.Fatal("备源只是被取消，不该被熔断")
	}
}

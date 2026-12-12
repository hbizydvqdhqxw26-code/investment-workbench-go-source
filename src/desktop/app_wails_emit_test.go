package main

import (
	"context"
	"testing"
)

// TestWailsEmitIgnoresNonLifecycleCtx 是本卡的回归钉子（WB-GO-TEST-ISOLATION-GO）。
//
// 改动前，这两句会直接走 `runtime.EventsEmit` → wails `getEvents` → `log.Fatalf`
// （= os.Exit(1)），整个测试进程当场消失：不是这条用例失败，而是后面的用例一条都不跑。
// 现在它们必须安静地什么都不做。
func TestWailsEmitIgnoresNonLifecycleCtx(t *testing.T) {
	before := wailsEmitCalls.Load()
	wailsEmit(nil, "probe")
	wailsEmit(context.Background(), "probe")
	if after := wailsEmitCalls.Load(); after != before {
		t.Fatalf("非生命周期 ctx 不该发出事件：计数从 %d 变成 %d", before, after)
	}
}

func TestClearMarketProviderKeyUsesGuardedWailsEmit(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	app := NewApp()
	app.ctx = context.Background()
	before := wailsEmitCalls.Load()
	_ = app.ClearMarketProviderKey("fuyao")
	if after := wailsEmitCalls.Load(); after != before {
		t.Fatalf("非生命周期 ctx 下 ClearMarketProviderKey 不应触发真实发送：计数 %d -> %d", before, after)
	}
}

package main

// 全部 wails 事件的唯一出口（WB-GO-TEST-ISOLATION-GO）。
//
// 判断与发送都在 `data.EmitEvent`（backend/data/emit.go）：wails v2 的
// `runtime.EventsEmit` 在 ctx 为 nil、或 ctx 不是 `OnStartup` 给的**那一个**生命周期 ctx 时，
// 内部 `getEvents` 直接 `log.Fatalf` —— 也就是 `os.Exit(1)`，调用方接不住、recover 不了。
//   · 测试里传 `context.Background()`（`NewApp().CheckStockBaseInfo(context.Background())`）：
//     defer 里那句 `go wailsEmit(ctx, "loadingMsg", "done")` 会在下一条测试跑到一半时
//     把整个测试进程带走，后面的用例一条都不执行（这就是「全量 go test 不可信」的根因）；
//   · 生产里把请求 ctx 传进来，等于「用户点一下就把应用弄崩」。
//
// 事件只是 UI 提示，丢一条不影响任何数据；所以这里先判再发。
// 测试可整体替换 `wailsEmit` 记录事件，不必碰这条判断。

import (
	"context"
	"sync/atomic"

	"go-stock/backend/data"
)

// wailsEmitCalls 记录被真正发出去的事件数（测试与诊断用，生产不看）。
// wailsEmit 常被 `go wailsEmit(...)` 从多个 goroutine 调用，普通 int 会在 `-race` 下判数据竞争
// （WB-GO-DATA-LIVE-TESTS 附带项），所以用 atomic。
var wailsEmitCalls atomic.Int64

// wailsEmit 发一个前端事件；ctx 不是 wails 生命周期 ctx 时静默跳过。
var wailsEmit = func(ctx context.Context, event string, payload ...any) {
	if data.EmitEvent(ctx, event, payload...) {
		wailsEmitCalls.Add(1)
	}
}

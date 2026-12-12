package data

// Wails 事件的安全出口（WB-GO-TEST-ISOLATION-GO）。
//
// 为什么非要有这一层：wails v2 的 `runtime.EventsEmit` 在 ctx 为 nil、或 ctx 不是
// `OnStartup` 给的**那一个**生命周期 ctx 时，内部 `getEvents` 直接 `log.Fatalf` ——
// 也就是 `os.Exit(1)`，调用方接不住、recover 也拦不住。
//   · 测试里传 `context.Background()`（`NewApp().CheckStockBaseInfo(context.Background())`）：
//     那条 defer 里的事件会在下一条测试跑到一半时把整个测试进程带走，后面的用例一条都不执行
//     ——这就是「全量 go test 不可信」的根因；
//   · 生产里把请求 ctx 传进来，等于「用户点一下就把应用弄崩」。
//
// 事件只是 UI 提示，丢一条不影响任何数据；所以这里先判再发，返回是否真的发出去了。
// 放在 data 包里是为了让 agent / data 自己的后台 goroutine 和 main 包共用同一个出口。

import (
	"context"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// EmitEvent 发一个前端事件；ctx 不是 wails 生命周期 ctx 时静默跳过并返回 false。
// 判断用的键（"events"）与 wails `getEvents` 内部一致，少了它进去必是 Fatalf。
func EmitEvent(ctx context.Context, event string, payload ...any) bool {
	if ctx == nil || ctx.Value("events") == nil {
		return false
	}
	runtime.EventsEmit(ctx, event, payload...)
	return true
}

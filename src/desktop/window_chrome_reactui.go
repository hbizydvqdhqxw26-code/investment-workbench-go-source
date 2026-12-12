package main

// 观澜（reactui 构建）的窗口外观与几何恢复。
//
// 无边框、自绘顶栏：Frameless 只在这里为真，默认构建（复盘版）保持系统标题栏。
// 拖动/缩放/贴靠/双击全部交给系统（Wails 在无边框窗口上用 WM_NCLBUTTONDOWN + HTCAPTION/HTxxx），
// 本文件不处理任何窗口消息。
//
// 启动顺序：按状态文件算好宽高与起始态 → 隐藏建窗 → OnStartup 里摆位 → OnDomReady 里 WindowShow。
// 这样「最大化时关闭、重开」直接以最大化出现，不会先闪一个小窗；
// 正常态则以保存的绝对坐标出现，且位置已夹进现存显示器的工作区。
// 显示放在 OnDomReady（导航完成）而不是 OnStartup：OnStartup 是 Run() 起窗口后立刻跑的，
// 比前端首帧早约 1.8 秒，提前显示会让用户先看到一个只有背景色的空窗。

import (
	"context"
	goruntime "runtime"
	"sync"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/logger"

	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// windowShowOnce 保证窗口只被显示一次：前端首帧回调与兜底定时器可能同时到。
var windowShowOnce sync.Once

// windowShowFallback 是「DOM ready 后等不到前端首帧」的兜底：到点直接显示，
// 前端脚本出错也不至于留下一个永远看不见的窗口。
const windowShowFallback = 3 * time.Second

func windowChromeBoot(defaultWidth, defaultHeight int) windowChromePlan {
	plan := windowChromePlan{
		Frameless:  true,
		Width:      defaultWidth,
		Height:     defaultHeight,
		StartState: options.Normal,
		StatePath:  windowChromeStatePath(),
	}
	st, ok := loadWindowChromeState(plan.StatePath, defaultWidth, defaultHeight)
	if !ok {
		st = defaultWindowChromeState(defaultWidth, defaultHeight)
		plan.Width, plan.Height = st.Normal.Width, st.Normal.Height
		logger.SugaredLogger.Infof("窗口状态：没有可用记录，按默认几何 %dx%d 显示", plan.Width, plan.Height)
		return plan
	}

	rect := clampWindowRect(st.Normal, windowMonitorWorkAreas())
	if rect != st.Normal {
		logger.SugaredLogger.Infof("窗口状态：保存的位置 %+v 不在现存显示器工作区内，已夹到 %+v", st.Normal, rect)
	}
	plan.Width, plan.Height = rect.Width, rect.Height
	plan.Position = &rect
	plan.StartHidden = true
	if st.Max {
		plan.StartState = options.Maximised
	}
	logger.SugaredLogger.Infof("窗口状态：起始态=%s 正常态几何=%dx%d 位置=(%d,%d)", windowStartStateName(plan.StartState), rect.Width, rect.Height, rect.X, rect.Y)
	return plan
}

// applyWindowChromeOnStartup 在窗口创建后、显示前摆好位置；显示交给 OnDomReady。
// 最大化时先按正常态几何摆位，系统最大化时会把它记成还原矩形——还原回到最大化之前的位置。
func (a *App) applyWindowChromeOnStartup(ctx context.Context) {
	plan := currentWindowChrome
	if plan.StatePath == "" {
		return
	}
	if plan.Position != nil {
		windowMoveToAbsolute(ctx, plan.Position.X, plan.Position.Y)
	}
}

// applyWindowChromeOnDomReady 在前端资源加载完成时显示窗口，按起始态出现。
// Wails 的 WindowShow 在首次显示时应用 WindowStartState（最大化/正常），语义与原来一致；
// StartHidden 下 Wails 自己不会显示，所以这里是唯一的显示点。
//
// DOM ready 仍早于首帧绘制（React 还要执行 bundle、挂载、画第一帧），直接显示会露出
// 几百毫秒的纯背景空窗。所以注入一段一次性脚本：等 #root 真有内容、并等到下一帧画完，
// 再回调 ShowMainWindow 显示；同时起 windowShowFallback 兜底。
func (a *App) applyWindowChromeOnDomReady(ctx context.Context) {
	plan := currentWindowChrome
	if !plan.StartHidden {
		return
	}
	go func() {
		time.Sleep(windowShowFallback)
		a.showMainWindow(ctx, "兜底")
	}()
	const waitFirstPaint = `(function () {
  var tries = 0;
  function show() {
    try { window.go.main.App.ShowMainWindow(); } catch (e) {}
  }
  function painted() {
    var root = document.getElementById('root');
    if (!root || root.children.length === 0) { return false; }
    var box = root.getBoundingClientRect();
    return box.width > 0 && box.height > 0;
  }
  function tick() {
    if (painted()) {
      requestAnimationFrame(function () { requestAnimationFrame(show); });
      return;
    }
    if (++tries > 600) { show(); return; }
    setTimeout(tick, 10);
  }
  tick();
})();`
	// WindowExecJS 没有返回值；注入失败时前端不会有回调，由上面的兜底定时器显示。
	runtime.WindowExecJS(ctx, waitFirstPaint)
}

func (a *App) showMainWindow(ctx context.Context, why string) {
	windowShowOnce.Do(func() {
		runtime.WindowShow(ctx)
		logger.SugaredLogger.Infof("窗口已显示（%s）：起始态=%s", why, windowStartStateName(currentWindowChrome.StartState))
	})
}

// saveWindowChromeOnClose 关闭前以窗口的实时状态为准写一次状态文件：
// 前端轮询可能还没轮到（最大化后立刻关闭），这里是「重开回到原样」的兜底。
func (a *App) saveWindowChromeOnClose(ctx context.Context) {
	path := windowChromeStatePath()
	w, h := runtime.WindowGetSize(ctx)
	x, y := runtime.WindowGetPosition(ctx)
	live := windowRect{X: x, Y: y, Width: w, Height: h}

	st, err := readWindowChromeState(path)
	known := err == nil
	if !known {
		st = defaultWindowChromeState(w, h)
		if p := currentWindowChrome.Position; p != nil {
			st.Normal = *p
		}
	}

	if runtime.WindowIsMaximised(ctx) {
		st.Max = true
	} else if live.valid() {
		st.Max = false
		st.Normal = live
	}
	if err := saveWindowChromeState(path, st); err != nil {
		logger.SugaredLogger.Warnf("保存窗口状态失败：%v", err)
		return
	}
	logger.SugaredLogger.Infof("窗口状态已保存：max=%v normal=%+v（关闭前实时值=%+v）", st.Max, st.Normal, live)
}

// windowMoveToAbsolute 把窗口摆到屏幕绝对坐标 (x,y)。
//
// Wails 的 WindowSetPosition 在 Windows 上按「窗口当前所在显示器的工作区原点」偏移
// （winc.ControlBase.SetPos 用 workRect.Left/Top 加坐标），而读回与保存的都是屏幕绝对坐标。
// 先在隐藏态把它挪到 (0,0) 量出这块工作区的原点，再按差值补偿；读回不等于目标时记一条告警。
func windowMoveToAbsolute(ctx context.Context, x, y int) {
	if goruntime.GOOS != "windows" {
		runtime.WindowSetPosition(ctx, x, y)
		return
	}
	beforeX, beforeY := runtime.WindowGetPosition(ctx)
	runtime.WindowSetPosition(ctx, 0, 0)
	originX, originY := runtime.WindowGetPosition(ctx)
	if originX == beforeX && originY == beforeY && (beforeX != 0 || beforeY != 0) {
		// 挪到 (0,0) 后位置没变：这次读回不可信，退回直接按绝对坐标设。
		logger.SugaredLogger.Warnf("窗口摆位校准未生效（读回位置未变：%d,%d），退回直接设坐标", beforeX, beforeY)
		runtime.WindowSetPosition(ctx, x, y)
		return
	}
	runtime.WindowSetPosition(ctx, x-originX, y-originY)
	if gotX, gotY := runtime.WindowGetPosition(ctx); gotX != x || gotY != y {
		logger.SugaredLogger.Warnf("窗口摆位未对齐：目标=(%d,%d) 实际=(%d,%d) 工作区原点=(%d,%d)", x, y, gotX, gotY, originX, originY)
	}
}

func windowStartStateName(s options.WindowStartState) string {
	switch s {
	case options.Maximised:
		return "最大化"
	case options.Minimised:
		return "最小化"
	case options.Fullscreen:
		return "全屏"
	default:
		return "正常"
	}
}

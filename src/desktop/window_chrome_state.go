package main

// WB-WINDOW-CHROME（R-WB-175）：观澜自绘窗口的几何状态。
//
// 状态文件是唯一来源：Go 在窗口显示前读它决定位置与启动态，前端在窗口变化时写它。
// 本文件不区分构建标签——解析、夹取与两个绑定在两种构建里都存在；
// 「建窗参数与显示前摆位」由 window_chrome_reactui.go / window_chrome_default.go 分派，
// 默认构建（复盘版）不读文件、不摆位，行为与改动前一致。

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"go-stock/backend/apppath"

	"github.com/wailsapp/wails/v2/pkg/options"
)

const (
	// windowChromeStateVersion 是状态文件的结构版本；未知版本仍按字段读（只增不改字段语义）。
	windowChromeStateVersion = 1
	windowChromeStateFile    = "window-chrome.json"

	// 合法范围：越界值按默认处理。坏数据不该把窗口开到屏幕外，也不该缩成一条缝。
	windowChromeMinWidth  = 320
	windowChromeMinHeight = 240
	windowChromeMaxWidth  = 20000
	windowChromeMaxHeight = 20000
	windowChromeMaxCoord  = 100000

	// 拿不到屏幕尺寸时的兜底几何，与 main 里 getScreenResolution 失败时的兜底一致。
	windowChromeDefaultWidth  = 1412
	windowChromeDefaultHeight = 834
)

// windowRect 是屏幕绝对坐标下的外框几何（像素）。
// 位置来自 WindowGetPosition（绝对坐标），宽高来自 WindowGetSize（Wails 的默认 DPI 逻辑像素）。
type windowRect struct {
	X      int `json:"x"`
	Y      int `json:"y"`
	Width  int `json:"width"`
	Height int `json:"height"`
}

// windowChromeState 是状态文件的结构（版本 1）：
// max 记关闭时是否最大化，normal 记最近一次正常态几何（最大化期间不更新）。
type windowChromeState struct {
	Version int        `json:"version"`
	Max     bool       `json:"max"`
	Normal  windowRect `json:"normal"`
}

// windowChromePlan 是交给 main 的建窗参数，以及显示前要摆的位置。
type windowChromePlan struct {
	Frameless   bool
	StartHidden bool
	Width       int
	Height      int
	StartState  options.WindowStartState
	// Position 非空时，窗口创建后、显示前按这个绝对坐标摆位。
	Position *windowRect
	// StatePath 为空表示这次构建不读不写状态文件。
	StatePath string
}

// currentWindowChrome 由 main 在建窗前算好，启动回调据此摆位并显示。
var currentWindowChrome windowChromePlan

// windowChromeStatePath 返回状态文件路径；测试里换成临时目录。
var windowChromeStatePath = defaultWindowChromeStatePath

func defaultWindowChromeStatePath() string {
	return filepath.Join(apppath.DataDir(), windowChromeStateFile)
}

// defaultWindowChromeState 在没有任何可用记录时给出默认状态：居中摆放交给 Wails，只定宽高。
func defaultWindowChromeState(width, height int) windowChromeState {
	if width < windowChromeMinWidth || width > windowChromeMaxWidth {
		width = windowChromeDefaultWidth
	}
	if height < windowChromeMinHeight || height > windowChromeMaxHeight {
		height = windowChromeDefaultHeight
	}
	return windowChromeState{
		Version: windowChromeStateVersion,
		Normal:  windowRect{Width: width, Height: height},
	}
}

// valid 判断几何是否在合法范围内。
func (r windowRect) valid() bool {
	if r.Width < windowChromeMinWidth || r.Width > windowChromeMaxWidth {
		return false
	}
	if r.Height < windowChromeMinHeight || r.Height > windowChromeMaxHeight {
		return false
	}
	if r.X < -windowChromeMaxCoord || r.X > windowChromeMaxCoord {
		return false
	}
	if r.Y < -windowChromeMaxCoord || r.Y > windowChromeMaxCoord {
		return false
	}
	return true
}

// parseWindowChromeState 宽容解析：未知字段忽略；坏 JSON 或越界几何返回错误，由调用方退回默认值。
func parseWindowChromeState(raw []byte) (windowChromeState, error) {
	var st windowChromeState
	if err := json.Unmarshal(raw, &st); err != nil {
		return windowChromeState{}, fmt.Errorf("窗口状态不是合法 JSON：%w", err)
	}
	if !st.Normal.valid() {
		return windowChromeState{}, fmt.Errorf("窗口状态几何越界：%+v", st.Normal)
	}
	if st.Version <= 0 {
		st.Version = windowChromeStateVersion
	}
	return st, nil
}

// readWindowChromeState 读并解析状态文件。
func readWindowChromeState(path string) (windowChromeState, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return windowChromeState{}, err
	}
	return parseWindowChromeState(raw)
}

// loadWindowChromeState 读状态文件；文件不存在或不可用时返回默认值，第二个返回值为 false。
func loadWindowChromeState(path string, defaultWidth, defaultHeight int) (windowChromeState, bool) {
	st, err := readWindowChromeState(path)
	if err != nil {
		return defaultWindowChromeState(defaultWidth, defaultHeight), false
	}
	return st, true
}

// windowChromeMu 串行化状态文件读写（启动读、前端轮询写、关闭写会并发）。
var windowChromeMu sync.Mutex

// saveWindowChromeState 先校验再原子写（临时文件 + 改名），坏数据不落盘。
func saveWindowChromeState(path string, st windowChromeState) error {
	if !st.Normal.valid() {
		return fmt.Errorf("窗口几何越界，拒绝写入：%+v", st.Normal)
	}
	st.Version = windowChromeStateVersion
	b, err := json.Marshal(st)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("创建数据目录失败：%w", err)
	}

	windowChromeMu.Lock()
	defer windowChromeMu.Unlock()

	tmp, err := os.CreateTemp(dir, ".window-chrome-*.tmp")
	if err != nil {
		return fmt.Errorf("创建临时文件失败：%w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // 改名成功后这里是空操作
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return fmt.Errorf("写临时文件失败：%w", err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("刷盘失败：%w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("关闭临时文件失败：%w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("替换状态文件失败：%w", err)
	}
	return nil
}

// clampWindowRect 把 rect 摆进现存显示器的工作区（monitors 为各显示器工作区的绝对坐标）：
//  1. 完整落在某块工作区内 → 原样返回；
//  2. 否则选交集最大的那块（都不相交时选中心最近的那块），宽高夹到工作区大小，左上角夹进工作区；
//  3. 没有任何显示器信息（非 Windows 或查询失败）→ 原样返回。
func clampWindowRect(r windowRect, monitors []windowRect) windowRect {
	if len(monitors) == 0 {
		return r
	}
	best, bestArea := -1, 0
	for i, m := range monitors {
		if a := intersectionArea(r, m); a > bestArea {
			best, bestArea = i, a
		}
	}
	if bestArea > 0 && containsRect(monitors[best], r) {
		return r
	}
	if best < 0 {
		bestDist := -1
		for i, m := range monitors {
			d := centerDistance2(r, m)
			if bestDist < 0 || d < bestDist {
				best, bestDist = i, d
			}
		}
	}
	m := monitors[best]
	if r.Width > m.Width {
		r.Width = m.Width
	}
	if r.Width < windowChromeMinWidth && m.Width >= windowChromeMinWidth {
		r.Width = windowChromeMinWidth
	}
	if r.Height > m.Height {
		r.Height = m.Height
	}
	if r.Height < windowChromeMinHeight && m.Height >= windowChromeMinHeight {
		r.Height = windowChromeMinHeight
	}
	if r.X < m.X {
		r.X = m.X
	}
	if r.X+r.Width > m.X+m.Width {
		r.X = m.X + m.Width - r.Width
	}
	if r.Y < m.Y {
		r.Y = m.Y
	}
	if r.Y+r.Height > m.Y+m.Height {
		r.Y = m.Y + m.Height - r.Height
	}
	return r
}

func containsRect(outer, inner windowRect) bool {
	return inner.X >= outer.X && inner.Y >= outer.Y &&
		inner.X+inner.Width <= outer.X+outer.Width &&
		inner.Y+inner.Height <= outer.Y+outer.Height
}

func intersectionArea(a, b windowRect) int {
	left := max(a.X, b.X)
	top := max(a.Y, b.Y)
	right := min(a.X+a.Width, b.X+b.Width)
	bottom := min(a.Y+a.Height, b.Y+b.Height)
	if right <= left || bottom <= top {
		return 0
	}
	return (right - left) * (bottom - top)
}

func centerDistance2(a, b windowRect) int {
	dx := (a.X + a.Width/2) - (b.X + b.Width/2)
	dy := (a.Y + a.Height/2) - (b.Y + b.Height/2)
	return dx*dx + dy*dy
}

// GetWindowChromeState 返回 window-chrome.json 全文（字符串）；
// 文件不存在时返回默认值 JSON，不报错。前端只用它做诊断，不改窗口几何。
func (a *App) GetWindowChromeState() (string, error) {
	path := windowChromeStatePath()
	raw, err := os.ReadFile(path)
	if err == nil {
		return string(raw), nil
	}
	if !os.IsNotExist(err) {
		return "", err
	}
	def := defaultWindowChromeState(windowChromeDefaultWidth, windowChromeDefaultHeight)
	b, err := json.Marshal(def)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// SaveWindowChromeState 校验后原子写 window-chrome.json；前端传完整 JSON 文本。
func (a *App) SaveWindowChromeState(state string) error {
	st, err := parseWindowChromeState([]byte(state))
	if err != nil {
		return err
	}
	return saveWindowChromeState(windowChromeStatePath(), st)
}

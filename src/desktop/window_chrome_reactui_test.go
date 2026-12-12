package main

// WB-WINDOW-CHROME（R-WB-175）判据 d 的决策层：reactui 建窗参数怎么从状态文件来。
// 「窗口真的落在哪里」由启动实测给数值（回执 receipt-go.md）；这里钉住的是建窗前的那份判断：
// 文件缺省不摆位、正常态要摆位并隐藏建窗、最大化要直接以最大化起始且仍带着正常态几何。

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/wailsapp/wails/v2/pkg/options"
)

func swapWindowChromePath(t *testing.T, path string) {
	t.Helper()
	prev := windowChromeStatePath
	windowChromeStatePath = func() string { return path }
	t.Cleanup(func() { windowChromeStatePath = prev })
}

func writeStateFile(t *testing.T, path string, st windowChromeState) {
	t.Helper()
	b, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestWindowChromeBootWithoutStateFileRejectsTinyDimensions(t *testing.T) {
	for _, size := range [][2]int{{160, 28}, {160, 800}, {1200, 28}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "window-chrome.json")
			swapWindowChromePath(t, path)
			plan := windowChromeBoot(size[0], size[1])
			if plan.Width < windowChromeMinWidth || plan.Height < windowChromeMinHeight {
				t.Fatalf("missing state restored a tiny window: %dx%d", plan.Width, plan.Height)
			}
			if size[0] == 1200 && plan.Width != 1200 || size[1] == 800 && plan.Height != 800 {
				t.Fatalf("valid dimension must be retained: %dx%d", plan.Width, plan.Height)
			}
			if plan.Position != nil || plan.StartHidden || plan.StartState != options.Normal {
				t.Fatalf("missing state must retain normal visible startup: %+v", plan)
			}
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatalf("boot must not write a state file: %v", err)
			}
		})
	}
}

func TestWindowChromeBootWithoutStateFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "window-chrome.json")
	swapWindowChromePath(t, path)

	plan := windowChromeBoot(1200, 800)
	if !plan.Frameless {
		t.Error("reactui 构建应无边框")
	}
	if plan.StartHidden {
		t.Error("没有状态文件时不该隐藏建窗（没有位置要摆）")
	}
	if plan.Position != nil {
		t.Errorf("没有状态文件时不该摆位：%+v", *plan.Position)
	}
	if plan.Width != 1200 || plan.Height != 800 {
		t.Errorf("宽高应沿用调用方默认值，实际 %dx%d", plan.Width, plan.Height)
	}
	if plan.StartState != options.Normal {
		t.Errorf("起始态应为正常，实际 %v", plan.StartState)
	}
}

func TestWindowChromeBootNormalState(t *testing.T) {
	path := filepath.Join(t.TempDir(), "window-chrome.json")
	swapWindowChromePath(t, path)
	writeStateFile(t, path, windowChromeState{
		Version: 1,
		Max:     false,
		Normal:  windowRect{X: 120, Y: 90, Width: 1000, Height: 700},
	})

	plan := windowChromeBoot(1200, 800)
	if plan.StartState != options.Normal {
		t.Errorf("正常态关闭的记录应以正常态启动，实际 %v", plan.StartState)
	}
	if !plan.StartHidden {
		t.Error("要摆位就应该先隐藏建窗，显示前再摆好")
	}
	if plan.Position == nil || *plan.Position != (windowRect{X: 120, Y: 90, Width: 1000, Height: 700}) {
		t.Errorf("位置/宽高没有按记录来：%+v", plan.Position)
	}
	if plan.Width != 1000 || plan.Height != 700 {
		t.Errorf("建窗宽高应取记录的正常态几何，实际 %dx%d", plan.Width, plan.Height)
	}
}

func TestWindowChromeBootMaximisedState(t *testing.T) {
	path := filepath.Join(t.TempDir(), "window-chrome.json")
	swapWindowChromePath(t, path)
	writeStateFile(t, path, windowChromeState{
		Version: 1,
		Max:     true,
		Normal:  windowRect{X: 200, Y: 100, Width: 1100, Height: 780},
	})

	plan := windowChromeBoot(1200, 800)
	if plan.StartState != options.Maximised {
		t.Errorf("最大化关闭的记录应以最大化启动，实际 %v", plan.StartState)
	}
	if !plan.StartHidden {
		t.Error("最大化启动也要先隐藏，避免先出现小窗再跳最大化")
	}
	// 最大化时仍按正常态几何建窗：系统最大化时把它记成还原矩形
	if plan.Width != 1100 || plan.Height != 780 {
		t.Errorf("最大化启动的建窗宽高应为正常态几何，实际 %dx%d", plan.Width, plan.Height)
	}
	if plan.Position == nil || *plan.Position != (windowRect{X: 200, Y: 100, Width: 1100, Height: 780}) {
		t.Errorf("最大化启动也要先摆到正常态位置：%+v", plan.Position)
	}
}

// 坏记录：按默认走，不摆位、不隐藏，也不覆盖用户文件。
func TestWindowChromeBootIgnoresBrokenState(t *testing.T) {
	path := filepath.Join(t.TempDir(), "window-chrome.json")
	swapWindowChromePath(t, path)
	if err := os.WriteFile(path, []byte(`{"normal":{"width":1}}`), 0o644); err != nil {
		t.Fatal(err)
	}

	plan := windowChromeBoot(1200, 800)
	if plan.StartHidden || plan.Position != nil || plan.StartState != options.Normal {
		t.Fatalf("坏记录应退回默认行为：%+v", plan)
	}
	raw, err := os.ReadFile(path)
	if err != nil || string(raw) != `{"normal":{"width":1}}` {
		t.Fatalf("启动读不该改写用户文件：%s", raw)
	}
}

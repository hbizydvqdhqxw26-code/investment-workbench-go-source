//go:build !reactui

package main

import (
	"os"
	"strings"
	"testing"
)

// 用户可见的程序名（WB-TRAY-NAME-20261109-01）：观澜实例显示「观澜」，复盘版逐字保持「go-stock」。
func TestAppDisplayName(t *testing.T) {
	cases := []struct {
		name, instance, title, wantName, wantTitle string
	}{
		{"复盘版（两个环境变量都不设）", "", "", "go-stock", "投研工作台（复盘版） （测试声明）"},
		{"观澜实例", "react-test", "", "观澜", "观澜 （测试声明）"},
		{"显式标题优先", "react-test", "我的观澜", "我的观澜", "我的观澜"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("GO_STOCK_INSTANCE", c.instance)
			t.Setenv("GO_STOCK_TITLE", c.title)
			OFFICIAL_STATEMENT = "（测试声明）"
			if got := appDisplayName(); got != c.wantName {
				t.Errorf("appDisplayName() = %q，期望 %q", got, c.wantName)
			}
			if got := appWindowTitle(); got != c.wantTitle {
				t.Errorf("appWindowTitle() = %q，期望 %q", got, c.wantTitle)
			}
		})
	}
}

// 托盘、通知、关闭确认框不许再写死 go-stock；单实例锁 ID 必须还是改名前的值。
func TestVisibleNameComesFromHelper(t *testing.T) {
	read := func(name string) string {
		t.Helper()
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("读 %s 失败：%v", name, err)
		}
		return string(b)
	}
	windows := read("app_windows.go")
	for _, literal := range []string{`SetTitle("go-stock")`, `SetTooltip("go-stock`, `Title:    "go-stock"`, `AppID:    "go-stock"`} {
		if strings.Contains(windows, literal) {
			t.Errorf("app_windows.go 里又写死了 %s，用户可见名字要走 appDisplayName()", literal)
		}
	}
	main := read("main.go")
	if !strings.Contains(main, `instanceID := "go-stock-review-fork"`) {
		t.Error("main.go 的单实例锁 ID 不是 go-stock-review-fork（改名会多起实例）")
	}
}

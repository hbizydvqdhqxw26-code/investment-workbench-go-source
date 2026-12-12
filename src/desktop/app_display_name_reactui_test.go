//go:build reactui

package main

import "testing"

func TestReactUIAppDisplayName(t *testing.T) {
	previous := OFFICIAL_STATEMENT
	OFFICIAL_STATEMENT = "（测试声明）"
	t.Cleanup(func() { OFFICIAL_STATEMENT = previous })
	for _, tc := range []struct {
		name, instance, title, wantName, wantTitle string
	}{
		{"direct launch", "", "", "观澜", "观澜 （测试声明）"},
		{"blank environment", "  ", "  ", "观澜", "观澜 （测试声明）"},
		{"named instance", "candidate", "", "观澜", "观澜 （测试声明）"},
		{"explicit title", "", " 我的观澜 ", "我的观澜", "我的观澜"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("GO_STOCK_INSTANCE", tc.instance)
			t.Setenv("GO_STOCK_TITLE", tc.title)
			if got := appDisplayName(); got != tc.wantName {
				t.Errorf("appDisplayName()=%q want=%q", got, tc.wantName)
			}
			if got := appWindowTitle(); got != tc.wantTitle {
				t.Errorf("appWindowTitle()=%q want=%q", got, tc.wantTitle)
			}
		})
	}
}

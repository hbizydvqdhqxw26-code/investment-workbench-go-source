package main

import (
	"os"
	"strings"
)

// appDisplayName 用户看得见的程序名（托盘、系统通知、对话框、提示文案）。
//
// 口径与窗口标题同一个开关：GO_STOCK_INSTANCE 非空的是观澜实例，显示「观澜」；
// GO_STOCK_TITLE 显式指定了标题就跟着它走；都不设时按构建标签取默认名。
// 这里只管显示名——单实例锁 ID、数据目录、进程名、图标都不在它的范围内。
func appDisplayName() string {
	if s := strings.TrimSpace(os.Getenv("GO_STOCK_TITLE")); s != "" {
		return s
	}
	if strings.TrimSpace(os.Getenv("GO_STOCK_INSTANCE")) != "" {
		return "观澜"
	}
	return defaultAppDisplayName
}

// appWindowTitle 窗口标题：观澜实例带正式声明，复盘版沿用「投研工作台（复盘版）」。
func appWindowTitle() string {
	if s := strings.TrimSpace(os.Getenv("GO_STOCK_TITLE")); s != "" {
		return s
	}
	if strings.TrimSpace(os.Getenv("GO_STOCK_INSTANCE")) != "" {
		return "观澜 " + OFFICIAL_STATEMENT
	}
	return defaultAppWindowTitle + " " + OFFICIAL_STATEMENT
}

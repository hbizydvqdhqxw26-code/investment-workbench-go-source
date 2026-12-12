//go:build linux
// +build linux

package data

// AlertWindowsApi Linux 实现：通过 beeep（D-Bus/notify-send）发送桌面通知。
// 类型名与 Windows/macOS 保持一致，供 app.go 等平台无关代码统一调用。
type AlertWindowsApi struct {
	AppID string
	// 窗口标题
	Title string
	// 窗口内容
	Content string
	// 窗口图标
	Icon string
}

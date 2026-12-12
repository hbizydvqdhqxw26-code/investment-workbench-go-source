//go:build windows

package main

import "testing"

// go test 进程自己没有可见的 Wails 窗口：这里只验证枚举/找窗口这条链不 panic、错误信息可读。
// PrintWindow + GetDIBits 那段要真窗口才走得到，交给测试实例（真机）验。
func TestCaptureAppWindowPNGWithoutWindow(t *testing.T) {
	png, err := captureAppWindowPNG()
	if err != nil {
		t.Logf("测试进程没有可截窗口（预期）：%v", err)
		return
	}
	if len(png) < 8 || string(png[1:4]) != "PNG" {
		t.Fatalf("返回的不是 PNG：%d 字节", len(png))
	}
	t.Logf("截到窗口，PNG %d 字节", len(png))
}

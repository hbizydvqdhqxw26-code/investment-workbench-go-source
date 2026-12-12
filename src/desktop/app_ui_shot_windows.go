//go:build windows

package main

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/png"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// 抓当前进程的主窗口（PrintWindow + PW_RENDERFULLCONTENT），编码成 PNG。
// 一键报问题用它把「我看到的样子」一并交给开发者；抓不到不算失败，JSON 照写并记 screenshot_error。

var (
	user32 = syscall.NewLazyDLL("user32.dll")
	gdi32  = syscall.NewLazyDLL("gdi32.dll")

	procEnumWindows        = user32.NewProc("EnumWindows")
	procGetWindowRect      = user32.NewProc("GetWindowRect")
	procGetWindowTextLen   = user32.NewProc("GetWindowTextLengthW")
	procGetWindow          = user32.NewProc("GetWindow")
	procGetWindowDC        = user32.NewProc("GetWindowDC")
	procReleaseDC          = user32.NewProc("ReleaseDC")
	procPrintWindow        = user32.NewProc("PrintWindow")
	procIsIconic           = user32.NewProc("IsIconic")
	procCreateCompatibleDC = gdi32.NewProc("CreateCompatibleDC")
	procCreateCompatBitmap = gdi32.NewProc("CreateCompatibleBitmap")
	procSelectObject       = gdi32.NewProc("SelectObject")
	procGetDIBits          = gdi32.NewProc("GetDIBits")
	procDeleteObject       = gdi32.NewProc("DeleteObject")
	procDeleteDC           = gdi32.NewProc("DeleteDC")
)

type rect struct{ Left, Top, Right, Bottom int32 }

type bitmapInfoHeader struct {
	Size          uint32
	Width         int32
	Height        int32
	Planes        uint16
	BitCount      uint16
	Compression   uint32
	SizeImage     uint32
	XPelsPerMeter int32
	YPelsPerMeter int32
	ClrUsed       uint32
	ClrImportant  uint32
}

// captureAppWindowPNG 截本进程当前可见、有标题的最大窗口（Wails 主窗口）。
// 窗口最小化、找不到窗口、PrintWindow 失败都返回错误，由上层写进 screenshot_error。
func captureAppWindowPNG() ([]byte, error) {
	hwnd, err := findAppWindow()
	if err != nil {
		return nil, err
	}
	if iconic, _, _ := procIsIconic.Call(uintptr(hwnd)); iconic != 0 {
		return nil, errors.New("窗口最小化或不可见，截不到画面")
	}
	var r rect
	if ok, _, callErr := procGetWindowRect.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&r))); ok == 0 {
		return nil, fmt.Errorf("取窗口尺寸失败：%v", callErr)
	}
	width, height := int(r.Right-r.Left), int(r.Bottom-r.Top)
	if width <= 0 || height <= 0 {
		return nil, fmt.Errorf("窗口尺寸为 %dx%d", width, height)
	}

	hdcWindow, _, _ := procGetWindowDC.Call(uintptr(hwnd))
	if hdcWindow == 0 {
		return nil, errors.New("取窗口 DC 失败")
	}
	defer procReleaseDC.Call(uintptr(hwnd), hdcWindow)

	hdcMem, _, _ := procCreateCompatibleDC.Call(hdcWindow)
	if hdcMem == 0 {
		return nil, errors.New("创建内存 DC 失败")
	}
	defer procDeleteDC.Call(hdcMem)

	hBitmap, _, _ := procCreateCompatBitmap.Call(hdcWindow, uintptr(width), uintptr(height))
	if hBitmap == 0 {
		return nil, errors.New("创建位图失败")
	}
	defer procDeleteObject.Call(hBitmap)
	procSelectObject.Call(hdcMem, hBitmap)

	// PW_RENDERFULLCONTENT=2：让 WebView2 这类走 GPU 合成的子窗口也画进来
	const pwRenderFullContent = 2
	if ok, _, callErr := procPrintWindow.Call(uintptr(hwnd), hdcMem, pwRenderFullContent); ok == 0 {
		return nil, fmt.Errorf("PrintWindow 失败：%v", callErr)
	}

	bmi := bitmapInfoHeader{
		Size:        uint32(unsafe.Sizeof(bitmapInfoHeader{})),
		Width:       int32(width),
		Height:      -int32(height), // 负数：自上而下，省得再翻转一遍
		Planes:      1,
		BitCount:    32,
		Compression: 0, // BI_RGB
	}
	stride := width * 4
	buf := make([]byte, stride*height)
	if got, _, callErr := procGetDIBits.Call(hdcMem, hBitmap, 0, uintptr(height),
		uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&bmi)), 0 /*DIB_RGB_COLORS*/); got == 0 {
		return nil, fmt.Errorf("GetDIBits 失败：%v", callErr)
	}

	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		row := buf[y*stride : (y+1)*stride]
		for x := 0; x < width; x++ {
			b, g, rr := row[x*4], row[x*4+1], row[x*4+2]
			i := y*img.Stride + x*4
			img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = rr, g, b, 0xff
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return nil, fmt.Errorf("编码 PNG 失败：%v", err)
	}
	return out.Bytes(), nil
}

// findAppWindow 在本进程的顶层窗口里挑一个可见、有标题、面积最大的（Wails 主窗口）。
func findAppWindow() (windows.HWND, error) {
	pid := uint32(windows.GetCurrentProcessId())
	var best windows.HWND
	bestArea := int64(0)
	cb := syscall.NewCallback(func(hwnd windows.HWND, _ uintptr) uintptr {
		var winPid uint32
		if _, err := windows.GetWindowThreadProcessId(hwnd, &winPid); err != nil || winPid != pid {
			return 1 // 继续枚举
		}
		if !windows.IsWindowVisible(hwnd) {
			return 1
		}
		if n, _, _ := procGetWindowTextLen.Call(uintptr(hwnd)); n == 0 {
			return 1
		}
		// 只要顶层窗口：有 owner 的通常是对话框/工具条
		if owner, _, _ := procGetWindow.Call(uintptr(hwnd), 4 /*GW_OWNER*/); owner != 0 {
			return 1
		}
		var r rect
		if ok, _, _ := procGetWindowRect.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&r))); ok == 0 {
			return 1
		}
		area := int64(r.Right-r.Left) * int64(r.Bottom-r.Top)
		if area > bestArea {
			best, bestArea = hwnd, area
		}
		return 1
	})
	if err := windows.EnumWindows(cb, nil); err != nil {
		return 0, fmt.Errorf("枚举窗口失败：%v", err)
	}
	if best == 0 {
		return 0, errors.New("没找到本进程的可见窗口")
	}
	return best, nil
}

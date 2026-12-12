package main

// WB-WINDOW-CHROME（R-WB-175）判据 c/d 的 Go 侧：状态文件怎么解析、怎么夹回显示器、绑定怎么读写。
// 这里测的是真文件读写与纯函数判断；「窗口真的摆在哪里」由启动实测（回执 receipt-go.md）给数值。

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestParseWindowChromeState(t *testing.T) {
	// 正常记录
	st, err := parseWindowChromeState([]byte(`{"version":1,"max":true,"normal":{"x":100,"y":80,"width":1412,"height":834}}`))
	if err != nil {
		t.Fatalf("合法记录解析失败：%v", err)
	}
	if !st.Max || st.Normal.X != 100 || st.Normal.Y != 80 || st.Normal.Width != 1412 || st.Normal.Height != 834 {
		t.Fatalf("解析结果不对：%+v", st)
	}

	// 未知字段忽略（将来前端多写字段不该让窗口退回默认）
	if _, err := parseWindowChromeState([]byte(`{"version":1,"max":false,"normal":{"x":0,"y":0,"width":900,"height":600},"extra":{"a":1},"theme":"dark"}`)); err != nil {
		t.Fatalf("带未知字段的记录被拒：%v", err)
	}

	bad := map[string]string{
		"坏 JSON":    `{"version":1,`,
		"宽度为 0":     `{"version":1,"normal":{"x":0,"y":0,"width":0,"height":834}}`,
		"宽高超上限":     `{"version":1,"normal":{"x":0,"y":0,"width":99999,"height":834}}`,
		"坐标越界":      `{"version":1,"normal":{"x":9999999,"y":0,"width":900,"height":600}}`,
		"没有 normal": `{"version":1,"max":true}`,
	}
	for name, raw := range bad {
		if _, err := parseWindowChromeState([]byte(raw)); err == nil {
			t.Errorf("%s：应当拒绝，实际接受了", name)
		}
	}
}

func TestDefaultWindowChromeState(t *testing.T) {
	st := defaultWindowChromeState(0, 0)
	if st.Normal.Width != windowChromeDefaultWidth || st.Normal.Height != windowChromeDefaultHeight {
		t.Fatalf("非法宽高没有退回兜底值：%+v", st.Normal)
	}
	if st.Version != windowChromeStateVersion || st.Max {
		t.Fatalf("默认状态不对：%+v", st)
	}
	st = defaultWindowChromeState(1000, 700)
	if st.Normal.Width != 1000 || st.Normal.Height != 700 {
		t.Fatalf("合法宽高被改写：%+v", st.Normal)
	}
}

func TestSaveLoadWindowChromeStateRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "window-chrome.json")

	// 文件不存在：load 返回默认值，并且第二个返回值为 false
	if _, ok := loadWindowChromeState(path, 1200, 800); ok {
		t.Fatal("文件不存在却报告有记录")
	}

	want := windowChromeState{Version: windowChromeStateVersion, Max: true, Normal: windowRect{X: 40, Y: 60, Width: 1600, Height: 900}}
	if err := saveWindowChromeState(path, want); err != nil {
		t.Fatalf("写入失败：%v", err)
	}
	got, ok := loadWindowChromeState(path, 1200, 800)
	if !ok || got != want {
		t.Fatalf("读回不一致：got=%+v ok=%v want=%+v", got, ok, want)
	}

	// 原子写：目录里只剩这一个文件，没有 .tmp 残留
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "window-chrome.json" {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Fatalf("写完后目录里应只有状态文件，实际：%v", names)
	}

	// 坏值不落盘：文件保持上一次合法内容
	if err := saveWindowChromeState(path, windowChromeState{Normal: windowRect{Width: 0, Height: 0}}); err == nil {
		t.Fatal("越界几何应被拒绝")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var after windowChromeState
	if err := json.Unmarshal(raw, &after); err != nil || after != want {
		t.Fatalf("坏写入动了文件：%s", raw)
	}
}

func TestClampWindowRect(t *testing.T) {
	primary := windowRect{X: 0, Y: 0, Width: 1920, Height: 1040} // 工作区（任务栏已去掉）
	secondary := windowRect{X: 1920, Y: 0, Width: 1280, Height: 1000}

	cases := []struct {
		name     string
		rect     windowRect
		monitors []windowRect
		want     windowRect
	}{
		{
			name:     "完整落在主屏内：原样",
			rect:     windowRect{X: 100, Y: 80, Width: 1412, Height: 834},
			monitors: []windowRect{primary},
			want:     windowRect{X: 100, Y: 80, Width: 1412, Height: 834},
		},
		{
			name:     "副屏上的窗口：仍原样（不被拉回主屏）",
			rect:     windowRect{X: 2000, Y: 50, Width: 1000, Height: 700},
			monitors: []windowRect{primary, secondary},
			want:     windowRect{X: 2000, Y: 50, Width: 1000, Height: 700},
		},
		{
			name:     "副屏拔掉后：夹回主屏右下角以内",
			rect:     windowRect{X: 2400, Y: 100, Width: 1000, Height: 700},
			monitors: []windowRect{primary},
			want:     windowRect{X: 920, Y: 100, Width: 1000, Height: 700},
		},
		{
			name:     "窗口比工作区还大：先夹尺寸再夹左上角",
			rect:     windowRect{X: -50, Y: 0, Width: 3000, Height: 1600},
			monitors: []windowRect{primary},
			want:     windowRect{X: 0, Y: 0, Width: 1920, Height: 1040},
		},
		{
			name:     "位置在屏幕左侧外：贴左边",
			rect:     windowRect{X: -300, Y: 40, Width: 900, Height: 600},
			monitors: []windowRect{primary},
			want:     windowRect{X: 0, Y: 40, Width: 900, Height: 600},
		},
		{
			name:     "没有任何显示器信息：原样放行",
			rect:     windowRect{X: 5000, Y: 40, Width: 900, Height: 600},
			monitors: nil,
			want:     windowRect{X: 5000, Y: 40, Width: 900, Height: 600},
		},
	}
	for _, c := range cases {
		if got := clampWindowRect(c.rect, c.monitors); got != c.want {
			t.Errorf("%s：clampWindowRect(%+v) = %+v，期望 %+v", c.name, c.rect, got, c.want)
		}
	}
}

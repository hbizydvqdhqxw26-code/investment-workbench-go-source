package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// T7 一键报问题：整包原样落盘、截图在旁边、超 2 MB 只截尾不拒收、同名只追加不覆盖。

func fixedNow() time.Time {
	return time.Date(2026, 11, 7, 20, 30, 15, 0, time.Local)
}

func readFeedback(t *testing.T, dir, name string) map[string]any {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatalf("读 %s 失败：%v", name, err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("%s 不是合法 JSON：%v\n%s", name, err, b)
	}
	return m
}

// 只收 JSON 对象：数组、字符串、null、坏 JSON 都拒收，且一个文件都不写。
func TestReportUiIssueRejectsNonObject(t *testing.T) {
	for _, payload := range []string{"", "   ", "[]", `[{"a":1}]`, `"hello"`, "null", "{}bad", "42"} {
		dir := t.TempDir()
		_, err := reportUiIssueWith(dir, fixedNow(), payload, nil)
		if err == nil {
			t.Errorf("payload %.20q 应该被拒", payload)
		}
		entries, _ := os.ReadDir(dir)
		if len(entries) != 0 {
			t.Errorf("payload %.20q 被拒后仍写了 %d 个文件", payload, len(entries))
		}
	}
}

// 正常的包：内容原样保留，只补信封字段；截图与 JSON 同 base 名。
func TestReportUiIssueWritesPayloadVerbatim(t *testing.T) {
	dir := t.TempDir()
	payload := `{
		"title": "盘口页脚来源不对",
		"detail": "页脚写新浪，数据其实来自腾讯",
		"uiState": {"tab": "market", "panels": [{"id": "p1", "type": "orderbook"}]},
		"ops": [{"id": "canvas.setLayout", "at": "20:29:58"}],
		"consoleErrors": ["TypeError: x is undefined"],
		"target": {"panelId": "p1", "text": "截至 16:14:18 · 新浪"},
		"url": "wb://market",
		"ts": "2026-11-07T20:30:00+08:00"
	}`
	pngBytes := []byte("\x89PNG\r\n\x1a\n fake")
	name, err := reportUiIssueWith(dir, fixedNow(), payload, func() ([]byte, error) { return pngBytes, nil })
	if err != nil {
		t.Fatalf("写包失败：%v", err)
	}
	base := strings.TrimSuffix(name, ".json")
	if base != "20261107-203015-ui" {
		t.Errorf("文件名 %q，期望 20261107-203015-ui.json", name)
	}
	m := readFeedback(t, dir, name)
	if m["id"] != base || m["kind"] != "ui" {
		t.Errorf("信封字段不对：id=%v kind=%v", m["id"], m["kind"])
	}
	if m["time"] != "2026-11-07 20:30:15" {
		t.Errorf("time = %v", m["time"])
	}
	if m["title"] != "盘口页脚来源不对" || m["url"] != "wb://market" {
		t.Errorf("包内容被改：%v", m)
	}
	uiState, _ := m["uiState"].(map[string]any)
	if uiState["tab"] != "market" {
		t.Errorf("uiState 没原样保存：%v", m["uiState"])
	}
	if ops, _ := m["ops"].([]any); len(ops) != 1 {
		t.Errorf("ops 条数 = %d，期望 1", len(ops))
	}
	if m["screenshot"] != base+".png" {
		t.Errorf("screenshot = %v，期望 %s.png", m["screenshot"], base)
	}
	shot, err := os.ReadFile(filepath.Join(dir, base+".png"))
	if err != nil || string(shot) != string(pngBytes) {
		t.Errorf("截图没落盘或内容不对：%v", err)
	}
	if _, ok := m["truncated"]; ok {
		t.Errorf("没超限不该写 truncated：%v", m["truncated"])
	}
}

// 截图失败不挡上报：JSON 照写，包里记 screenshot_error。
func TestReportUiIssueScreenshotFailureStillWrites(t *testing.T) {
	dir := t.TempDir()
	name, err := reportUiIssueWith(dir, fixedNow(), `{"title":"看不到窗口"}`, func() ([]byte, error) {
		return nil, errors.New("窗口最小化或不可见，截不到画面")
	})
	if err != nil {
		t.Fatalf("截图失败不该让上报失败：%v", err)
	}
	m := readFeedback(t, dir, name)
	if s, _ := m["screenshot_error"].(string); !strings.Contains(s, "窗口最小化") {
		t.Errorf("screenshot_error = %v", m["screenshot_error"])
	}
	if _, ok := m["screenshot"]; ok {
		t.Errorf("截图失败时不该写 screenshot 键：%v", m["screenshot"])
	}
}

// 超过 2 MB：先截 ops/consoleErrors 的尾部，标 truncated，包本身仍然可读、uiState 不丢。
func TestReportUiIssueTruncatesLargeArrays(t *testing.T) {
	dir := t.TempDir()
	big := strings.Repeat("x", 1000)
	var ops, console []string
	for i := 0; i < 2000; i++ {
		ops = append(ops, `{"i":`+strconv.Itoa(i)+`,"text":"`+big+`"}`)
		console = append(console, `"`+big+`"`)
	}
	payload := `{"title":"很大","uiState":{"tab":"market"},"ops":[` + strings.Join(ops, ",") + `],"consoleErrors":[` + strings.Join(console, ",") + `]}`
	if len(payload) <= uiIssueMaxBytes {
		t.Fatalf("用例包只有 %d 字节，不够触发截断", len(payload))
	}

	name, err := reportUiIssueWith(dir, fixedNow(), payload, nil)
	if err != nil {
		t.Fatalf("超限包不该被拒：%v", err)
	}
	st, err := os.Stat(filepath.Join(dir, name))
	if err != nil {
		t.Fatalf("没写文件：%v", err)
	}
	if st.Size() > uiIssueMaxBytes {
		t.Errorf("落盘 %d 字节，超过 2 MB", st.Size())
	}
	m := readFeedback(t, dir, name)
	if m["truncated"] != true {
		t.Errorf("应标 truncated:true，实际 %v", m["truncated"])
	}
	note, _ := m["truncated_note"].(string)
	if !strings.Contains(note, "ops 丢尾") || !strings.Contains(note, "consoleErrors 丢尾") {
		t.Errorf("truncated_note 没说明丢了什么：%q", note)
	}
	if uiState, _ := m["uiState"].(map[string]any); uiState["tab"] != "market" {
		t.Errorf("截断不该动 uiState：%v", m["uiState"])
	}
	if opsLeft, _ := m["ops"].([]any); len(opsLeft) == 0 {
		t.Errorf("ops 不该被清空（只截尾）")
	}
}

// 前端真实形状：ops 是 history.list 的结果 {total, nextUndo, ops:[…]}，最大的字段藏在 ops.ops 里。
// WB-040：只认数组形状时，这个包会被整包拒收（报「仍有 12 MB」），一个文件都不写。
func TestReportUiIssueTruncatesNestedOps(t *testing.T) {
	dir := t.TempDir()
	big := strings.Repeat("x", 2400)
	item := `{"id":"canvas.setLayout","at":"2026-11-07T21:48:10+08:00","detail":"` + big + `"}`
	ops := make([]string, 0, 5000)
	for i := 0; i < 5000; i++ {
		ops = append(ops, item)
	}
	payload := `{"title":"真实形状","note":{"title":"盘口不对","detail":"页脚写新浪"},"ops":{"total":5000,"nextUndo":3,"ops":[` +
		strings.Join(ops, ",") + `]}}`
	if len(payload) < 5*uiIssueMaxBytes {
		t.Fatalf("用例包只有 %d 字节，不够真实场景（~12 MB）", len(payload))
	}

	name, err := reportUiIssueWith(dir, fixedNow(), payload, nil)
	if err != nil {
		t.Fatalf("真实形状的超限包被拒了：%v", err)
	}
	st, err := os.Stat(filepath.Join(dir, name))
	if err != nil {
		t.Fatalf("没写文件：%v", err)
	}
	if st.Size() > uiIssueMaxBytes {
		t.Errorf("落盘 %d 字节，超过 2 MB", st.Size())
	}
	m := readFeedback(t, dir, name)
	if m["truncated"] != true {
		t.Fatalf("应标 truncated:true：%v", m["truncated"])
	}
	note, _ := m["truncated_note"].(string)
	if !strings.Contains(note, "ops.ops 丢尾") {
		t.Errorf("truncated_note 应按真实形状写到 ops.ops：%q", note)
	}
	wrapper, ok := m["ops"].(map[string]any)
	if !ok {
		t.Fatalf("ops 应保持对象形状，实际 %T：%v", m["ops"], m["ops"])
	}
	if wrapper["total"] != float64(5000) || wrapper["nextUndo"] != float64(3) {
		t.Errorf("包装字段被改：total=%v nextUndo=%v", wrapper["total"], wrapper["nextUndo"])
	}
	left, _ := wrapper["ops"].([]any)
	if len(left) == 0 || len(left) >= 5000 {
		t.Errorf("ops.ops 应被截尾而不是清空/不动，剩 %d 条", len(left))
	}
	if !strings.Contains(note, strconv.Itoa(5000-len(left))) {
		t.Errorf("truncated_note 里应写丢掉 %d 条：%q", 5000-len(left), note)
	}
	// 其余字段原样：note 是前端自己的字段，不该被当成 detail 截
	noteObj, _ := m["note"].(map[string]any)
	if noteObj["title"] != "盘口不对" || noteObj["detail"] != "页脚写新浪" {
		t.Errorf("其它字段被改：%v", m["note"])
	}
}

// 列表都截空还不够时继续截长文本（detail），仍然不拒收。
func TestReportUiIssueTruncatesLongDetail(t *testing.T) {
	dir := t.TempDir()
	payload := `{"title":"detail 太大","detail":"` + strings.Repeat("长", 1200000) + `"}`
	name, err := reportUiIssueWith(dir, fixedNow(), payload, nil)
	if err != nil {
		t.Fatalf("超限包不该被拒：%v", err)
	}
	st, _ := os.Stat(filepath.Join(dir, name))
	if st.Size() > uiIssueMaxBytes {
		t.Errorf("落盘 %d 字节，超过 2 MB", st.Size())
	}
	m := readFeedback(t, dir, name)
	if m["truncated"] != true {
		t.Errorf("应标 truncated:true")
	}
	note, _ := m["truncated_note"].(string)
	if !strings.Contains(note, "detail 截到") {
		t.Errorf("truncated_note 没说明 detail 被截：%q", note)
	}
}

// 同一秒内重复上报：换名追加，不覆盖，先写的那份内容不变。
func TestReportUiIssueDoesNotOverwrite(t *testing.T) {
	dir := t.TempDir()
	first, err := reportUiIssueWith(dir, fixedNow(), `{"title":"第一次"}`, nil)
	if err != nil {
		t.Fatalf("第一次失败：%v", err)
	}
	before, _ := os.ReadFile(filepath.Join(dir, first))
	second, err := reportUiIssueWith(dir, fixedNow(), `{"title":"第二次"}`, nil)
	if err != nil {
		t.Fatalf("第二次失败：%v", err)
	}
	if first == second {
		t.Fatalf("同名文件被覆盖：%s", first)
	}
	if !strings.HasPrefix(second, strings.TrimSuffix(first, ".json")+"-") {
		t.Errorf("第二次应换名追加，得到 %s（第一次 %s）", second, first)
	}
	after, _ := os.ReadFile(filepath.Join(dir, first))
	if string(before) != string(after) {
		t.Errorf("第一条内容被改了")
	}
	if readFeedback(t, dir, second)["title"] != "第二次" {
		t.Errorf("第二条内容不对")
	}
	// 同名不会丢：两个 JSON 都在
	if entries, _ := os.ReadDir(dir); len(entries) != 2 {
		t.Errorf("目录里 %d 个文件，期望 2", len(entries))
	}
}

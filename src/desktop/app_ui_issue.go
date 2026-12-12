package main

import (
	"encoding/json"
	"fmt"
	"go-stock/backend/apppath"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// 工作台·一键报问题（T7）：前端把当前界面状态（ui.getState）、最近操作、控制台错误和光标下的
// 容器打成一个 JSON 包调过来，这里原样落盘到实例数据目录的 agent-feedback/，顺手存一张窗口截图。
//
// 只追加、不覆盖：起名冲突就用 -1、-2；不写别的目录，不改数据、不改历史。
// 包是主要产物：截图失败也照写 JSON，并在包里记 screenshot_error。
// 整包上限 2 MB：超出时截掉 ops/consoleErrors 的尾部并标 truncated，不整包拒收。

const (
	uiIssueKind     = "ui"
	uiIssueMaxBytes = 2 << 20 // 2 MB
)

// ReportUiIssue 应用内一键报问题。payloadJSON 是前端打的整包（必须是 JSON 对象），
// 内容原样保存，只补 id/kind/time/instance 四个信封字段（kind 固定 ui）。
// 返回写好的 JSON 文件名（在 agent-feedback/ 下），截图与它同 base 名。
func (a *App) ReportUiIssue(payloadJSON string) (string, error) {
	return reportUiIssueWith(filepath.Join(apppath.BaseDir(), "agent-feedback"), time.Now(), payloadJSON, captureAppWindowPNG)
}

// reportUiIssueWith 落盘实现；目录、时钟与截图函数可注入，便于单测（测试不碰真实数据目录）。
func reportUiIssueWith(dir string, now time.Time, payloadJSON string, shot func() ([]byte, error)) (string, error) {
	obj, err := parseIssueObject(payloadJSON)
	if err != nil {
		return "", err
	}
	id := now.Format("20060102-150405") + "-" + uiIssueKind
	base := pickFreeFeedbackBase(dir, id)

	// 先截图再写 JSON：截图成没成要写进包里，而包是主要产物，最后写它。
	// 这样截图写失败也能在 JSON 里看到原因，不会出现「包说截了图、文件却没有」。
	if shot != nil {
		if png, err := shot(); err != nil {
			obj["screenshot_error"] = mustRaw(err.Error())
		} else if _, err := writeFeedbackFileAt(dir, base, ".png", png); err != nil {
			obj["screenshot_error"] = mustRaw("写截图失败：" + err.Error())
		} else {
			obj["screenshot"] = mustRaw(base + ".png")
		}
	}

	obj["id"] = mustRaw(base)
	obj["kind"] = mustRaw(uiIssueKind)
	obj["time"] = mustRaw(now.Format("2006-01-02 15:04:05"))
	obj["instance"] = mustRaw(strings.TrimSpace(os.Getenv("GO_STOCK_INSTANCE")))

	body, err := marshalIssueObject(obj, uiIssueMaxBytes)
	if err != nil {
		return "", err
	}
	return writeFeedbackFileAt(dir, base, ".json", body)
}

// parseIssueObject 只认 JSON 对象：数组、字符串、null、坏 JSON 都退回错误，不写任何文件。
// 字段内容不逐项校验——前端的包还在演进，这里漏一个键不该让上报失败。
func parseIssueObject(payloadJSON string) (map[string]json.RawMessage, error) {
	s := strings.TrimSpace(payloadJSON)
	if s == "" {
		return nil, fmt.Errorf("payload 是空的：请把界面状态打成 JSON 对象发过来")
	}
	if !strings.HasPrefix(s, "{") {
		return nil, fmt.Errorf("payload 必须是 JSON 对象，收到的是 %.40s", s)
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal([]byte(s), &obj); err != nil {
		return nil, fmt.Errorf("payload 不是合法 JSON 对象：%v", err)
	}
	if obj == nil {
		return nil, fmt.Errorf("payload 必须是 JSON 对象")
	}
	return obj, nil
}

// marshalIssueObject 序列化整包；超过 limit 时按顺序截尾：
//  1. 先丢 ops / consoleErrors 的尾项（先丢长的那个列表），直到装得下或两个列表都空；
//  2. 还超就截 detail / uiState 这两个长文本，从长的开始砍半；
//  3. 都空了还超（比如 title 本身巨大）才报错——正常上报不会走到这里。
//
// ops 认两种形状：早期是数组；前端现行把 history.list 的结果整个塞进来，
// 形状是 {total, nextUndo, ops:[…]}——真实包里最大的字段就藏在 ops.ops 里（WB-040），
// 所以对象形状要按 ops.ops 截尾再回写，保留 total/nextUndo 等原字段。consoleErrors 仍是数组。
//
// 截过就写 truncated:true 与一句 truncated_note，说明丢了什么。
func marshalIssueObject(obj map[string]json.RawMessage, limit int) ([]byte, error) {
	body, err := json.MarshalIndent(obj, "", "  ")
	if err != nil {
		return nil, err
	}
	if len(body) <= limit {
		return append(body, '\n'), nil
	}

	lists := issueTrimLists(obj)
	dropped := map[string]int{}
	bytesOf := func(l *issueTrimList) int {
		n := 0
		for _, s := range l.size {
			n += s
		}
		return n
	}
	limitPriority := func() *issueTrimList {
		var big *issueTrimList
		for _, l := range lists {
			if len(l.items) > 0 && (big == nil || bytesOf(l) > bytesOf(big)) {
				big = l
			}
		}
		return big
	}
	// 大包一次砍够：按字节估算从两个列表里成批丢，避免在几 MB 的包上逐项重排几千次
	for need := len(body) - limit; need > 0; {
		big := limitPriority()
		if big == nil {
			break
		}
		last := len(big.items) - 1
		need -= big.size[last]
		big.items = big.items[:last]
		big.size = big.size[:last]
		dropped[big.label]++
	}
	for _, l := range lists {
		obj[l.key] = l.render(l.items)
	}
	if body, err = json.MarshalIndent(obj, "", "  "); err != nil {
		return nil, err
	}
	// 估算有误差（缩进、逗号、键名），再逐项微调几轮
	remaining := func() int {
		n := 0
		for _, l := range lists {
			n += len(l.items)
		}
		return n
	}
	for len(body) > limit && remaining() > 0 {
		var l *issueTrimList
		for _, cand := range lists {
			if len(cand.items) > 0 && (l == nil || len(cand.items) > len(l.items)) {
				l = cand
			}
		}
		l.items = l.items[:len(l.items)-1]
		dropped[l.label]++
		obj[l.key] = l.render(l.items)
		if body, err = json.MarshalIndent(obj, "", "  "); err != nil {
			return nil, err
		}
	}

	cutText := map[string]int{}
	for _, key := range []string{"detail", "uiState"} {
		for len(body) > limit {
			var s string
			if raw, ok := obj[key]; !ok || json.Unmarshal(raw, &s) != nil || s == "" {
				break
			}
			rs := []rune(s)
			keep := len(rs) * 3 / 4 // 每次砍掉四分之一，少砍几轮也能收敛
			if keep < 200 {
				keep = 0 // 太短就别留半句话了
			}
			s = string(rs[:keep])
			obj[key] = mustRaw(s)
			cutText[key] = keep
			if body, err = json.MarshalIndent(obj, "", "  "); err != nil {
				return nil, err
			}
		}
		if len(body) <= limit {
			break
		}
	}

	if len(body) > limit {
		return nil, fmt.Errorf("整包去掉 ops/consoleErrors 与长文本后仍有 %d 字节，超过 %d 上限", len(body), limit)
	}

	note := make([]string, 0, 3)
	for _, l := range lists {
		if n := dropped[l.label]; n > 0 {
			note = append(note, fmt.Sprintf("%s 丢尾 %d 项", l.label, n))
		}
	}
	for _, key := range []string{"detail", "uiState"} {
		if keep, ok := cutText[key]; ok {
			note = append(note, fmt.Sprintf("%s 截到 %d 字符", key, keep))
		}
	}
	obj["truncated"] = mustRaw(true)
	obj["truncated_note"] = mustRaw("整包超过 2 MB，已截尾：" + strings.Join(note, "；"))
	if body, err = json.MarshalIndent(obj, "", "  "); err != nil {
		return nil, err
	}
	return append(body, '\n'), nil
}

// issueTrimList 一个可截尾的列表：截断后按 render 回写进整包的 obj[key]。
// label 写进 truncated_note（ops 是数组时叫 ops，是 history.list 形状时叫 ops.ops）。
type issueTrimList struct {
	key    string
	label  string
	items  []json.RawMessage
	size   []int // 每项序列化后的字节数，估算要丢多少才够
	render func([]json.RawMessage) json.RawMessage
}

// issueTrimLists 找出整包里可以截尾的两处：ops（数组或 {total,nextUndo,ops:[…]}）与 consoleErrors（数组）。
// 认不出的形状直接跳过——宁可后面报超限，也不猜着改用户的数据。
func issueTrimLists(obj map[string]json.RawMessage) []*issueTrimList {
	lists := make([]*issueTrimList, 0, 2)
	asArray := func(items []json.RawMessage) json.RawMessage { return mustRaw(items) }
	if raw, ok := obj["ops"]; ok {
		if l := newIssueTrimList("ops", "ops", raw, asArray); l != nil {
			lists = append(lists, l)
		} else if inner, ok := nestedArray(raw, "ops"); ok {
			l := newIssueTrimList("ops", "ops.ops", inner, func(items []json.RawMessage) json.RawMessage {
				// 回写：保留 total/nextUndo 等原字段，只换掉 ops 数组
				var wrapper map[string]json.RawMessage
				if json.Unmarshal(raw, &wrapper) != nil {
					return mustRaw(items)
				}
				wrapper["ops"] = mustRaw(items)
				return mustRaw(wrapper)
			})
			if l != nil {
				lists = append(lists, l)
			}
		}
	}
	if raw, ok := obj["consoleErrors"]; ok {
		if l := newIssueTrimList("consoleErrors", "consoleErrors", raw, asArray); l != nil {
			lists = append(lists, l)
		}
	}
	return lists
}

func newIssueTrimList(key, label string, raw json.RawMessage, render func([]json.RawMessage) json.RawMessage) *issueTrimList {
	var items []json.RawMessage
	if json.Unmarshal(raw, &items) != nil {
		return nil
	}
	sizes := make([]int, len(items))
	for i, it := range items {
		sizes[i] = len(it) + 2 // 逗号与缩进占位
	}
	return &issueTrimList{key: key, label: label, items: items, size: sizes, render: render}
}

// nestedArray 取对象里的某个数组字段（前端真实形状 ops = {total, nextUndo, ops:[…]}）。
func nestedArray(raw json.RawMessage, field string) (json.RawMessage, bool) {
	var wrapper map[string]json.RawMessage
	if json.Unmarshal(raw, &wrapper) != nil {
		return nil, false
	}
	inner, ok := wrapper[field]
	return inner, ok
}

func mustRaw(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		return json.RawMessage(`null`)
	}
	return b
}

// pickFreeFeedbackBase 挑一个 json 与 png 都没占用的 basename；同名冲突才加 -1、-2。
// 先挑名再写，是为了让包里的 id/screenshot 与实际文件名对得上。
func pickFreeFeedbackBase(dir, id string) string {
	for i := 0; i < 100; i++ {
		base := id
		if i > 0 {
			base = fmt.Sprintf("%s-%d", id, i)
		}
		jsonTaken := fileExists(filepath.Join(dir, base+".json"))
		pngTaken := fileExists(filepath.Join(dir, base+".png"))
		if !jsonTaken && !pngTaken {
			return base
		}
	}
	return id
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// writeFeedbackFileAt 以 O_EXCL 写入 dir/base.ext（重名就换 -1、-2），不覆盖任何已有文件；返回文件名。
func writeFeedbackFileAt(dir, base, ext string, body []byte) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	for i := 0; i < 100; i++ {
		name := base + ext
		if i > 0 {
			name = fmt.Sprintf("%s-%d%s", base, i, ext)
		}
		f, err := os.OpenFile(filepath.Join(dir, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if os.IsExist(err) {
			continue
		}
		if err != nil {
			return "", err
		}
		_, writeErr := f.Write(body)
		closeErr := f.Close()
		if writeErr != nil {
			return "", writeErr
		}
		return name, closeErr
	}
	return "", fmt.Errorf("同名记录过多：%s%s", base, ext)
}

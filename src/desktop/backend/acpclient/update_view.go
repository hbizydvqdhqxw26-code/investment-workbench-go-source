package acpclient

import (
	"encoding/json"
	"fmt"
	"strings"

	acp "github.com/caelis-labs/acp-go-sdk"
)

const maxContentString = 64 * 1024

// boundedJSON retains the JSON shape and numbers while bounding large strings,
// including base64 nested in arbitrary rawInput/rawOutput objects.
func boundedJSON(value any) json.RawMessage {
	b, err := json.Marshal(value)
	if err != nil {
		return json.RawMessage(`{"error":"cannot serialize ACP content"}`)
	}
	var v any
	d := json.NewDecoder(strings.NewReader(string(b)))
	d.UseNumber()
	if d.Decode(&v) != nil {
		return nil
	}
	var bound func(any) any
	bound = func(x any) any {
		switch x := x.(type) {
		case string:
			if len(x) > maxContentString {
				return fmt.Sprintf("[truncated: %d bytes]", len(x))
			}
		case []any:
			for i := range x {
				x[i] = bound(x[i])
			}
		case map[string]any:
			for k := range x {
				x[k] = bound(x[k])
			}
		}
		return x
	}
	b, _ = json.Marshal(bound(v))
	return b
}

func UpdateRawJSON(ev Event) json.RawMessage { return boundedJSON(ev.Update) }

// DescribeContentBlock preserves text and describes every non-text variant
// without copying embedded binary data into a human-readable transcript.
func DescribeContentBlock(b acp.ContentBlock) string {
	switch {
	case b.Text != nil:
		return b.Text.Text
	case b.Image != nil:
		return fmt.Sprintf("图片（%s，%d 字节编码）", b.Image.MimeType, len(b.Image.Data))
	case b.Audio != nil:
		return fmt.Sprintf("音频（%s，%d 字节编码）", b.Audio.MimeType, len(b.Audio.Data))
	case b.ResourceLink != nil:
		return fmt.Sprintf("资源链接：%s（%s）", b.ResourceLink.Name, b.ResourceLink.Uri)
	case b.Resource != nil:
		r := b.Resource.Resource
		if r.TextResourceContents != nil {
			return fmt.Sprintf("文本资源 %s：%s", r.TextResourceContents.Uri, r.TextResourceContents.Text)
		}
		if r.BlobResourceContents != nil {
			return fmt.Sprintf("二进制资源 %s（%d 字节编码）", r.BlobResourceContents.Uri, len(r.BlobResourceContents.Blob))
		}
	}
	return ""
}

// MessageText distinguishes an empty text block from rich content.
func MessageText(ev Event) (string, bool) {
	var b *acp.ContentBlock
	switch {
	case ev.Update.AgentMessageChunk != nil:
		b = &ev.Update.AgentMessageChunk.Content
	case ev.Update.AgentThoughtChunk != nil:
		b = &ev.Update.AgentThoughtChunk.Content
	}
	if b == nil {
		return ev.Text, true
	}
	if b.Text != nil {
		return b.Text.Text, true
	}
	return DescribeContentBlock(*b), false
}

type ToolCallLocation struct {
	Path string
	Line *uint32
}
type ToolCallSnapshot struct {
	ID, Title, Name, Kind, Status, ArgsJSON, ResultText string
	Locations                                           []ToolCallLocation
	IsTerminal                                          bool
}

func (s *ToolCallSnapshot) DisplayName() string {
	for _, name := range []string{s.Title, s.Name, s.Kind} {
		if strings.TrimSpace(name) != "" {
			return name
		}
	}
	return "tool_call"
}

func ToolCallID(ev Event) string {
	if t := ev.Update.ToolCall; t != nil {
		return string(t.ToolCallId)
	}
	if t := ev.Update.ToolCallUpdate; t != nil {
		return string(t.ToolCallId)
	}
	return ""
}

func ApplyToolCallUpdate(prev *ToolCallSnapshot, ev Event) (*ToolCallSnapshot, bool) {
	id := ToolCallID(ev)
	if id == "" {
		return prev, false
	}
	s := &ToolCallSnapshot{ID: id}
	if prev != nil && prev.ID == id {
		*s = *prev
	}
	var content []acp.ToolCallContent
	var locations []acp.ToolCallLocation
	var input, output any
	if t := ev.Update.ToolCall; t != nil {
		s.Title, s.Kind, s.Status = t.Title, string(t.Kind), string(t.Status)
		if t.Name != nil {
			s.Name = *t.Name
		}
		content, locations, input, output = t.Content, t.Locations, t.RawInput, t.RawOutput
	} else if t := ev.Update.ToolCallUpdate; t != nil {
		if t.Title != nil {
			s.Title = *t.Title
		}
		if t.Name != nil {
			s.Name = *t.Name
		}
		if t.Kind != nil {
			s.Kind = string(*t.Kind)
		}
		if t.Status != nil {
			s.Status = string(*t.Status)
		}
		content, locations, input, output = t.Content, t.Locations, t.RawInput, t.RawOutput
	}
	if input != nil {
		args := string(boundedJSON(input))
		if args != "{}" || s.ArgsJSON == "" || s.ArgsJSON == "{}" {
			s.ArgsJSON = args
		}
	}
	if locations != nil {
		s.Locations = make([]ToolCallLocation, 0, len(locations))
		for _, l := range locations {
			s.Locations = append(s.Locations, ToolCallLocation{Path: l.Path, Line: l.Line})
		}
	}
	if content != nil {
		s.ResultText = describeToolContent(content)
	}
	if (content == nil || len(content) == 0) && output != nil {
		s.ResultText = string(boundedJSON(output))
	}
	s.IsTerminal = s.Status == "completed" || s.Status == "failed"
	return s, true
}

func describeToolContent(content []acp.ToolCallContent) string {
	parts := make([]string, 0, len(content))
	for _, c := range content {
		switch {
		case c.Content != nil:
			parts = append(parts, DescribeContentBlock(c.Content.Content))
		case c.Diff != nil:
			if c.Diff.OldText == nil {
				parts = append(parts, "新文件 "+c.Diff.Path+"：\n"+c.Diff.NewText)
			} else {
				parts = append(parts, "文件差异 "+c.Diff.Path+"：\n- "+*c.Diff.OldText+"\n+ "+c.Diff.NewText)
			}
		case c.Terminal != nil:
			parts = append(parts, "终端："+string(c.Terminal.TerminalId))
		case c.Session != nil:
			parts = append(parts, "会话："+string(c.Session.SessionId))
		}
	}
	return strings.Join(parts, "\n")
}

type UsageCost struct {
	Amount   float64
	Currency string
}
type UsageSnapshot struct {
	Used, Size uint64
	Cost       *UsageCost
}
type NoticeSnapshot struct{ Severity, Title, Description string }

func UsageOf(ev Event) UsageSnapshot {
	var s UsageSnapshot
	if u := ev.Update.UsageUpdate; u != nil {
		s.Used, s.Size = u.Used, u.Size
		if u.Cost != nil {
			s.Cost = &UsageCost{Amount: u.Cost.Amount, Currency: u.Cost.Currency}
		}
	}
	return s
}

func NoticeOf(ev Event) NoticeSnapshot {
	var s NoticeSnapshot
	if n := ev.Update.Notice; n != nil {
		s.Severity, s.Title = string(n.Severity), n.Title
		if n.Description != nil {
			s.Description = *n.Description
		}
	}
	return s
}

func nullableSummary(label string, state acp.NullableFieldState, value any) string {
	switch state {
	case acp.NullableFieldAbsent:
		return label + "不变"
	case acp.NullableFieldNull:
		return label + "清空"
	default:
		return label + "=" + string(boundedJSON(value))
	}
}

// SummarizeUpdate uses protocol presence information rather than interpreting
// nil as either absent or cleared. Raw payload remains available separately.
func SummarizeUpdate(ev Event) string {
	u := ev.Update
	var text string
	switch {
	case u.Notice != nil:
		n := NoticeOf(ev)
		text = fmt.Sprintf("通知（%s）：%s %s", n.Severity, n.Title, n.Description)
	case u.UsageUpdate != nil:
		n := UsageOf(ev)
		text = fmt.Sprintf("上下文用量：%d / %d", n.Used, n.Size)
		if n.Cost != nil {
			text += fmt.Sprintf("；费用 %g %s", n.Cost.Amount, n.Cost.Currency)
		}
	case u.SessionInfoUpdate != nil:
		n := u.SessionInfoUpdate
		text = "会话信息：" + nullableSummary("标题", n.TitleState(), n.Title) + "；" + nullableSummary("更新时间", n.UpdatedAtState(), n.UpdatedAt)
	case u.CompactionUpdate != nil:
		n := u.CompactionUpdate
		text = "上下文压缩 " + string(n.CompactionId) + "（" + string(n.Status) + "）：" + nullableSummary("错误", n.ErrorState(), n.Error) + "；" + nullableSummary("摘要", n.SummaryState(), n.Summary)
	case u.CompactionSummaryChunk != nil:
		text = "压缩摘要：" + DescribeContentBlock(u.CompactionSummaryChunk.Content)
	case u.SubagentUpdate != nil:
		n := u.SubagentUpdate
		text = "子智能体 " + string(n.SessionId) + "：" + strings.Join([]string{
			nullableSummary("标题", n.TitleState(), n.Title), nullableSummary("描述", n.DescriptionState(), n.Description),
			nullableSummary("状态", n.StateState(), n.State), nullableSummary("工作目录", n.CwdState(), n.Cwd),
			nullableSummary("附加目录", n.AdditionalDirectoriesState(), n.AdditionalDirectories), nullableSummary("能力", n.CapabilitiesState(), n.Capabilities),
		}, "；")
	case u.SessionMessage != nil:
		n := u.SessionMessage
		text = "会话消息 " + string(n.MessageId) + "：" + strings.Join([]string{
			nullableSummary("内容", n.ContentState(), n.Content), nullableSummary("发送会话", n.SenderSessionIdState(), n.SenderSessionId),
			nullableSummary("发送消息", n.SenderMessageIdState(), n.SenderMessageId), nullableSummary("接收会话", n.RecipientSessionIdState(), n.RecipientSessionId),
			nullableSummary("接收消息", n.RecipientMessageIdState(), n.RecipientMessageId),
		}, "；")
	case u.SessionMessageChunk != nil:
		text = "会话消息片段：" + DescribeContentBlock(u.SessionMessageChunk.Content)
	case u.UserMessageChunk != nil:
		text = "用户消息：" + DescribeContentBlock(u.UserMessageChunk.Content)
	case u.Plan != nil:
		text = "计划：" + string(boundedJSON(u.Plan.Entries))
	case u.PlanUpdate != nil:
		p := u.PlanUpdate.Plan
		if p.Items != nil {
			text = "计划更新：" + string(boundedJSON(p.Items.Entries))
		}
		if p.Markdown != nil {
			text = "计划更新：" + p.Markdown.Content
		}
	case u.PlanRemoved != nil:
		text = "计划已移除：" + string(u.PlanRemoved.PlanId)
	case u.CurrentModeUpdate != nil:
		text = "当前模式：" + string(u.CurrentModeUpdate.CurrentModeId)
	case u.ConfigOptionUpdate != nil:
		parts := []string{}
		for _, c := range u.ConfigOptionUpdate.ConfigOptions {
			if c.Select != nil {
				parts = append(parts, c.Select.Name+"="+string(c.Select.CurrentValue)+"；可选项="+string(boundedJSON(c.Select.Options)))
			}
			if c.Boolean != nil {
				parts = append(parts, fmt.Sprintf("%s=%t", c.Boolean.Name, c.Boolean.CurrentValue))
			}
		}
		text = "配置更新：" + strings.Join(parts, "；")
	case u.AvailableCommandsUpdate != nil:
		text = "可用命令：" + string(boundedJSON(u.AvailableCommandsUpdate.AvailableCommands))
	default:
		text = ev.Text
	}
	return strings.Join(strings.Fields(text), " ")
}

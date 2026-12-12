package chat

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/cloudwego/eino/adk"
	files "github.com/cloudwego/eino/adk/middlewares/filesystem"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"
)

func TestRunAgentToolNames(t *testing.T) {
	for _, test := range []struct {
		name        string
		tools       []string
		withSkill   bool
		withHistory bool
		duplicate   string
	}{
		{name: "explicit duplicate", tools: []string{"stock_quote", "stock_quote"}, duplicate: "stock_quote"},
		{name: "historical reader duplicate", tools: []string{"read_tool_result"}, withHistory: true, duplicate: "read_tool_result"},
		{name: "skill duplicate", tools: []string{"skill"}, withSkill: true, duplicate: "skill"},
		{name: "filesystem duplicate", tools: []string{files.ToolNameReadFile}, withSkill: true, duplicate: files.ToolNameReadFile},
		{name: "active tools with unique names", tools: []string{"stock_quote", externalToolName("vendor", "stock_quote")}, withSkill: true, withHistory: true},
		{name: "inactive filesystem name is available", tools: []string{files.ToolNameReadFile}},
	} {
		t.Run(test.name, func(t *testing.T) {
			var config agentConfig
			if test.withSkill {
				config.SkillsDir = t.TempDir()
				agentFixtureFile(t, config.SkillsDir, "proof/SKILL.md", "---\nname: proof\ndescription: Proof skill\n---\nProof instructions.\n")
			}
			handlers, err := agentFileHandlers(t.Context(), config)
			if err != nil {
				t.Fatal(err)
			}
			var configured []tool.BaseTool
			for _, name := range test.tools {
				configured = append(configured, namedTestTool(name))
			}
			if test.withHistory {
				configured = append(configured, &historicalTool{})
			}
			mock := &toolNameTestModel{}
			cancel, _ := adk.WithCancel()
			err = runAgent(t.Context(), mock, "test tool registration", []*schema.Message{schema.UserMessage("test")},
				compose.ToolsNodeConfig{Tools: configured}, handlers, "test", true, cancel, func(Event) {})
			if test.duplicate == "" {
				if err != nil || mock.calls.Load() != 1 {
					t.Fatalf("expected one local model call, got %d: %v", mock.calls.Load(), err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), "侧栏工具名重复："+test.duplicate) || mock.calls.Load() != 0 {
				t.Fatalf("expected duplicate %q before model invocation, got calls=%d: %v", test.duplicate, mock.calls.Load(), err)
			}
		})
	}
}

type namedTestTool string

func (name namedTestTool) Info(context.Context) (*schema.ToolInfo, error) {
	return &schema.ToolInfo{Name: string(name)}, nil
}

func (namedTestTool) InvokableRun(context.Context, string, ...tool.Option) (string, error) {
	return "proof", nil
}

type toolNameTestModel struct{ calls atomic.Int32 }

func (m *toolNameTestModel) Generate(context.Context, []*schema.Message, ...model.Option) (*schema.Message, error) {
	m.calls.Add(1)
	return schema.AssistantMessage("proof", nil), nil
}

func (m *toolNameTestModel) Stream(ctx context.Context, messages []*schema.Message, opts ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	message, _ := m.Generate(ctx, messages, opts...)
	return schema.StreamReaderFromArray([]*schema.Message{message}), nil
}

func (m *toolNameTestModel) WithTools([]*schema.ToolInfo) (model.ToolCallingChatModel, error) {
	return m, nil
}

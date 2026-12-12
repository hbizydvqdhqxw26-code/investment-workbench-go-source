package chat

import (
	"context"
	"fmt"
	"slices"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/schema"
)

type historyHandler struct {
	*adk.BaseChatModelAgentMiddleware
	messages []*schema.Message
}

func (h *historyHandler) AfterAgent(ctx context.Context, state *adk.ChatModelAgentState) (context.Context, error) {
	lastUser := -1
	for i, msg := range slices.Backward(state.Messages) {
		if msg != nil && msg.Role == schema.User {
			lastUser = i
			break
		}
	}
	if lastUser < 0 {
		return ctx, fmt.Errorf("Eino 本轮历史缺少用户消息")
	}
	turn, err := completedMessages(state.Messages[lastUser+1:])
	if err != nil {
		return ctx, err
	}
	h.messages = turn
	return ctx, nil
}

func completedMessages(messages []*schema.Message) ([]*schema.Message, error) {
	if len(messages) == 0 || messages[len(messages)-1] == nil || messages[len(messages)-1].Role != schema.Assistant {
		return nil, fmt.Errorf("模型历史缺少本轮最终回复")
	}
	result := make([]*schema.Message, 0, len(messages))
	awaiting := make(map[string]bool)
	for _, msg := range messages {
		if msg == nil {
			return nil, fmt.Errorf("模型历史包含空消息")
		}
		switch msg.Role {
		case schema.Assistant:
			if len(awaiting) != 0 {
				return nil, fmt.Errorf("模型历史缺少工具结果")
			}
			for _, call := range msg.ToolCalls {
				if call.ID == "" || call.Function.Name == "" || awaiting[call.ID] {
					return nil, fmt.Errorf("模型历史包含无效的工具调用")
				}
				awaiting[call.ID] = true
			}
		case schema.Tool:
			if !awaiting[msg.ToolCallID] {
				return nil, fmt.Errorf("模型历史中的工具结果没有对应调用")
			}
			delete(awaiting, msg.ToolCallID)
		default:
			return nil, fmt.Errorf("模型历史包含无效角色")
		}
		m := *msg
		// Keep native reasoning for providers that require it during replay.
		// Provider response metadata and internal Eino extras are not needed.
		m.Extra, m.ResponseMeta = nil, nil
		if len(m.ToolCalls) > 0 {
			m.ToolCalls = slices.Clone(m.ToolCalls)
			for i := range m.ToolCalls {
				m.ToolCalls[i].Extra = nil
			}
		}
		result = append(result, &m)
	}
	if len(awaiting) != 0 {
		return nil, fmt.Errorf("模型历史缺少工具结果")
	}
	return result, nil
}

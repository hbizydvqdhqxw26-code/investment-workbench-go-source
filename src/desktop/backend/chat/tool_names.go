package chat

import (
	"context"
	"errors"
	"fmt"

	"github.com/cloudwego/eino/adk"
)

type toolNameGuard struct {
	adk.BaseChatModelAgentMiddleware
}

// Validate Eino's executable list after the other handlers add their tools.
func (*toolNameGuard) BeforeAgent(ctx context.Context, run *adk.ChatModelAgentContext) (context.Context, *adk.ChatModelAgentContext, error) {
	seen := make(map[string]struct{}, len(run.Tools))
	for _, candidate := range run.Tools {
		info, err := candidate.Info(ctx)
		if err != nil {
			return ctx, run, fmt.Errorf("读取侧栏工具信息：%w", err)
		}
		if info == nil || info.Name == "" {
			return ctx, run, errors.New("侧栏工具缺少注册名称")
		}
		if _, exists := seen[info.Name]; exists {
			return ctx, run, fmt.Errorf("侧栏工具名重复：%s", info.Name)
		}
		seen[info.Name] = struct{}{}
	}
	return ctx, run, nil
}

package main

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/capability"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/logger"
	"go-stock/backend/apppath"
	"go-stock/backend/chat"
	"go-stock/backend/data"

	"github.com/cloudwego/eino/adk"
)

// GetAiConfigsMasked lists connections with masked keys.
func (a *App) GetAiConfigsMasked() []data.AiConfigView {
	return data.GetAiConfigViews()
}

// SaveAiConfig creates or updates a connection.
func (a *App) SaveAiConfig(input data.AiConfigInput) (*data.AiConfigView, error) {
	return data.SaveAiConfig(input)
}

// DeleteAiConfig 删除一条连接。
func (a *App) DeleteAiConfig(id uint) error {
	return data.DeleteAiConfig(id)
}

// TestAiConfig 测通并列出可用模型。
func (a *App) TestAiConfig(input data.AiConfigInput) *data.AiConfigTest {
	return data.TestAiConfig(input)
}

// Resolve the selected connection at the application boundary. Tests inject a connection in memory.
var sidebarConfigByID = data.FindAiConfigByID

// ProposeScreenDraft converts a natural-language request into a validated screener draft.
func (a *App) ProposeScreenDraft(aiConfigID int, query string, currentSpec data.ScreenSpec) chat.ScreenDraftProposal {
	if aiConfigID <= 0 {
		configs := a.GetAiConfigsMasked()
		if len(configs) == 0 {
			return chat.ScreenDraftProposal{Mode: chat.ScreenDraftModeOfflineFallback, Error: "没有可用的对话连接"}
		}
		aiConfigID = int(configs[0].ID)
	}
	cfg, ok := sidebarConfigByID(aiConfigID)
	if !ok || cfg.ModelType == "embedding" {
		return chat.ScreenDraftProposal{Mode: chat.ScreenDraftModeOfflineFallback, Error: "找不到所选对话连接"}
	}
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	catalog := a.GetScreenerCatalog()
	return chat.ProposeScreenDraft(ctx, sidebarConnection(cfg), query, currentSpec, chat.ScreenerDraftCatalog{
		Fields: catalog.Fields, Blocks: catalog.Blocks, CustomIndicators: catalog.CustomIndicators, Scopes: catalog.Scopes,
	}, a.ValidateScreenSpecDraft)
}

// ReadHistoricalSnapshot reads the same frozen facts available to the research tool.
func (a *App) ReadHistoricalSnapshot(in capability.HistoricalSnapshotInput) (string, error) {
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	raw, err := capability.HistoricalSnapshot(ctx, in)
	return string(raw), err
}

// ReadHistoricalBars reads the same local unadjusted bars as CLI and MCP.
func (a *App) ReadHistoricalBars(in capability.HistoricalBarsInput) (string, error) {
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	raw, err := capability.HistoricalBars(ctx, in)
	return string(raw), err
}

type sidebarTurn struct {
	mu      sync.Mutex
	cancel  context.CancelFunc
	stop    adk.AgentCancelFunc
	stopped bool
}

// ChatStream publishes events for one conversation turn on ai:chat.
func (a *App) ChatStream(id string, aiConfigID int, system string, history []chat.Turn) {
	parent := a.ctx
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	stopOption, stop := adk.WithCancel()
	turn := &sidebarTurn{cancel: cancel, stop: stop}
	if _, exists := a.chatRuns.LoadOrStore(id, turn); exists {
		return
	}
	publish := func(event chat.Event) {
		event.ID = id
		wailsEmit(a.ctx, "ai:chat", event)
	}
	cfg, ok := sidebarConfigByID(aiConfigID)
	started := time.Now()
	var toolCount, retryCount int
	maskKey := func(msg string) string {
		if cfg.ApiKey != "" {
			return strings.ReplaceAll(msg, cfg.ApiKey, "[已隐藏]")
		}
		return msg
	}
	emit := func(event chat.Event) {
		turn.mu.Lock()
		defer turn.mu.Unlock()
		if turn.stopped {
			return
		}
		if event.Type == "tool" && event.Status != "running" {
			toolCount++
		}
		if event.Type == "retry_reset" {
			retryCount++
			event.Error = maskKey(event.Error)
			if logger.SugaredLogger != nil {
				logger.SugaredLogger.Warnf("侧栏对话流式中断，自动重试：id=%s model=%s attempt=%d tools=%d elapsed=%s err=%s",
					id, cfg.ModelName, event.Attempt, toolCount, time.Since(started).Round(time.Millisecond), event.Error)
			}
		}
		publish(event)
	}
	terminal := chat.Event{Type: "done"}
	if !ok || cfg.ModelType == "embedding" {
		terminal.Type, terminal.Error = "error", "找不到所选对话连接"
	} else {
		connection := sidebarConnection(cfg)
		connection.AgentConfigPath = apppath.File("ai-agent.json")
		source := capability.AnomalySource{HistoryDB: apppath.File("stock.db")}
		if err := chat.Run(ctx, connection, source, system, history, stopOption, emit); err != nil {
			terminal.Type, terminal.Error = "error", maskKey(err.Error())
		}
	}
	turn.mu.Lock()
	defer turn.mu.Unlock()
	a.chatRuns.Delete(id)
	if turn.stopped {
		terminal = chat.Event{Type: "cancelled"}
	} else if terminal.Type == "error" && logger.SugaredLogger != nil {
		logger.SugaredLogger.Errorf("侧栏对话失败：id=%s model=%s tools=%d retries=%d elapsed=%s err=%s",
			id, cfg.ModelName, toolCount, retryCount, time.Since(started).Round(time.Millisecond), terminal.Error)
	}
	publish(terminal)
}

// CancelChat stops the matching turn and cancels its in-flight HTTP/MCP requests.
func (a *App) CancelChat(id string) {
	value, ok := a.chatRuns.Load(id)
	if !ok {
		return
	}
	turn := value.(*sidebarTurn)
	turn.mu.Lock()
	if turn.stopped {
		turn.mu.Unlock()
		return
	}
	turn.stopped = true
	turn.stop(adk.WithAgentCancelMode(adk.CancelImmediate))
	turn.cancel()
	turn.mu.Unlock()
}

func sidebarConnection(cfg data.AIConfig) chat.Config {
	base, _ := data.OpenAIChatEndpoint(cfg.BaseUrl)
	connection := chat.Config{
		BaseURL: base, APIKey: cfg.ApiKey, Model: cfg.ModelName, MaxTokens: cfg.MaxTokens,
		Temperature: cfg.Temperature, Timeout: time.Duration(cfg.TimeOut) * time.Second, Thinking: cfg.Thinking,
	}
	if cfg.HttpProxyEnabled {
		connection.Proxy = cfg.HttpProxy
	}
	if cfg.ExtraHeaders != "" {
		connection.Headers = func() map[string]string { return data.BuildExtraHeaders(cfg.ExtraHeaders, cfg.SessionId) }
	}
	return connection
}

func (a *App) runWorkflowEino(ctx context.Context, aiConfigID int, prompt string) (string, error) {
	if aiConfigID <= 0 {
		for _, item := range a.GetAiConfigsMasked() {
			if candidate, ok := sidebarConfigByID(int(item.ID)); ok && candidate.ModelType != "embedding" {
				aiConfigID = int(item.ID)
				break
			}
		}
		if aiConfigID <= 0 {
			return "", errors.New("没有可用的对话连接")
		}
	}
	cfg, ok := sidebarConfigByID(aiConfigID)
	if !ok || cfg.ModelType == "embedding" {
		return "", errors.New("找不到所选对话连接")
	}
	connection := sidebarConnection(cfg)
	connection.AgentConfigPath = apppath.File("ai-agent.json")
	source := capability.AnomalySource{HistoryDB: apppath.File("stock.db")}
	stopOption, _ := adk.WithCancel()
	started := time.Now()
	var buf strings.Builder
	err := chat.Run(ctx, connection, source, "", []chat.Turn{{Role: "user", Content: prompt}}, stopOption, func(ev chat.Event) {
		switch ev.Type {
		case "delta":
			if ev.Text != "" {
				buf.WriteString(ev.Text)
			}
		case "retry_reset":
			if ev.Text != "" {
				trimmed := strings.TrimSuffix(buf.String(), ev.Text)
				buf.Reset()
				buf.WriteString(trimmed)
			}
		}
	})
	if err != nil {
		msg := err.Error()
		if cfg.ApiKey != "" {
			msg = strings.ReplaceAll(msg, cfg.ApiKey, "[已隐藏]")
		}
		if logger.SugaredLogger != nil {
			logger.SugaredLogger.Errorf("工作流对话失败：model=%s elapsed=%s err=%s", cfg.ModelName, time.Since(started).Round(time.Millisecond), msg)
		}
		return "", errors.New(msg)
	}
	return buf.String(), nil
}

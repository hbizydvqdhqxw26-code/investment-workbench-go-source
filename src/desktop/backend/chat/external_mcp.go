package chat

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/cloudwego/eino-ext/components/tool/mcp/officialmcp"
	"github.com/cloudwego/eino/components/tool"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type mcpServerConfig struct {
	Type    string            `json:"type"`
	Command string            `json:"command"`
	Args    []string          `json:"args"`
	Env     map[string]string `json:"env"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers"`
}

func connectExternalMCP(ctx context.Context, configPath string, servers map[string]mcpServerConfig) ([]tool.BaseTool, func(), error) {
	var tools []tool.BaseTool
	var sessions []func()
	closeSessions := func() {
		closeAll := func() {
			for _, closeSession := range slices.Backward(sessions) {
				closeSession()
			}
		}
		if ctx.Err() != nil {
			// The SDK can wait for a remote DELETE or process shutdown.
			go closeAll()
			return
		}
		closeAll()
	}
	names := make([]string, 0, len(servers))
	for name := range servers {
		names = append(names, name)
	}
	slices.Sort(names)
	exposed := make(map[string]bool)
	for _, name := range names {
		serverTools, closeSession, err := connectExternalServer(ctx, filepath.Dir(configPath), name, servers[name])
		if closeSession != nil {
			sessions = append(sessions, closeSession)
		}
		if err != nil {
			closeSessions()
			return nil, nil, fmt.Errorf("MCP %s：%w", name, err)
		}
		for _, providerTool := range serverTools {
			info, err := providerTool.Info(ctx)
			if err != nil {
				closeSessions()
				return nil, nil, fmt.Errorf("MCP %s 读取工具：%w", name, err)
			}
			if exposed[info.Name] {
				closeSessions()
				return nil, nil, fmt.Errorf("MCP 工具名重复：%s", info.Name)
			}
			exposed[info.Name] = true
		}
		tools = append(tools, serverTools...)
	}
	return tools, closeSessions, nil
}

func connectExternalServer(ctx context.Context, dir, name string, settings mcpServerConfig) ([]tool.BaseTool, func(), error) {
	processCtx, cancelProcess := context.WithCancel(ctx)
	transport, err := settings.transport(processCtx, dir)
	if err != nil {
		cancelProcess()
		return nil, nil, err
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "guanlan-sidebar", Version: "1.0.0"}, nil)
	startup, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	session, err := client.Connect(startup, transport, nil)
	if err != nil {
		cancelProcess()
		return nil, nil, err
	}
	closeSession := func() {
		// Give the stdio server time to shut down normally after EOF. If it
		// stalls, cancel before CommandTransport's single-process fallback.
		timer := time.AfterFunc(500*time.Millisecond, cancelProcess)
		defer timer.Stop()
		defer cancelProcess()
		_ = session.Close()
	}
	tools, err := officialmcp.GetTools(startup, &officialmcp.Config{
		Cli:           session,
		ServerName:    name,
		ListToolsMode: officialmcp.ListToolsAllPages,
		ToolNameMapper: func(_ context.Context, input officialmcp.ToolNameMapperInput) (officialmcp.ToolNameMapperOutput, error) {
			return officialmcp.ToolNameMapperOutput{ExposedName: externalToolName(input.ServerName, input.Tool.Name)}, nil
		},
		ResultPolicy: &officialmcp.ResultPolicy{IncludeStructuredContent: true},
	})
	return tools, closeSession, err
}

var providerToolName = regexp.MustCompile("^[A-Za-z0-9_-]{1,64}$")

func externalToolName(server, rawTool string) string {
	full := "mcp_" + server + "__" + rawTool
	if providerToolName.MatchString(full) {
		return full
	}
	sum := sha256.Sum256([]byte(server + "\x00" + rawTool))
	return fmt.Sprintf("mcp_%x", sum[:16])
}

func (settings mcpServerConfig) transportKind() string {
	if settings.Type != "" {
		return settings.Type
	}
	if settings.URL != "" {
		return "http"
	}
	return "stdio"
}

func (settings mcpServerConfig) transport(ctx context.Context, dir string) (mcp.Transport, error) {
	kind := settings.transportKind()
	switch kind {
	case "stdio":
		if strings.TrimSpace(settings.Command) == "" || settings.URL != "" {
			return nil, errors.New("stdio 需要 command")
		}
		command := settings.Command
		if !filepath.IsAbs(command) && strings.ContainsAny(command, "/\\") {
			command = filepath.Join(dir, command)
		}
		cmd := agentCommand(ctx, command, settings.Args...)
		cmd.Dir = dir
		for key, value := range settings.Env {
			if strings.ContainsAny(key, "=\x00") || key == "" || strings.ContainsRune(value, 0) {
				return nil, errors.New("stdio 环境变量配置无效")
			}
		}
		cmd.Env = cmd.Environ()
		for key, value := range settings.Env {
			cmd.Env = append(cmd.Env, key+"="+value)
		}
		cmd.Stderr = io.Discard
		return &mcp.CommandTransport{Command: cmd, TerminateDuration: time.Second}, nil
	case "http", "streamable-http":
		address, err := url.Parse(settings.URL)
		if err != nil || address.Hostname() == "" || address.User != nil || address.Fragment != "" ||
			(address.Scheme != "https" && address.Scheme != "http") || settings.Command != "" {
			return nil, errors.New("HTTP 需要有效的 HTTP(S) MCP 端点")
		}
		client := &http.Client{Transport: mcpHeaders(settings.Headers), CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}}
		return &mcp.StreamableClientTransport{Endpoint: address.String(), HTTPClient: client}, nil
	default:
		return nil, fmt.Errorf("不支持的 MCP transport：%q", kind)
	}
}

type mcpHeaders map[string]string

func (headers mcpHeaders) RoundTrip(request *http.Request) (*http.Response, error) {
	request = request.Clone(request.Context())
	for name, value := range headers {
		request.Header.Set(name, value)
	}
	return http.DefaultTransport.RoundTrip(request)
}

func agentCommand(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.WaitDelay = time.Second
	configureAgentCommand(cmd)
	return cmd
}

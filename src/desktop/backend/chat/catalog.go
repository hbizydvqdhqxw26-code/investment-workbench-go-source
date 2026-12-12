package chat

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/cloudwego/eino-ext/adk/backend/local"
	"github.com/cloudwego/eino/adk/filesystem"
	"github.com/cloudwego/eino/adk/middlewares/skill"
)

type AgentCapabilities struct {
	ConfigPath      string             `json:"configPath"`
	SkillsDir       string             `json:"skillsDir"`
	BaseInstruction string             `json:"baseInstruction"`
	Skills          []AgentCapability  `json:"skills"`
	Instructions    []AgentInstruction `json:"instructions"`
	MCPServers      []AgentMCPServer   `json:"mcpServers"`
	// BuiltinTools 是进程内 MCP 提供的行情工具：模型每轮都能直接调用，不读 ai-agent.json。
	// 界面要把它们和外部 MCP 分开列，否则「后端有能力、前端显示 0」。
	BuiltinTools []AgentCapability `json:"builtinTools"`
	EnableShell bool               `json:"enableShell"`
	Error       string             `json:"error,omitempty"`
}

type AgentCapability struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

type AgentInstruction struct {
	Path   string `json:"path"`
	Exists bool   `json:"exists"`
}

type AgentMCPServer struct {
	Name      string `json:"name"`
	Transport string `json:"transport"`
}

type AgentMCPInspection struct {
	Tools     []AgentCapability `json:"tools"`
	CheckedAt time.Time         `json:"checkedAt"`
}

func ReadAgentCapabilities(ctx context.Context, path string) AgentCapabilities {
	catalog := AgentCapabilities{
		ConfigPath: path, SkillsDir: defaultSkillsDir(path), BaseInstruction: instruction,
		Skills: []AgentCapability{}, Instructions: []AgentInstruction{}, MCPServers: []AgentMCPServer{},
		BuiltinTools: []AgentCapability{},
	}
	config, err := loadAgentConfig(path)
	if err != nil {
		catalog.Error = err.Error()
		return catalog
	}
	catalog.EnableShell = config.EnableShell
	var failures []error
	for _, p := range instructionPaths(path, config) {
		info, err := os.Stat(p)
		exists := err == nil && info.Mode().IsRegular()
		catalog.Instructions = append(catalog.Instructions, AgentInstruction{Path: p, Exists: exists})
		switch {
		case err == nil && !exists:
			failures = append(failures, fmt.Errorf("工作指令不是普通文件：%s", p))
		case err != nil && (!errors.Is(err, os.ErrNotExist) || p != defaultInstructionPath(path)):
			failures = append(failures, fmt.Errorf("读取工作指令 %s：%w", p, err))
		}
	}
	names := make([]string, 0, len(config.MCPServers))
	for name := range config.MCPServers {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		transport := config.MCPServers[name].transportKind()
		if transport != "stdio" && transport != "http" && transport != "streamable-http" {
			failures = append(failures, fmt.Errorf("MCP %q 的 transport 配置无效", name))
			transport = "unknown"
		}
		catalog.MCPServers = append(catalog.MCPServers, AgentMCPServer{Name: name, Transport: transport})
	}
	if config.SkillsDir != "" {
		catalog.SkillsDir = config.SkillsDir
		skills, err := readSkillCatalog(ctx, config.SkillsDir)
		if err != nil {
			failures = append(failures, err)
		}
		for _, s := range skills {
			catalog.Skills = append(catalog.Skills, AgentCapability{Name: s.Name, Description: s.Description})
		}
	}
	if err := errors.Join(failures...); err != nil {
		catalog.Error = err.Error()
	}
	return catalog
}

func defaultSkillsDir(configPath string) string {
	return filepath.Join(filepath.Dir(configPath), "skills")
}

func defaultInstructionPath(configPath string) string {
	return filepath.Join(filepath.Dir(configPath), "AGENTS.md")
}

func instructionPaths(path string, config agentConfig) []string {
	if config.InstructionFiles == nil {
		return []string{defaultInstructionPath(path)}
	}
	return config.InstructionFiles
}

func readSkillCatalog(ctx context.Context, dir string) ([]skill.FrontMatter, error) {
	localBackend, err := local.NewBackend(ctx, &local.Config{})
	if err != nil {
		return nil, err
	}
	backend, err := newSkillBackend(ctx, dir, completeFileRead{localBackend})
	if err != nil {
		return nil, err
	}
	return listSkills(ctx, backend)
}

func newSkillBackend(ctx context.Context, dir string, files filesystem.Backend) (skill.Backend, error) {
	return skill.NewBackendFromFilesystem(ctx, &skill.BackendFromFilesystemConfig{
		Backend: skillFiles{files}, BaseDir: dir,
	})
}

func listSkills(ctx context.Context, backend skill.Backend) ([]skill.FrontMatter, error) {
	skills, err := backend.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("读取 Skill 目录：%w", err)
	}
	seen := make(map[string]bool, len(skills))
	for _, entry := range skills {
		if entry.Name == "" || entry.Description == "" {
			return nil, errors.New("SKILL.md 需要 name 和 description")
		}
		if seen[entry.Name] {
			return nil, fmt.Errorf("Skill 名称重复：%s", entry.Name)
		}
		seen[entry.Name] = true
	}
	return skills, nil
}

func InspectConfiguredMCP(ctx context.Context, path, name string) (AgentMCPInspection, error) {
	result := AgentMCPInspection{Tools: []AgentCapability{}}
	config, err := loadAgentConfig(path)
	if err != nil {
		return result, err
	}
	settings, exists := config.MCPServers[name]
	if !exists {
		return result, fmt.Errorf("没有配置 MCP %q", name)
	}
	tools, closeSession, err := connectExternalServer(ctx, filepath.Dir(path), name, settings)
	if closeSession != nil {
		defer closeSession()
	}
	sanitize := mcpSecretFilter(settings)
	if err != nil {
		return result, fmt.Errorf("检查 MCP %q：%s", name, sanitize(err.Error()))
	}

	for _, providerTool := range tools {
		info, err := providerTool.Info(ctx)
		if err != nil {
			return result, fmt.Errorf("读取 MCP %q 工具：%s", name, sanitize(err.Error()))
		}
		result.Tools = append(result.Tools, AgentCapability{Name: info.Name, Description: sanitize(info.Desc)})
	}
	result.CheckedAt = time.Now().UTC()
	return result, nil
}

func mcpSecretFilter(settings mcpServerConfig) func(string) string {
	secrets := []string{settings.URL}
	for _, value := range settings.Env {
		secrets = append(secrets, value)
	}
	for name, value := range settings.Headers {
		secrets = append(secrets, value)
		if strings.EqualFold(name, "Authorization") {
			_, token, ok := strings.Cut(value, " ")
			if ok {
				secrets = append(secrets, token)
			}
		}
	}
	if parsed, err := url.Parse(settings.URL); err == nil && parsed != nil {
		for _, values := range parsed.Query() {
			secrets = append(secrets, values...)
		}
	}
	slices.SortFunc(secrets, func(a, b string) int { return len(b) - len(a) })
	return func(text string) string {
		for _, secret := range secrets {
			if secret != "" {
				text = strings.ReplaceAll(text, secret, "[已隐藏]")
			}
		}
		return text
	}
}

// PrepareAgentResource resolves only files referenced by the settings and creates
// the application defaults on explicit request. It does not overwrite files.
func PrepareAgentResource(configPath, kind string, index int) (string, error) {
	if kind == "config" {
		return configPath, ensureAgentFile(configPath, "{}\n")
	}
	if kind != "skills" && kind != "instruction" {
		return "", errors.New("未知 AI 资源类型")
	}
	config, err := loadAgentConfig(configPath)
	if err != nil {
		return "", err
	}
	if kind == "skills" {
		path := config.SkillsDir
		if path == "" {
			path = defaultSkillsDir(configPath)
		}
		return path, os.MkdirAll(path, 0o755)
	}
	paths := instructionPaths(configPath, config)
	defaultPath := defaultInstructionPath(configPath)
	if index == -1 {
		if !slices.Contains(paths, defaultPath) {
			return "", errors.New("当前 instructionFiles 未启用默认 AGENTS.md")
		}
		return defaultPath, ensureAgentFile(defaultPath, "")
	}
	if index < 0 || index >= len(paths) {
		return "", errors.New("工作指令位置无效，请刷新后重试")
	}
	path := paths[index]
	if path == defaultPath {
		return path, ensureAgentFile(path, "")
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("工作指令不是普通文件：%s", path)
	}
	return path, nil
}

func ensureAgentFile(path, initial string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if errors.Is(err, os.ErrExist) {
		info, err := os.Stat(path)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("AI 资源不是普通文件：%s", path)
		}
		return nil
	}
	if err != nil {
		return err
	}
	_, err = io.WriteString(file, initial)
	return errors.Join(err, file.Close())
}

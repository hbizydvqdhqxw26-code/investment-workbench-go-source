package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/cloudwego/eino-ext/adk/backend/local"
	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/adk/filesystem"
	"github.com/cloudwego/eino/adk/middlewares/agentsmd"
	files "github.com/cloudwego/eino/adk/middlewares/filesystem"
	"github.com/cloudwego/eino/adk/middlewares/skill"
)

type agentConfig struct {
	SkillsDir        string                     `json:"skillsDir"`
	EnableShell      bool                       `json:"enableShell"`
	InstructionFiles []string                   `json:"instructionFiles"`
	MCPServers       map[string]mcpServerConfig `json:"mcpServers"`
}

func loadAgentConfig(path string) (agentConfig, error) {
	var config agentConfig
	if path == "" {
		return config, nil
	}
	raw, err := os.ReadFile(path)
	if err == nil {
		if err := json.Unmarshal(raw, &config); err != nil {
			return config, fmt.Errorf("读取 AI 配置 %s：%w", path, err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return config, fmt.Errorf("读取 AI 配置 %s：%w", path, err)
	}
	dir, err := filepath.Abs(filepath.Dir(path))
	if err != nil {
		return config, err
	}
	if config.SkillsDir == "" {
		defaultSkills := filepath.Join(dir, "skills")
		if _, err := os.Stat(defaultSkills); !errors.Is(err, os.ErrNotExist) {
			config.SkillsDir = defaultSkills
		}
	} else if !filepath.IsAbs(config.SkillsDir) {
		config.SkillsDir = filepath.Join(dir, config.SkillsDir)
	}
	if config.InstructionFiles == nil {
		defaultInstruction := filepath.Join(dir, "AGENTS.md")
		if _, err := os.Stat(defaultInstruction); !errors.Is(err, os.ErrNotExist) {
			config.InstructionFiles = []string{defaultInstruction}
		}
	}
	for i, path := range config.InstructionFiles {
		if !filepath.IsAbs(path) {
			config.InstructionFiles[i] = filepath.Join(dir, path)
		}
	}
	return config, nil
}

func agentFileHandlers(ctx context.Context, config agentConfig) ([]adk.ChatModelAgentMiddleware, error) {
	if config.SkillsDir == "" && len(config.InstructionFiles) == 0 {
		return nil, nil
	}
	localBackend, err := local.NewBackend(ctx, &local.Config{})
	if err != nil {
		return nil, err
	}
	fullFiles := completeFileRead{localBackend}
	var handlers []adk.ChatModelAgentMiddleware
	if len(config.InstructionFiles) > 0 {
		instructions, err := agentsmd.New(ctx, &agentsmd.Config{
			Backend:       fullFiles,
			AgentsMDFiles: config.InstructionFiles,
		})
		if err != nil {
			return nil, err
		}
		handlers = append(handlers, instructions)
	}
	if config.SkillsDir == "" {
		return handlers, nil
	}
	backend, err := newSkillBackend(ctx, config.SkillsDir, fullFiles)
	if err != nil {
		return nil, err
	}
	skills, err := listSkills(ctx, backend)
	if err != nil {
		return nil, err
	}
	if len(skills) == 0 {
		return handlers, nil
	}
	skillHandler, err := skill.NewMiddleware(ctx, &skill.Config{Backend: backend})
	if err != nil {
		return nil, err
	}
	filesConfig := files.MiddlewareConfig{Backend: localBackend}
	if config.EnableShell {
		configureSkillShell(&filesConfig, localBackend, config.SkillsDir)
	}
	fileHandler, err := files.New(ctx, &filesConfig)
	if err != nil {
		return nil, err
	}
	return append(handlers, skillHandler, fileHandler), nil
}

// The Eino reader contract uses Limit 0 for the whole file. Local defaults
// to 2000 lines, which is useful in read_file but would truncate directives.
type completeFileRead struct{ filesystem.Backend }

func (f completeFileRead) Read(ctx context.Context, input *filesystem.ReadRequest) (*filesystem.FileContent, error) {
	request := *input
	if request.Limit == 0 {
		request.Limit = math.MaxInt
	}
	result, err := f.Backend.Read(ctx, &request)
	if err != nil {
		// This version of local does not wrap os.ErrNotExist; agentsmd relies
		// on its distinction from fatal read errors for missing @imports.
		if _, statErr := os.Stat(request.FilePath); errors.Is(statErr, os.ErrNotExist) {
			return nil, statErr
		}
		return nil, err
	}
	return &filesystem.FileContent{Content: strings.TrimPrefix(result.Content, "\uFEFF")}, nil
}

// The official skill parser strips the first tab on each line assuming
// a line-number prefix. Supply that format without changing real tabs.
type skillFiles struct{ filesystem.Backend }

func (f skillFiles) Read(ctx context.Context, input *filesystem.ReadRequest) (*filesystem.FileContent, error) {
	result, err := f.Backend.Read(ctx, input)
	if err != nil {
		return nil, err
	}
	return &filesystem.FileContent{Content: "1\t" + strings.ReplaceAll(result.Content, "\n", "\n1\t")}, nil
}

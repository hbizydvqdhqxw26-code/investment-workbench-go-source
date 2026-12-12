//go:build !windows

package chat

import (
	"os/exec"

	"github.com/cloudwego/eino/adk/filesystem"
	files "github.com/cloudwego/eino/adk/middlewares/filesystem"
)

func configureAgentCommand(*exec.Cmd) {}

func configureSkillShell(config *files.MiddlewareConfig, shell filesystem.StreamingShell, _ string) {
	config.StreamingShell = shell
}

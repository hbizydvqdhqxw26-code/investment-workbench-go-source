package chat

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"os/exec"
	"strconv"
	"syscall"
	"unicode/utf16"

	"github.com/cloudwego/eino/adk/filesystem"
	files "github.com/cloudwego/eino/adk/middlewares/filesystem"
	"golang.org/x/sys/windows"
)

func configureAgentCommand(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	cmd.Cancel = func() error {
		// Shells and stdio launchers can have live children holding the transport pipes.
		killTree := exec.Command("taskkill.exe", "/PID", strconv.Itoa(cmd.Process.Pid), "/T", "/F")
		killTree.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
		if err := killTree.Run(); err == nil {
			return nil
		}
		return cmd.Process.Kill()
	}
}

func configureSkillShell(config *files.MiddlewareConfig, _ filesystem.StreamingShell, dir string) {
	config.Shell = powershell{dir: dir}
}

type powershell struct {
	dir string
}

type commandOutput struct {
	bytes.Buffer
	truncated bool
}

func (output *commandOutput) Write(raw []byte) (int, error) {
	const maximum = 64 << 10
	remaining := maximum - output.Len()
	if len(raw) > remaining {
		_, _ = output.Buffer.Write(raw[:remaining])
		output.truncated = true
	} else {
		_, _ = output.Buffer.Write(raw)
	}
	return len(raw), nil
}

func (p powershell) Execute(ctx context.Context, request *filesystem.ExecuteRequest) (*filesystem.ExecuteResponse, error) {
	code := "[Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)\n" + request.Command
	raw, err := binary.Append(nil, binary.LittleEndian, utf16.Encode([]rune(code)))
	if err != nil {
		return nil, err
	}
	cmd := agentCommand(ctx, "powershell.exe", "-NoLogo", "-NoProfile", "-NonInteractive", "-EncodedCommand", base64.StdEncoding.EncodeToString(raw))
	cmd.Dir = p.dir
	var output commandOutput
	cmd.Stdout, cmd.Stderr = &output, &output
	err = cmd.Run()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	exitCode := 0
	if err != nil {
		var failed *exec.ExitError
		if !errors.As(err, &failed) {
			return nil, err
		}
		exitCode = failed.ExitCode()
	}
	return &filesystem.ExecuteResponse{Output: output.String(), ExitCode: &exitCode, Truncated: output.truncated}, nil
}

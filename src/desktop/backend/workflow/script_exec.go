package workflow

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const (
	defaultScriptTimeout = 30 * time.Second
	scriptPipeWait       = 2 * time.Second
	maxScriptOutput      = 8 << 20
	maxScriptDiagnostics = 16 << 10
)

// ScriptExecutor runs approved local scripts. Command can provide a specific runtime
// executable and arguments. It still runs through the same process and I/O contract.
type ScriptExecutor struct {
	Timeout time.Duration
	Command func(Language, string) (program string, args []string, err error)
}

func scriptCommand(language Language, path string) (string, []string, error) {
	switch language {
	case LanguageNode:
		node, err := exec.LookPath("node")
		return node, []string{path}, err
	case LanguagePython:
		for _, name := range []string{"python", "python3"} {
			if python, err := exec.LookPath(name); err == nil {
				return python, []string{"-I", "-B", path}, nil
			}
		}
		return "", nil, errors.New("python or python3 was not found on PATH")
	default:
		return "", nil, fmt.Errorf("unsupported workflow script language %q", language)
	}
}

func (s ScriptExecutor) Execute(ctx context.Context, language Language, path string, input json.RawMessage) (json.RawMessage, error) {
	if !json.Valid(input) {
		return nil, errors.New("script stdin must be one JSON value")
	}
	if s.Timeout < 0 {
		return nil, errors.New("script timeout must be positive")
	}
	timeout := s.Timeout
	if timeout == 0 {
		timeout = defaultScriptTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	command := s.Command
	if command == nil {
		command = scriptCommand
	}
	program, args, err := command(language, path)
	if err != nil {
		return nil, fmt.Errorf("find %s runtime: %w", language, err)
	}
	cmd := exec.Command(program, args...)
	cmd.Dir = filepath.Dir(path)
	cmd.Stdin = bytes.NewReader(input)
	stdout := scriptBuffer{limit: maxScriptOutput}
	stderr := scriptBuffer{limit: maxScriptDiagnostics}
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	cmd.WaitDelay = scriptPipeWait
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	stop, err := startScriptProcess(cmd)
	if err != nil {
		return nil, fmt.Errorf("start %s script: %w", language, err)
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	select {
	case err = <-exited:
		err = errors.Join(err, stop())
	case <-ctx.Done():
		stopErr := stop()
		<-exited
		return nil, fmt.Errorf("%s script stopped: %w", language, errors.Join(ctx.Err(), stopErr))
	}
	if ctx.Err() != nil {
		return nil, fmt.Errorf("%s script stopped: %w", language, errors.Join(ctx.Err(), err))
	}
	if err != nil {
		return nil, fmt.Errorf("%s script failed: %w (%s)", language, err, strings.TrimSpace(stderr.contents.String()))
	}
	if stdout.truncated {
		return nil, fmt.Errorf("%s script stdout exceeded %d bytes", language, maxScriptOutput)
	}
	result := bytes.TrimSpace(stdout.contents.Bytes())
	if !json.Valid(result) {
		return nil, errors.New("script stdout must contain exactly one JSON value")
	}
	return result, nil
}

type scriptBuffer struct {
	contents  bytes.Buffer
	limit     int
	truncated bool
}

func (b *scriptBuffer) Write(p []byte) (int, error) {
	n := len(p)
	remaining := b.limit - b.contents.Len()
	if n > remaining {
		p = p[:remaining]
		b.truncated = true
	}
	_, _ = b.contents.Write(p)
	return n, nil
}

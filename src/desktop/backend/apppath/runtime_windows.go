package apppath

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/atomicfile"
)

const mcpExeName = "guanlan-data.exe"

// RuntimePublishResult identifies the exact companion expected by the launcher.
type RuntimePublishResult struct {
	MCPExecutable string
}

// PublishMCPCompanion 把随桌面打包的数据 MCP 程序同步到固定位置，并写一份 mcp-config.json 样例，返回期望的程序路径
// （失败时也返回，便于桌面报告缺失的副本）。只发布程序本身：CLI 是独立产品，不再发布桌面的数据目录、stock.db 或快照配置给它。
func PublishMCPCompanion(exeDir string) (result RuntimePublishResult, err error) {
	dir, isolated, err := MCPStateDir()
	if err != nil {
		return result, err
	}
	if exeDir == "" {
		return result, errors.New("cannot locate the desktop executable directory")
	}
	exeDir, err = filepath.Abs(exeDir)
	if err != nil {
		return result, fmt.Errorf("resolve desktop executable directory: %w", err)
	}

	var target string
	var targetErr error
	if isolated {
		target = filepath.Join(dir, mcpExeName)
	} else {
		target, targetErr = fixedMCPExecutable()
	}
	result.MCPExecutable = target
	source := filepath.Join(exeDir, mcpExeName)
	executable, syncErr := syncMCPExecutable(source, target)
	if isolated && executable != target {
		executable = ""
	}
	if isolated && !regularFile(target) {
		executable = ""
		syncErr = errors.Join(syncErr, fmt.Errorf("isolated MCP executable missing or not a regular file: %s", target))
	}

	// Publish the usable fallback if the fixed executable is unavailable.
	command := executable
	if command == "" && !isolated {
		command = target
	}
	var sampleErr error
	if command != "" {
		type stdioServer struct {
			Command string   `json:"command"`
			Args    []string `json:"args"`
		}
		sample := struct {
			Servers map[string]stdioServer `json:"mcpServers"`
		}{Servers: map[string]stdioServer{"guanlan": {Command: command, Args: []string{"mcp"}}}}
		sampleErr = writeRuntimeJSON(filepath.Join(dir, "mcp-config.json"), sample)
	}
	return result, errors.Join(targetErr, syncErr, sampleErr)
}

func fixedMCPExecutable() (string, error) {
	dir := os.Getenv("LOCALAPPDATA")
	if dir == "" {
		var err error
		dir, err = os.UserCacheDir()
		if err != nil {
			return "", fmt.Errorf("locate the fixed MCP directory: %w", err)
		}
	}
	return filepath.Abs(filepath.Join(dir, "Guanlan", "bin", mcpExeName))
}

func syncMCPExecutable(source, target string) (string, error) {
	fallback := func() string {
		if regularFile(target) {
			return target
		}
		if regularFile(source) {
			return source
		}
		return ""
	}
	src, err := os.Open(source)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) && regularFile(target) {
			return target, nil
		}
		return fallback(), fmt.Errorf("open packaged MCP executable: %w", err)
	}
	defer src.Close()
	info, err := src.Stat()
	if err != nil {
		return fallback(), fmt.Errorf("inspect packaged MCP executable: %w", err)
	}
	if !info.Mode().IsRegular() {
		return fallback(), fmt.Errorf("cannot read packaged MCP executable as a regular file: %s", source)
	}
	if target == "" {
		return source, nil
	}
	if sameExecutable(src, info.Size(), target) {
		return target, nil
	}
	if err := atomicfile.Write(target, src, 0o755); err != nil {
		return fallback(), fmt.Errorf("replace fixed MCP executable (possibly in use by a client): %w", err)
	}
	return target, nil
}

func sameExecutable(src *os.File, size int64, target string) bool {
	dst, err := os.Open(target)
	if err != nil {
		return false
	}
	defer dst.Close()
	dstInfo, err := dst.Stat()
	if err != nil || !dstInfo.Mode().IsRegular() || dstInfo.Size() != size {
		return false
	}
	srcHash, dstHash := sha256.New(), sha256.New()
	_, srcErr := io.Copy(srcHash, io.NewSectionReader(src, 0, size))
	_, dstErr := io.Copy(dstHash, dst)
	return srcErr == nil && dstErr == nil && bytes.Equal(srcHash.Sum(nil), dstHash.Sum(nil))
}

func writeRuntimeJSON(path string, value any) error {
	raw, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	if err := atomicfile.Write(path, bytes.NewReader(append(raw, '\n')), 0o600); err != nil {
		return fmt.Errorf("publish %s: %w", filepath.Base(path), err)
	}
	return nil
}

// MCPStateDir 是桌面发布数据 MCP 程序副本与 mcp-config.json 样例的目录；只有显式设置 GUANLAN_MCP_CONFIG_DIR 时才隔离。
// 独立 CLI 不读这里：它不认观澜的数据目录、运行配置或 stock.db。
func MCPStateDir() (dir string, isolated bool, err error) {
	if dir = os.Getenv("GUANLAN_MCP_CONFIG_DIR"); dir != "" {
		dir, err = filepath.Abs(dir)
		return dir, true, err
	}
	dir, err = os.UserConfigDir()
	if err != nil {
		return "", false, err
	}
	return filepath.Join(dir, "Guanlan"), false, nil
}

func regularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

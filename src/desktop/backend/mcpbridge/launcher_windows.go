package mcpbridge

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/atomicfile"
	"go-stock/backend/apppath"

	"golang.org/x/sys/windows"
)

const (
	launcherName           = "guanlan-mcp.cmd"
	endpointName           = "mcp-ui-connection.bin"
	maxSealedEndpointBytes = 4096
)

const cmdSyntax = "\"%&<>|()^\r\n"

// launcherScript 让外部 Agent 用固定路径启动桌面可执行文件的界面 MCP 模式（UIServerArg）。
// 桌面每次启动都按当前可执行文件重写；隔离实例额外带上自己的状态目录，界面服务据此找到本实例的管道凭据。
// 展开在关闭延迟展开的引号内进行，空格与 Unicode 不需要批处理转义；cmd.exe 语法字符一律拒绝。
func launcherScript(exe, isolatedDir string) (string, error) {
	for _, path := range []string{exe, isolatedDir} {
		if strings.ContainsAny(path, cmdSyntax) {
			return "", fmt.Errorf("Guanlan launcher path contains unsupported cmd.exe characters: %s", path)
		}
	}
	script := "@echo off\r\nsetlocal DisableDelayedExpansion\r\n"
	if isolatedDir != "" {
		script += "set \"GUANLAN_MCP_CONFIG_DIR=" + isolatedDir + "\"\r\n"
	}
	return script + "\"" + exe + "\" " + UIServerArg + "\r\nexit /b %errorlevel%\r\n", nil
}

// LaunchConfig can be passed directly as an MCP stdio command and argument list.
type LaunchConfig struct {
	Command string   `json:"command"`
	Args    []string `json:"args"`
}

// PublishLauncher writes the fixed launcher (which starts this executable with
// UIServerArg) and atomically switches it to this desktop instance. The signed Windows-user protection covers both the pipe ID
// and the token. Neither value is passed in process arguments or environments.
func (b *Bridge) PublishLauncher() (LaunchConfig, error) {
	b.publishMu.Lock()
	defer b.publishMu.Unlock()
	select {
	case <-b.done:
		return LaunchConfig{}, ErrDesktopUnavailable
	default:
	}
	dir, err := launcherDir()
	if err != nil {
		return LaunchConfig{}, err
	}
	path := filepath.Join(dir, launcherName)
	// cmd.exe treats these as syntax even when another runtime assembles argv.
	if strings.ContainsAny(path, cmdSyntax) {
		return LaunchConfig{}, errors.New("Guanlan launcher path contains unsupported cmd.exe characters")
	}
	_, isolated, err := apppath.MCPStateDir()
	if err != nil {
		return LaunchConfig{}, err
	}
	isolatedDir := ""
	if isolated {
		isolatedDir = dir
	}
	exe, err := os.Executable()
	if err != nil {
		return LaunchConfig{}, fmt.Errorf("locate Guanlan desktop executable: %w", err)
	}
	script, err := launcherScript(exe, isolatedDir)
	if err != nil {
		return LaunchConfig{}, err
	}
	systemDir, err := windows.GetSystemDirectory()
	if err != nil {
		return LaunchConfig{}, fmt.Errorf("locate system cmd.exe: %w", err)
	}
	contents, err := json.Marshal(b.endpoint)
	if err != nil {
		return LaunchConfig{}, errors.New("encode Guanlan UI credentials")
	}
	defer clear(contents)
	sealed, err := protectEndpoint(contents, true)
	if err != nil {
		return LaunchConfig{}, err
	}
	// The command is constant across sessions. Do not replace it while cmd.exe
	// may be reading it just to update the independently protected endpoint.
	if old, err := os.ReadFile(path); err != nil || string(old) != script {
		if err := atomicfile.Write(path, strings.NewReader(script), 0o700); err != nil {
			return LaunchConfig{}, fmt.Errorf("publish Guanlan launcher: %w", err)
		}
	}
	if err := publishEndpoint(dir, sealed); err != nil {
		return LaunchConfig{}, fmt.Errorf("publish protected Guanlan endpoint: %w", err)
	}
	b.publishedDir = dir
	return LaunchConfig{
		Command: filepath.Join(systemDir, "cmd.exe"),
		Args:    []string{"/d", "/v:off", "/c", path},
	}, nil
}

func publishEndpoint(dir string, sealed []byte) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	staged := endpointName + ".publish-" + rand.Text()
	defer root.Remove(staged)
	if err := atomicfile.Write(filepath.Join(dir, staged), bytes.NewReader(sealed), 0o600); err != nil {
		return err
	}
	// On Windows Root.Rename can replace a shared file while its old
	// readers finish, unlike the MoveFileEx used by os.Rename.
	return root.Rename(staged, endpointName)
}

func launcherDir() (string, error) {
	dir, _, err := apppath.MCPStateDir()
	return dir, err
}

func readEndpoint() (endpoint, error) {
	dir, err := launcherDir()
	if err != nil {
		return endpoint{}, err
	}
	return readEndpointAt(dir)
}

func readEndpointAt(dir string) (endpoint, error) {
	f, err := openEndpoint(dir)
	if err != nil {
		return endpoint{}, ErrDesktopUnavailable
	}
	defer f.Close()
	sealed, err := io.ReadAll(io.LimitReader(f, maxSealedEndpointBytes+1))
	if err != nil || len(sealed) == 0 || len(sealed) > maxSealedEndpointBytes {
		return endpoint{}, ErrDesktopUnavailable
	}
	raw, err := protectEndpoint(sealed, false)
	if err != nil {
		return endpoint{}, ErrDesktopUnavailable
	}
	defer clear(raw)
	var ep endpoint
	if err := json.Unmarshal(raw, &ep); err != nil || !validHex(ep.ID, 16) || !validHex(ep.Token, 32) {
		return endpoint{}, ErrDesktopUnavailable
	}
	return ep, nil
}

func openEndpoint(dir string) (*os.File, error) {
	// Root.Open permits FILE_SHARE_DELETE on Windows, so an in-flight
	// endpoint read can finish against its snapshot during publication.
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return root.Open(endpointName)
}

func validHex(value string, size int) bool {
	if len(value) != hex.EncodedLen(size) {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func protectEndpoint(input []byte, seal bool) ([]byte, error) {
	source := windows.DataBlob{Size: uint32(len(input)), Data: unsafe.SliceData(input)}
	var dest windows.DataBlob
	var err error
	if seal {
		err = windows.CryptProtectData(&source, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &dest)
	} else {
		err = windows.CryptUnprotectData(&source, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &dest)
	}
	if err != nil {
		return nil, fmt.Errorf("Windows credential protection for Guanlan UI bridge: %w", err)
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(dest.Data)))
	data := unsafe.Slice(dest.Data, int(dest.Size))
	if !seal {
		defer clear(data)
	}
	return bytes.Clone(data), nil
}

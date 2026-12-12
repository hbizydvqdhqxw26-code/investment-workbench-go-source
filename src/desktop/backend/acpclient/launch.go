package acpclient

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"

	"github.com/caelis-labs/acp-go-sdk/transport/stdio"
)

var (
	ErrExecutableNotFound = errors.New("ACP Agent executable not found")
	ErrLaunchDirectory    = errors.New("ACP launch requires an existing absolute working directory")
	ErrLaunchEnvironment  = errors.New("invalid ACP launch environment")
	ErrUnsafeBatchArg     = errors.New("ACP batch command contains an argument unsafe for cmd.exe; use a native executable")
)

type LaunchSpec struct {
	Argv     []string
	CWD      string
	Env      map[string]string
	ProxyEnv map[string]string
}

type LaunchFactory struct {
	// BaseEnv defaults to the process environment. Inject it when the host
	// supplies a tighter environment or obtains proxy settings separately.
	BaseEnv func() []string
}

// Resolve returns launch material, which can contain credentials and should
// not be serialized into diagnostic logs.
func (f LaunchFactory) Resolve(spec LaunchSpec) (stdio.Command, error) {
	if !filepath.IsAbs(spec.CWD) {
		return stdio.Command{}, ErrLaunchDirectory
	}
	cwd := filepath.Clean(spec.CWD)
	if fi, err := os.Stat(cwd); err != nil || !fi.IsDir() {
		return stdio.Command{}, ErrLaunchDirectory
	}
	if len(spec.Argv) == 0 || strings.TrimSpace(spec.Argv[0]) == "" {
		return stdio.Command{}, ErrExecutableNotFound
	}
	for _, arg := range spec.Argv {
		if strings.ContainsRune(arg, 0) {
			return stdio.Command{}, ErrExecutableNotFound
		}
	}

	readBase := f.BaseEnv
	if readBase == nil {
		readBase = os.Environ
	}
	env := make(map[string]string)
	for _, entry := range readBase() {
		key, value, ok := strings.Cut(entry, "=")
		if ok && key != "" {
			env[envKey(key)] = value
		}
	}
	for k, value := range spec.ProxyEnv {
		switch strings.ToUpper(k) {
		case "HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY":
			if strings.ContainsRune(value, 0) {
				return stdio.Command{}, ErrLaunchEnvironment
			}
			env[envKey(k)] = value
		default:
			return stdio.Command{}, ErrLaunchEnvironment
		}
	}
	for k, value := range spec.Env {
		if k == "" || strings.ContainsAny(k, "=\x00") || strings.ContainsRune(value, 0) {
			return stdio.Command{}, ErrLaunchEnvironment
		}
		env[envKey(k)] = value
	}

	path, err := executablePath(spec.Argv[0], cwd, env)
	if err != nil {
		return stdio.Command{}, err
	}
	path, args, err := platformCommand(path, slices.Clone(spec.Argv[1:]))
	if err != nil {
		return stdio.Command{}, err
	}
	entries := make([]string, 0, len(env))
	for key, value := range env {
		entries = append(entries, key+"="+value)
	}
	sort.Strings(entries)
	return stdio.Command{Executable: path, Args: args, Dir: cwd, Env: entries}, nil
}

func envKey(key string) string {
	if runtime.GOOS == "windows" {
		return strings.ToUpper(key)
	}
	return key
}

func executablePath(command, cwd string, env map[string]string) (string, error) {
	extensions := []string{""}
	if runtime.GOOS == "windows" {
		list := filepath.SplitList(env["PATHEXT"])
		if len(list) == 0 {
			list = []string{".COM", ".EXE", ".BAT", ".CMD"}
		}
		if filepath.Ext(command) == "" {
			extensions = list
		}
	}
	isExplicit := filepath.IsAbs(command) || strings.ContainsRune(command, filepath.Separator)
	if runtime.GOOS == "windows" {
		isExplicit = isExplicit || strings.ContainsRune(command, '/')
	}
	var paths []string
	switch {
	case filepath.IsAbs(command):
		paths = []string{command}
	case isExplicit && filepath.VolumeName(command) == "":
		paths = []string{filepath.Join(cwd, command)}
	case !isExplicit && filepath.VolumeName(command) == "":
		for _, dir := range filepath.SplitList(env[envKey("PATH")]) {
			if filepath.IsAbs(dir) {
				paths = append(paths, filepath.Join(dir, command))
			}
		}
	}
	for _, path := range paths {
		for _, ext := range extensions {
			if ext != "" && (ext[0] != '.' || strings.ContainsAny(ext, "/\\")) {
				continue
			}
			candidate := path + ext
			fi, err := os.Stat(candidate)
			if err == nil && fi.Mode().IsRegular() && (runtime.GOOS == "windows" || fi.Mode().Perm()&0o111 != 0) {
				return filepath.Clean(candidate), nil
			}
		}
	}
	return "", ErrExecutableNotFound
}

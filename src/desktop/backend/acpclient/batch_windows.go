package acpclient

import (
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

func platformCommand(path string, args []string) (string, []string, error) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".cmd", ".bat":
	default:
		return path, args, nil
	}
	// stdio starts a normal argv command. cmd.exe is not an argv parser;
	// exclude shell syntax and forms that it cannot round-trip safely.
	invocation := append([]string{path}, args...)
	for _, arg := range invocation {
		if strings.ContainsAny(arg, "\"%!^&|<>()\r\n") ||
			(strings.ContainsAny(arg, " \t") && strings.HasSuffix(arg, "\\")) {
			return "", nil, ErrUnsafeBatchArg
		}
	}
	systemDir, err := windows.GetSystemDirectory()
	if err != nil {
		return "", nil, ErrExecutableNotFound
	}
	// The unquoted CALL token prevents cmd's /C parser from stripping the
	// executable's surrounding quotes for a path that contains spaces.
	return filepath.Join(systemDir, "cmd.exe"), append([]string{"/d", "/v:off", "/c", "call"}, invocation...), nil
}

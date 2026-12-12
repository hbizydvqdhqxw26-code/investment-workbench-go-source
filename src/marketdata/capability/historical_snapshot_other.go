//go:build !windows

package capability

import "os/exec"

func hideSnapshotConsole(*exec.Cmd) {}

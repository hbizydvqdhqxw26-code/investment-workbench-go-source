package workflow

import (
	"errors"
	"time"

	"golang.org/x/sys/windows"
)

func waitProcessExit(pid int) bool {
	process, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
		return true
	}
	if err != nil {
		return false
	}
	defer windows.CloseHandle(process)
	state, err := windows.WaitForSingleObject(process, uint32((3 * time.Second).Milliseconds()))
	return err == nil && state == windows.WAIT_OBJECT_0
}

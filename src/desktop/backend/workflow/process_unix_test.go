//go:build !windows

package workflow

import (
	"errors"
	"syscall"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

func waitProcessExit(pid int) bool {
	now := resolve.SystemClock().Now
	for deadline := now().Add(3 * time.Second); now().Before(deadline); {
		if errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

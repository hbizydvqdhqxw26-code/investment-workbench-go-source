//go:build !windows

package capability

import "golang.org/x/sys/unix"

func directoryWritable(path string) bool {
	return unix.Access(path, unix.W_OK|unix.X_OK) == nil
}

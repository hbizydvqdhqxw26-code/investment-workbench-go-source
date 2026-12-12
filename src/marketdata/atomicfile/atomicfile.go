// Package atomicfile 同目录写临时文件、落盘后改名替换：替换失败时旧文件保持完整。
// 桌面与独立 CLI 共用，不依赖任何应用目录约定。
package atomicfile

import (
	"io"
	"os"
	"path/filepath"
)

// Write replaces a file after writing and syncing its contents in the same directory.
func Write(path string, contents io.Reader, mode os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	if _, err := io.Copy(tmp, contents); err != nil {
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

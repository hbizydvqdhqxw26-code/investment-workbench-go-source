package atomicfile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 原子性：替换失败时旧内容保持完整，且不留临时文件。
// Windows 上目录只读挡不住写入，用「目标是已有目录」让 Rename 失败——旧数据就是目录里的文件。
func TestWriteKeepsOldDataWhenRenameFails(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "stock_basic.json")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatalf("造目标目录失败：%v", err)
	}
	oldPath := filepath.Join(target, "old.json")
	if err := os.WriteFile(oldPath, []byte("old-data"), 0o644); err != nil {
		t.Fatalf("写旧数据失败：%v", err)
	}

	if err := Write(target, strings.NewReader("new-data"), 0o644); err == nil {
		t.Fatal("目标是目录时替换应失败")
	}
	if b, err := os.ReadFile(oldPath); err != nil || string(b) != "old-data" {
		t.Fatalf("失败后旧数据被破坏：%q err=%v", b, err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("读目录失败：%v", err)
	}
	for _, e := range entries {
		if strings.Contains(e.Name(), ".tmp-") {
			t.Fatalf("失败后留下了临时文件：%s", e.Name())
		}
	}
}

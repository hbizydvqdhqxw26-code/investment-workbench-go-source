package main

import (
	"runtime"
	"strings"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/capability"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/index"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"

	"gorm.io/gorm"
)

// useFixtureArchive 在进程内把样例库只读挂成本次取数的档案，只为核对 CLI 对档案类结果的渲染；
// CLI 本身没有任何参数能打开本地库。
func useFixtureArchive(t *testing.T, path string) {
	t.Helper()
	dao, closeDB, err := capability.OpenHistoryReadOnly(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeDB)
	store := resolve.NewReadOnlyGormStore(func() *gorm.DB { return dao })
	t.Cleanup(sources.Use(store))
	t.Cleanup(index.ConfigureStore(store))
	old := runtimeSource
	runtimeSource = capability.AnomalySource{HistoryDB: path}
	t.Cleanup(func() { runtimeSource = old })
}

// useProductConfigDir 把系统用户配置目录指到临时目录，返回 CLI 自己的配置目录（子进程继承同一组环境变量）。
func useProductConfigDir(t *testing.T) string {
	t.Helper()
	base := t.TempDir()
	switch runtime.GOOS {
	case "windows":
		t.Setenv("AppData", base)
	case "darwin", "ios":
		t.Setenv("HOME", base)
	case "plan9":
		t.Setenv("home", base)
	default:
		t.Setenv("XDG_CONFIG_HOME", base)
	}
	dir := productConfigDir()
	if dir == "" || !strings.HasPrefix(dir, base) {
		t.Fatalf("配置目录没落在临时目录：%q", dir)
	}
	return dir
}

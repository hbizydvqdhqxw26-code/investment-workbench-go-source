package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market/tdx"

	"github.com/tidwall/gjson"
)

// cliChildEnv 测试二进制以它启动时就是 CLI 本身（TestMain 分流）；值是一个已关闭的本地端口，通达信 TCP 指过去，不出网。
const cliChildEnv = "GUANLAN_CLI_TEST_CHILD_TDX"

func runCLIChild(args []string) int {
	tdx.PresetAddresses([]string{os.Getenv(cliChildEnv)}, "main", "mac", "macEx", "ex")
	err := run(context.Background(), args, os.Stdout, os.Stderr)
	if err != nil && !isSilentError(err) {
		fmt.Fprintln(os.Stderr, err)
	}
	if err != nil {
		return exitCodeFor(err)
	}
	return 0
}

// connectLog 本地代理：只记下要连的主机并拒绝，不转发任何请求。
type connectLog struct {
	mu    sync.Mutex
	hosts []string
}

func (l *connectLog) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	l.mu.Lock()
	l.hosts = append(l.hosts, r.Host)
	l.mu.Unlock()
	http.Error(w, "test proxy refuses", http.StatusForbidden)
}

func (l *connectLog) snapshot() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.hosts)
}

// configInstance 一份独立的 CLI 配置：自己的系统用户配置目录、出口代理与 Key 文件。
type configInstance struct {
	name, closedTDX string
	dataDir         string
	base            string   // 本实例的系统用户配置根
	wrote           []string // 测试写入的配置文件（相对 base）
	env             []string
	proxy           *connectLog
}

func newConfigInstance(t *testing.T, name, fuyaoKey string) *configInstance {
	t.Helper()
	inst := &configInstance{name: name, proxy: &connectLog{}}
	srv := httptest.NewServer(inst.proxy)
	t.Cleanup(srv.Close)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	inst.closedTDX = listener.Addr().String()
	_ = listener.Close()

	base := t.TempDir()
	inst.base = base
	inst.dataDir = filepath.Join(t.TempDir(), "marketdata")
	dir := filepath.Join(base, productDirName)
	switch runtime.GOOS {
	case "windows":
		inst.env = []string{"AppData=" + base}
	case "darwin":
		inst.env = []string{"HOME=" + base}
		dir = filepath.Join(base, "Library", "Application Support", productDirName)
	default:
		inst.env = []string{"XDG_CONFIG_HOME=" + base}
	}
	inst.env = append(inst.env, cliChildEnv+"="+inst.closedTDX)
	domains := []string{"eastmoney.com", "aicubes.cn", "gtimg.cn", "sinajs.cn"}
	egressCfg, err := json.Marshal(map[string]any{"proxy_url": srv.URL, "proxy_domains": domains})
	if err != nil {
		t.Fatal(err)
	}
	inst.writeConfig(t, filepath.Join(dir, "market-egress.json"), egressCfg)
	if fuyaoKey != "" {
		inst.writeConfig(t, filepath.Join(dir, "market-api-keys.json"),
			[]byte(fmt.Sprintf(`{"version":1,"keys":{"fuyao":%q}}`, fuyaoKey)))
	}
	return inst
}

func (c *configInstance) writeConfig(t *testing.T, path string, raw []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	rel, err := filepath.Rel(c.base, path)
	if err != nil {
		t.Fatal(err)
	}
	c.wrote = append(c.wrote, filepath.ToSlash(rel))
}

// files 列出配置根下的全部文件：CLI 本批不建目录、不落缓存，应只剩测试写入的配置。
func (c *configInstance) files(t *testing.T) []string {
	t.Helper()
	var got []string
	err := filepath.WalkDir(c.base, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(c.base, path)
		got = append(got, filepath.ToSlash(rel))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(got)
	return got
}

func (c *configInstance) run(t *testing.T, ctx context.Context, args ...string) gjson.Result {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, exe, append([]string{"--data-dir", c.dataDir}, args...)...)
	cmd.Dir = t.TempDir()
	// 不继承本机代理、Key 与配置目录：结果只能来自本实例。
	cmd.Env = append(slices.DeleteFunc(os.Environ(), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		switch strings.ToUpper(name) {
		case "HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY", "FUYAO_API_KEY", "TICKFLOW_API_KEY",
			"XDG_CONFIG_HOME", "APPDATA", "HOME", "WB_SNAPSHOT_CONFIG", "GUANLAN_MCP_CONFIG_DIR":
			return true
		}
		return false
	}), c.env...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	_ = cmd.Run() // unavailable 按约定非零退出；只看包
	if err := contract.ValidatePacket(stdout.Bytes()); err != nil {
		t.Fatalf("%s %v: %v (%v)\nstdout=%s\nstderr=%s", c.name, args, err, cmd.ProcessState, stdout.String(), stderr.String())
	}
	return gjson.ParseBytes(stdout.Bytes())
}

func hostsWith(hosts []string, suffix string) int {
	n := 0
	for _, h := range hosts {
		if host, _, _ := strings.Cut(h, ":"); strings.HasSuffix(host, suffix) {
			n++
		}
	}
	return n
}

// TestTwoConfigInstancesInterleaved：两份 CLI 配置（各自的出口代理，只有 A 配了扶摇 Key）交错、并发查询。
// 每个进程的请求只落在自己实例的代理上；Key 只在 A 生效（只有 A 去连扶摇）；进程间不共享配置或缓存。全程不出网。
func TestTwoConfigInstancesInterleaved(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	a := newConfigInstance(t, "A", "instance-a-placeholder")
	b := newConfigInstance(t, "B", "")

	boards := []string{"board", "rank", "--type", "industry", "--limit", "3"}
	search := []string{"stock", "search", "--query", "600519"}
	step := func(inst *configInstance, args []string) {
		t.Helper()
		other := map[*configInstance]*configInstance{a: b, b: a}[inst]
		before, otherBefore := len(inst.proxy.snapshot()), len(other.proxy.snapshot())
		if p := inst.run(t, ctx, args...); p.Get("status").String() != contract.StatusUnavailable {
			t.Errorf("%s %v：所有请求都被拒，应为 unavailable: %s", inst.name, args, p.Raw)
		}
		mine := inst.proxy.snapshot()[before:]
		if got := other.proxy.snapshot(); len(got) != otherBefore {
			t.Errorf("%s %v 的请求落到了 %s 的代理: %v", inst.name, args, other.name, got[otherBefore:])
		}
		switch {
		case slices.Equal(args, boards) && hostsWith(mine, "eastmoney.com") == 0:
			t.Errorf("%s 板块排行没经本实例出口连东财: %v", inst.name, mine)
		case slices.Equal(args, search) && (hostsWith(mine, "aicubes.cn") > 0) != (inst == a):
			// 名单：有 Key 先走扶摇；没 Key 只剩通达信 TCP（已指向关闭端口），不发 HTTP。
			t.Errorf("%s 名单查询连扶摇与否和它的 Key 不符: %v", inst.name, mine)
		}
	}
	for round := range 2 { // A、B、A、B 交错
		step(a, boards)
		if round == 0 {
			if _, err := os.Stat(filepath.Join(a.dataDir, "market.db")); err != nil {
				t.Fatalf("A data file: %v", err)
			}
			if _, err := os.Stat(filepath.Join(b.dataDir, "market.db")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("A query wrote B data: %v", err)
			}
		}
		step(b, boards)
		step(a, search)
		step(b, search)
	}
	// 并发：两实例同时跑，各自的代理都有新请求。
	beforeA, beforeB := len(a.proxy.snapshot()), len(b.proxy.snapshot())
	var wg sync.WaitGroup
	for _, inst := range []*configInstance{a, b} {
		wg.Go(func() {
			inst.run(t, ctx, boards...)
			inst.run(t, ctx, search...)
		})
	}
	wg.Wait()
	if len(a.proxy.snapshot()) == beforeA || len(b.proxy.snapshot()) == beforeB {
		t.Errorf("并发时有实例没走自己的代理: A %d→%d, B %d→%d", beforeA, len(a.proxy.snapshot()), beforeB, len(b.proxy.snapshot()))
	}

	// Key 只在 A 生效：每次名单查询 A 都去连扶摇；B 没有 Key 文件，从不连扶摇（没读到 A 的 Key）。
	if n := hostsWith(a.proxy.snapshot(), "aicubes.cn"); n == 0 {
		t.Errorf("A 配了扶摇 Key 却没连扶摇: %v", a.proxy.snapshot())
	}
	if n := hostsWith(b.proxy.snapshot(), "aicubes.cn"); n != 0 {
		t.Errorf("B 没配 Key 却连了扶摇 %d 次: %v", n, b.proxy.snapshot())
	}
	for _, inst := range []*configInstance{a, b} {
		want := slices.Sorted(slices.Values(inst.wrote))
		if got := inst.files(t); !slices.Equal(got, want) {
			t.Errorf("%s 配置根下多了文件: %v, 只应有 %v", inst.name, got, want)
		}
	}
	t.Logf("A 代理: %v", a.proxy.snapshot())
	t.Logf("B 代理: %v", b.proxy.snapshot())
}

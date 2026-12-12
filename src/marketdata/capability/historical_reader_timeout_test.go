package capability

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/kline"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

// Re-exec the test binary through the real exec.CommandContext boundary. No
// Python installation or command-factory mock is needed to exercise termination.
func TestMain(m *testing.M) {
	if len(os.Args) > 4 && os.Args[1] == "-B" && filepath.Base(os.Args[4]) == "p678-test-reader" {
		args := os.Args[5:]
		cwd, err := os.Getwd()
		if err != nil {
			os.Exit(3)
		}
		if len(args) >= 2 && args[len(args)-2] == "--coverage" {
			period := args[len(args)-1]
			if os.WriteFile(filepath.Join(cwd, "started-"+period), []byte("started"), 0600) != nil {
				os.Exit(3)
			}
			until := time.Now().Add(5 * time.Second)
			for {
				_, poolErr := os.Stat(filepath.Join(cwd, "started-pool"))
				_, dayErr := os.Stat(filepath.Join(cwd, "started-1d"))
				_, minuteErr := os.Stat(filepath.Join(cwd, "started-5m"))
				if poolErr == nil && dayErr == nil && minuteErr == nil {
					break
				}
				if time.Now().After(until) {
					fmt.Fprintln(os.Stderr, "coverage sources did not overlap")
					os.Exit(3)
				}
				time.Sleep(10 * time.Millisecond)
			}
			fmt.Printf(`{"period":%q,"status":"ok"}`, period)
			os.Exit(0)
		}
		kind := "snapshot"
		if len(args) > 0 && args[0] == "--root" {
			kind = "bars"
		}
		marker := filepath.Join(cwd, "started-"+kind)
		until := time.Now().Add(36 * time.Second)
		for time.Now().Before(until) {
			if os.WriteFile(marker, []byte(fmt.Sprint(time.Now().UnixNano())), 0600) != nil {
				os.Exit(3)
			}
			time.Sleep(10 * time.Millisecond)
		}
		os.Exit(3)
	}
	// 单元测试不连在线日线源；要测在线补数的用 useClosedDailyBars 显式给样例。
	closedDailyBars = func(context.Context, string, string, int) resolve.Envelope[kline.Series] {
		return resolve.Envelope[kline.Series]{Status: contract.StatusUnavailable}
	}
	forwardDailyBars = closedDailyBars
	// 单元测试也不连通达信盘后包、股本档案与扶摇：要用的用例自己装样例（seedCapabilityTDXStore、
	// sources.UseShareCapitalOn / UseShareCapitalSeries）。否则已收盘日会去实网取真实数据，结果随网络而变。
	sources.TDXFetch = func(context.Context, string) ([]market.TDXDailyRow, error) {
		return nil, errors.New("测试不联网：通达信盘后包未装样例")
	}
	sources.UseShareCapitalOn(nil)
	sources.UseShareCapitalSeries(nil)
	os.Unsetenv("FUYAO_API_KEY")
	os.Exit(m.Run())
}

func historicalReaderFixture(t *testing.T) snapshotLink {
	t.Helper()
	root := t.TempDir()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	link := snapshotLink{Python: executable, Cwd: root, Script: filepath.Join(root, "p678-test-reader"), BarsReader: filepath.Join(root, "p678-test-reader"), BarsDailyRoot: root, BarsMinutesRoot: root,
		Snapshots: []frozenSnapshot{{Date: "2026-11-26", Time: "15:00:00", Facts: filepath.Join(root, "facts.json")}}}
	raw, err := json.Marshal(link)
	if err != nil {
		t.Fatal(err)
	}
	for path, data := range map[string][]byte{link.Script: {}, link.Snapshots[0].Facts: []byte("{}"), filepath.Join(root, "snapshot-link.json"): raw} {
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("WB_SNAPSHOT_CONFIG", filepath.Join(root, "snapshot-link.json"))
	return link
}

func TestCoveragePoolAndBothBarsPeriodsOverlap(t *testing.T) {
	link := historicalReaderFixture(t)
	old := poolStoredFn
	t.Cleanup(func() { poolStoredFn = old })
	poolStoredFn = func(ctx context.Context, _ int) ([]string, map[string]market.PoolSnapshot, error) {
		if err := os.WriteFile(filepath.Join(link.Cwd, "started-pool"), []byte("started"), 0600); err != nil {
			return nil, nil, err
		}
		for {
			_, dayErr := os.Stat(filepath.Join(link.Cwd, "started-1d"))
			_, minuteErr := os.Stat(filepath.Join(link.Cwd, "started-5m"))
			if dayErr == nil && minuteErr == nil {
				return []string{}, map[string]market.PoolSnapshot{}, nil
			}
			select {
			case <-ctx.Done():
				return nil, nil, ctx.Err()
			case <-time.After(10 * time.Millisecond):
			}
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	p, err := (AnomalySource{}).Coverage(ctx)
	if err != nil || p.Data == nil {
		t.Fatalf("coverage serialized: %+v %v", p, err)
	}
	state := p.Data.CurrentState.(coverageState)
	for _, period := range []string{"1d", "5m"} {
		var value map[string]string
		if err := json.Unmarshal(state.Bars[period], &value); err != nil || value["period"] != period || value["status"] != "ok" {
			t.Fatalf("period %s lost: %s %v", period, state.Bars[period], err)
		}
	}
}

func TestHistoricalReadersDefaultAndCallerTimeoutTerminateChildren(t *testing.T) {
	link := historicalReaderFixture(t)
	for _, mode := range []string{"default", "shorter"} {
		t.Run(mode, func(t *testing.T) {
			var wg sync.WaitGroup
			for _, kind := range []string{"bars", "snapshot"} {
				wg.Go(func() {
					marker := filepath.Join(link.Cwd, "started-"+kind)
					if err := os.Remove(marker); err != nil && !os.IsNotExist(err) {
						t.Error(err)
						return
					}
					ctx, cancel := context.WithCancel(t.Context()) // no deadline in default case
					if mode == "shorter" {
						cancel()
						ctx, cancel = context.WithTimeout(t.Context(), 500*time.Millisecond)
					}
					defer cancel()
					watchdog := time.AfterFunc(34*time.Second, cancel)
					defer watchdog.Stop()
					start := time.Now()
					var err error
					if kind == "bars" {
						_, err = link.runBarsReader(ctx, link.Cwd, "--query", "{}")
					} else {
						_, err = HistoricalSnapshot(ctx, HistoricalSnapshotInput{Action: "summary", Date: "2026-11-26"})
					}
					elapsed := time.Since(start)
					t.Logf("%s %s elapsed=%s error=%v", mode, kind, elapsed, err)
					if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "deadline") {
						t.Errorf("%s %s did not report deadline: %v", mode, kind, err)
					}
					if mode == "default" && (elapsed < 29*time.Second || elapsed >= 33*time.Second) {
						t.Errorf("%s default bound not 30s: %s", kind, elapsed)
					}
					if mode == "shorter" && elapsed >= 2*time.Second {
						t.Errorf("%s ignored caller deadline: %s", kind, elapsed)
					}
					before, readErr := os.ReadFile(marker)
					if readErr != nil {
						t.Errorf("%s child never ran: %v", kind, readErr)
						return
					}
					time.Sleep(100 * time.Millisecond)
					after, readErr := os.ReadFile(marker)
					if readErr != nil || string(before) != string(after) {
						t.Errorf("%s child still writes after timeout: %v", kind, readErr)
					}
				})
			}
			wg.Wait()
		})
	}
}

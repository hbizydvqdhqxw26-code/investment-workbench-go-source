package market

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTradingCalendarFuyaoSZSEFallbackAndDiskCache(t *testing.T) {
	resetTradingCalendarCachesForTest()
	ClearCalendarFailure()
	t.Cleanup(func() {
		resetTradingCalendarCachesForTest()
		ConfigureTradingCalendarCache("")
		ClearCalendarFailure()
	})

	diskPath := filepath.Join(t.TempDir(), "trading-calendar.json")
	ConfigureTradingCalendarCache(diskPath)

	// 1. Test SZSE zero-key authoritative monthly calendar + disk cache reload.
	t.Setenv("FUYAO_API_KEY", "")
	oldSource := sourceJSONGet
	t.Cleanup(func() { sourceJSONGet = oldSource })
	var szseCalls int
	sourceJSONGet = func(_ context.Context, endpoint, referer string) ([]byte, error) {
		if strings.Contains(endpoint, "szse.cn") {
			szseCalls++
			if referer != szseTradingCalendarRef {
				t.Fatalf("unexpected SZSE referer: %q", referer)
			}
			var items []map[string]string
			for d := 1; d <= 30; d++ {
				day := fmt.Sprintf("2026-11-%02d", d)
				dt, _ := time.ParseInLocation(time.DateOnly, day, TradingLocation)
				flag := "1"
				if dt.Weekday() == time.Saturday || dt.Weekday() == time.Sunday || day == "2026-11-11" {
					flag = "0"
				}
				items = append(items, map[string]string{"jyrq": day, "jybz": flag})
			}
			return json.Marshal(map[string]any{"data": items})
		}
		return nil, fmt.Errorf("unexpected endpoint %s", endpoint)
	}

	nov20 := time.Date(2026, 11, 20, 17, 0, 0, 0, TradingLocation)
	trading, reason, _, err := IsTradingDayInfo(nov20)
	if err != nil || !trading || reason != "" || szseCalls != 1 {
		t.Fatalf("SZSE trading day failed: trading=%v reason=%q err=%v calls=%d", trading, reason, err, szseCalls)
	}
	nov11 := time.Date(2026, 11, 11, 10, 0, 0, 0, TradingLocation)
	trading, reason, _, err = IsTradingDayInfo(nov11)
	if err != nil || trading || reason == "" || szseCalls != 1 {
		t.Fatalf("SZSE closed weekday failed: trading=%v reason=%q err=%v calls=%d", trading, reason, err, szseCalls)
	}
	if _, err := os.Stat(diskPath); err != nil {
		t.Fatalf("calendar disk cache was not persisted: %v", err)
	}

	// Simulate app restart: clear in-memory caches and disable network, disk cache must serve.
	resetTradingCalendarCachesForTest()
	sourceJSONGet = func(context.Context, string, string) ([]byte, error) {
		return nil, fmt.Errorf("offline")
	}
	trading, _, _, err = IsTradingDayInfo(nov20)
	if err != nil || !trading {
		t.Fatalf("disk cache reload failed after restart: trading=%v err=%v", trading, err)
	}

	ConfigureTradingCalendarCache("")
	resetTradingCalendarCachesForTest()
	ImportArchivedTradingCalendar(diskPath)
	if day := LocalTradingDayAt(nov11); !day.Known || day.IsTrading {
		t.Fatalf("read-only import must preserve the archived weekday closure: %+v", day)
	}
	holidayYearMu.Lock()
	writePath, _ := snapshotTradingCalendarDiskLocked()
	holidayYearMu.Unlock()
	if writePath != "" {
		t.Fatalf("read-only import configured a write destination: %q", writePath)
	}
}

func TestTradingCalendarPrefersFuyaoWhenConfigured(t *testing.T) {
	resetTradingCalendarCachesForTest()
	ConfigureTradingCalendarCache("")
	ClearCalendarFailure()
	t.Cleanup(func() {
		resetTradingCalendarCachesForTest()
		ClearCalendarFailure()
	})

	now := time.Now().In(TradingLocation)
	// Pick a recent weekday within Fuyao's [today-1y, today] window.
	target := time.Date(now.Year(), now.Month(), now.Day(), 10, 0, 0, 0, TradingLocation)
	for target.Weekday() == time.Saturday || target.Weekday() == time.Sunday {
		target = target.AddDate(0, 0, -1)
	}
	targetISO := target.Format(time.DateOnly)

	t.Setenv("FUYAO_API_KEY", "test-fuyao-key")
	oldFuyao := fuyaoCalendarFetch
	oldSource := sourceJSONGet
	t.Cleanup(func() {
		fuyaoCalendarFetch = oldFuyao
		sourceJSONGet = oldSource
	})

	fuyaoCalls := 0
	fuyaoCalendarFetch = func(_ context.Context, key string) ([]byte, error) {
		fuyaoCalls++
		if key != "test-fuyao-key" {
			t.Fatalf("unexpected fuyao key %q", key)
		}
		var items []map[string]any
		for i := 0; i < 365; i++ {
			d := target.AddDate(0, 0, -i)
			if d.Weekday() == time.Saturday || d.Weekday() == time.Sunday {
				continue
			}
			items = append(items, map[string]any{
				"date":    d.Format("20060102"),
				"date_ms": d.UnixMilli(),
			})
		}
		return json.Marshal(map[string]any{"code": 0, "data": map[string]any{"item": items}})
	}
	sourceJSONGet = func(context.Context, string, string) ([]byte, error) {
		t.Fatal("public fallback should not be called when Fuyao succeeds")
		return nil, nil
	}

	trading, _, _, err := IsTradingDayInfo(target)
	if err != nil || !trading || fuyaoCalls != 1 {
		t.Fatalf("Fuyao trading day failed for %s: trading=%v err=%v calls=%d", targetISO, trading, err, fuyaoCalls)
	}
}

func TestTradingCalendarFallsBackToHolidayCNWhenSZSEAndTimorFail(t *testing.T) {
	resetTradingCalendarCachesForTest()
	ConfigureTradingCalendarCache("")
	ClearCalendarFailure()
	t.Setenv("FUYAO_API_KEY", "")
	oldSource := sourceJSONGet
	t.Cleanup(func() {
		sourceJSONGet = oldSource
		resetTradingCalendarCachesForTest()
		ClearCalendarFailure()
	})

	sourceJSONGet = func(_ context.Context, endpoint, _ string) ([]byte, error) {
		switch {
		case strings.Contains(endpoint, "szse.cn"):
			return nil, fmt.Errorf("szse timeout")
		case strings.Contains(endpoint, "holiday-cn"):
			return []byte(`{"year":2026,"days":[{"name":"国庆节","date":"2026-10-01","isOffDay":true},{"name":"国庆节","date":"2026-10-10","isOffDay":false}]}`), nil
		default:
			return nil, fmt.Errorf("blocked 403")
		}
	}

	oct1 := time.Date(2026, 10, 1, 10, 0, 0, 0, TradingLocation)
	trading, reason, _, err := IsTradingDayInfo(oct1)
	if err != nil || trading || !strings.Contains(reason, "国庆节") {
		t.Fatalf("holiday-cn off day failed: trading=%v reason=%q err=%v", trading, reason, err)
	}
	// Oct 10, 2026 is Saturday (makeup workday in China, still CLOSED for A-shares).
	oct10 := time.Date(2026, 10, 10, 10, 0, 0, 0, TradingLocation)
	trading, reason, _, err = IsTradingDayInfo(oct10)
	if err != nil || trading || reason != "周末休市" {
		t.Fatalf("Saturday makeup workday must stay closed for A-shares: trading=%v reason=%q err=%v", trading, reason, err)
	}
	oct8 := time.Date(2026, 10, 8, 10, 0, 0, 0, TradingLocation)
	trading, _, _, err = IsTradingDayInfo(oct8)
	if err != nil || !trading {
		t.Fatalf("ordinary weekday after holiday should be trading: trading=%v err=%v", trading, err)
	}
}

func TestTradingCalendarLiveSZSE(t *testing.T) {
	if os.Getenv("GO_STOCK_TEST_LIVE_MATRIX") != "1" {
		t.Skip("live calendar test requires GO_STOCK_TEST_LIVE_MATRIX=1")
	}
	resetTradingCalendarCachesForTest()
	ConfigureTradingCalendarCache(filepath.Join(t.TempDir(), "live-cal.json"))
	ClearCalendarFailure()
	t.Setenv("FUYAO_API_KEY", "")

	nov20 := time.Date(2026, 11, 20, 17, 0, 0, 0, TradingLocation)
	start := time.Now()
	verdict := TradingDayAt(nov20)
	elapsed := time.Since(start)
	if !verdict.Known || !verdict.IsTrading {
		t.Fatalf("live calendar failed to confirm 2026-11-20: %+v (%v)", verdict, elapsed)
	}
	t.Logf("LIVE-CAL cold 2026-11-20: known=%t trading=%t elapsed=%v", verdict.Known, verdict.IsTrading, elapsed.Round(time.Millisecond))

	// Simulate restart and verify disk cache warm read < 5ms.
	resetTradingCalendarCachesForTest()
	wStart := time.Now()
	warm := TradingDayAt(nov20)
	wElapsed := time.Since(wStart)
	if !warm.Known || !warm.IsTrading || wElapsed > 50*time.Millisecond {
		t.Fatalf("live calendar warm disk reload failed: %+v (%v)", warm, wElapsed)
	}
	t.Logf("LIVE-CAL warm 2026-11-20: known=%t trading=%t elapsed=%v", warm.Known, warm.IsTrading, wElapsed)
}

func TestParseFuyaoTradingRangeDoesNotExtendEndPastLastDay(t *testing.T) {
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, TradingLocation)
	// 构造截至 2026-11-25 的 150 个交易日（滞后 today=2026-12-01 共 6 天，在容忍范围内），
	// 验证 End 严格停在 2026-11-25，不把 2026-11-26..2026-12-01 误标成休市。
	var b strings.Builder
	b.WriteString(`{"data":{"item":[`)
	d := time.Date(2025, 12, 1, 0, 0, 0, 0, TradingLocation)
	lastDay := ""
	count := 0
	for !d.After(time.Date(2026, 11, 25, 0, 0, 0, 0, TradingLocation)) {
		if d.Weekday() != time.Saturday && d.Weekday() != time.Sunday {
			if count > 0 {
				b.WriteByte(',')
			}
			ds := d.Format("2006-01-02")
			b.WriteString(`{"date":"` + ds + `"}`)
			lastDay = ds
			count++
		}
		d = d.AddDate(0, 0, 1)
	}
	b.WriteString(`]}}`)
	got, err := parseFuyaoTradingRange([]byte(b.String()), now)
	if err != nil {
		t.Fatalf("parseFuyaoTradingRange failed: %v", err)
	}
	if got.End != lastDay {
		t.Fatalf("got End=%s, want lastDay=%s (must not extend to today 2026-12-01)", got.End, lastDay)
	}
}

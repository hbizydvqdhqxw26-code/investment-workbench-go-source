package market

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market/egress"
	"golang.org/x/sync/singleflight"
)

// ===== A股交易日/节假日本地判断核心 =====
// 交易日判定按权威度分级（均走单飞 + 内存与可选本地文件缓存）：
//  1. 扶摇交易日历（配置了 FUYAO_API_KEY 且目标日期落入其近一年窗口）
//  2. 深交所官方月历（零 Key 权威交易所一手来源，直接给出每日 jybz 开闭市标志）
//  3. 公共国务院节假日年表（holiday-cn CDN / jiejiariapi / timor.tech）
//  4. timor.tech 单日降级
//
// 周末（含调休补班周末）在 A 股一律休市，零网络直判。

const (
	fuyaoTradingCalendarURL = "https://fuyao.aicubes.cn/api/a-share/calendar/trading-days"
	szseTradingCalendarURL  = "https://www.szse.cn/api/report/exchange/onepersistenthour/monthList?month=%s"
	szseTradingCalendarRef  = "https://www.szse.cn/"
	holidayCNYearURL        = "https://cdn.jsdelivr.net/gh/NateScarlet/holiday-cn@master/%s.json"
	jiejiariYearURL         = "https://api.jiejiariapi.com/v1/holidays/%s"
	timorYearURL            = "https://timor.tech/api/holiday/year/%s/"
	timorDayURL             = "https://timor.tech/api/holiday/info/%s"
	tradingCalendarCacheVer = 1
	tradingCalendarMaxBody  = 2 << 20
	tradingMonthCurrentTTL  = 24 * time.Hour
	tradingMonthPastTTL     = 30 * 24 * time.Hour
	fuyaoCalendarTTL        = 12 * time.Hour
	holidayYearTTL          = 24 * time.Hour
	fuyaoCalendarMinDays    = 180
	fuyaoCalendarMaxLagDays = 20
	szseMonthMinDays        = 28
)

type holidayYearEntry struct {
	Holiday bool   `json:"holiday"` // true=法定假（休市），false=调休补班（上班）
	Name    string `json:"name"`
	Wage    int    `json:"wage"`
	Rest    int    `json:"rest"`
}

type holidayYearResp struct {
	Code    int                         `json:"code"`
	Holiday map[string]holidayYearEntry `json:"holiday"` // key: "MM-DD"
}

type holidayYearTable struct {
	Entries  map[string]holidayYearEntry `json:"entries"`
	LoadedAt time.Time                   `json:"loadedAt"`
}

type tradingMonthTable struct {
	Days     map[string]bool `json:"days"` // key: "YYYY-MM-DD" -> true=交易日
	Source   string          `json:"source"`
	LoadedAt time.Time       `json:"loadedAt"`
}

type fuyaoTradingRange struct {
	Start    string          `json:"start"`
	End      string          `json:"end"`
	Days     map[string]bool `json:"days"` // key: "YYYY-MM-DD" -> true=交易日
	LoadedAt time.Time       `json:"loadedAt"`
}

type tradingCalendarDiskCache struct {
	Version int                           `json:"version"`
	Months  map[string]*tradingMonthTable `json:"months,omitempty"`
	Fuyao   *fuyaoTradingRange            `json:"fuyao,omitempty"`
	Years   map[string]*holidayYearTable  `json:"years,omitempty"`
}

var (
	holidayYearMu       sync.Mutex
	holidayYearTables   = map[string]*holidayYearTable{}
	tradingMonthTables  = map[string]*tradingMonthTable{}
	fuyaoCalendarCache  *fuyaoTradingRange
	calendarDiskPath    string
	calendarDiskLoaded  bool
	calendarStoreLoad   func(string) [][]byte
	calendarStoreSave   func(context.Context, string, string, []byte)
	calendarSingleGroup singleflight.Group

	calendarHTTPClient = &http.Client{
		Timeout:   marketRequestTimeout,
		Transport: egress.Transport(),
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	// 可在测试中替换，默认走扶摇官方交易日历接口（仅配置 FUYAO_API_KEY 时调用）。
	fuyaoCalendarFetch = fetchFuyaoTradingCalendarLive
)

// ConfigureTradingCalendarCache 配置交易日历本地持久化路径（跨重启毫秒复用）。
func ConfigureTradingCalendarCache(path string) {
	path = strings.TrimSpace(path)
	if path != "" {
		if abs, err := filepath.Abs(path); err == nil {
			path = abs
		}
	}
	holidayYearMu.Lock()
	if calendarDiskPath != path {
		calendarDiskPath = path
		calendarDiskLoaded = false
	}
	holidayYearMu.Unlock()
}

// UseTradingCalendarCache isolates the standalone product's calendar from desktop state.
// The product stores months, years and the Fuyao range independently.
func UseTradingCalendarCache(load func(string) [][]byte, save func(context.Context, string, string, []byte)) func() {
	holidayYearMu.Lock()
	oldPath, oldLoaded := calendarDiskPath, calendarDiskLoaded
	oldLoad, oldSave := calendarStoreLoad, calendarStoreSave
	oldMonths, oldYears, oldFuyao := tradingMonthTables, holidayYearTables, fuyaoCalendarCache
	calendarDiskPath, calendarDiskLoaded = "", false
	calendarStoreLoad, calendarStoreSave = load, save
	tradingMonthTables, holidayYearTables, fuyaoCalendarCache = map[string]*tradingMonthTable{}, map[string]*holidayYearTable{}, nil
	holidayYearMu.Unlock()
	return func() {
		holidayYearMu.Lock()
		defer holidayYearMu.Unlock()
		calendarDiskPath, calendarDiskLoaded = oldPath, oldLoaded
		calendarStoreLoad, calendarStoreSave = oldLoad, oldSave
		tradingMonthTables, holidayYearTables, fuyaoCalendarCache = oldMonths, oldYears, oldFuyao
	}
}

func resetTradingCalendarCachesForTest() {
	holidayYearMu.Lock()
	holidayYearTables = map[string]*holidayYearTable{}
	tradingMonthTables = map[string]*tradingMonthTable{}
	fuyaoCalendarCache = nil
	calendarDiskLoaded = false
	holidayYearMu.Unlock()
}

// ImportArchivedTradingCalendar imports a historical profile's calendar without
// using that file as the destination for later calendar updates.
func ImportArchivedTradingCalendar(path string) {
	holidayYearMu.Lock()
	defer holidayYearMu.Unlock()
	readTradingCalendarDiskLocked(path)
}

func loadTradingCalendarDiskLocked() {
	if calendarDiskLoaded {
		return
	}
	calendarDiskLoaded = true
	if calendarStoreLoad != nil {
		for _, source := range []string{"szse", "holidays", "fuyao"} {
			for _, raw := range calendarStoreLoad(source) {
				loadTradingCalendarSnapshotLocked(raw)
			}
		}
	} else if calendarDiskPath != "" {
		readTradingCalendarDiskLocked(calendarDiskPath)
	}
}

func readTradingCalendarDiskLocked(path string) {
	raw, err := os.ReadFile(path)
	if err == nil {
		loadTradingCalendarSnapshotLocked(raw)
	}
}

func loadTradingCalendarSnapshotLocked(raw []byte) {
	if len(raw) == 0 || len(raw) > tradingCalendarMaxBody {
		return
	}
	var disk tradingCalendarDiskCache
	if json.Unmarshal(raw, &disk) != nil || disk.Version != tradingCalendarCacheVer {
		return
	}
	for k, v := range disk.Months {
		if v != nil && len(v.Days) >= szseMonthMinDays {
			if _, exists := tradingMonthTables[k]; !exists {
				tradingMonthTables[k] = v
			}
		}
	}
	if disk.Fuyao != nil && len(disk.Fuyao.Days) >= fuyaoCalendarMinDays && fuyaoCalendarCache == nil {
		fuyaoCalendarCache = disk.Fuyao
	}
	for k, v := range disk.Years {
		if v != nil && v.Entries != nil {
			if _, exists := holidayYearTables[k]; !exists {
				holidayYearTables[k] = v
			}
		}
	}
}

func persistTradingCalendarLocked(ctx context.Context, source, date string, disk tradingCalendarDiskCache) (string, []byte) {
	if calendarStoreSave != nil {
		disk.Version = tradingCalendarCacheVer
		if raw, err := json.Marshal(disk); err == nil {
			calendarStoreSave(ctx, source, date, raw)
		}
		return "", nil
	}
	return snapshotTradingCalendarDiskLocked()
}

func snapshotTradingCalendarDiskLocked() (string, []byte) {
	if calendarDiskPath == "" {
		return "", nil
	}
	disk := tradingCalendarDiskCache{
		Version: tradingCalendarCacheVer,
		Months:  tradingMonthTables,
		Fuyao:   fuyaoCalendarCache,
		Years:   holidayYearTables,
	}
	data, err := json.Marshal(disk)
	if err != nil {
		return "", nil
	}
	return calendarDiskPath, data
}

func writeTradingCalendarDisk(path string, data []byte) {
	if path == "" || len(data) == 0 {
		return
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	tmp, err := os.CreateTemp(dir, "trading-calendar-*.tmp")
	if err != nil {
		return
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return
	}
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(path)
		if err := os.Rename(tmpPath, path); err != nil {
			_ = os.Remove(tmpPath)
		}
	}
}

func tradingMonthFresh(table *tradingMonthTable, monthKey string, now time.Time) bool {
	if table == nil || len(table.Days) < szseMonthMinDays {
		return false
	}
	currentMonth := now.In(TradingLocation).Format("2006-01")
	ttl := tradingMonthCurrentTTL
	if monthKey < currentMonth {
		ttl = tradingMonthPastTTL
	}
	return now.Sub(table.LoadedAt) < ttl
}

// LocalTradingDayAt 仅查本地内存与磁盘表判定是否交易日，绝不发起任何网络请求。
// 命中返回 Known=true；未命中返回 Known=false，由调用方显式标为未知或交给后台补数。
func LocalTradingDayAt(t time.Time) TradingDayVerdict {
	local := t.In(TradingLocation)
	if historical, ok := historicalWeekendSession(local); ok {
		return historical
	}
	if local.Weekday() == time.Saturday || local.Weekday() == time.Sunday {
		return TradingDayVerdict{IsTrading: false, Known: true, Reason: "周末休市"}
	}
	isoDate := local.Format(time.DateOnly)
	monthKey := local.Format("2006-01")
	yearKey := strconv.Itoa(local.Year())

	holidayYearMu.Lock()
	loadTradingCalendarDiskLocked()
	if m := tradingMonthTables[monthKey]; m != nil && len(m.Days) >= szseMonthMinDays {
		if isTrading, ok := m.Days[isoDate]; ok {
			holidayYearMu.Unlock()
			if !isTrading {
				return TradingDayVerdict{IsTrading: false, Known: true, Reason: "交易所休市"}
			}
			return TradingDayVerdict{IsTrading: true, Known: true}
		}
	}
	if f := fuyaoCalendarCache; f != nil && isoDate >= f.Start && isoDate <= f.End {
		isTrading := f.Days[isoDate]
		holidayYearMu.Unlock()
		if !isTrading {
			return TradingDayVerdict{IsTrading: false, Known: true, Reason: "交易所休市"}
		}
		return TradingDayVerdict{IsTrading: true, Known: true}
	}
	if y := holidayYearTables[yearKey]; y != nil && y.Entries != nil {
		e, ok := y.Entries[local.Format("01-02")]
		holidayYearMu.Unlock()
		if ok && e.Holiday {
			return TradingDayVerdict{IsTrading: false, Known: true, Reason: "法定节假日(" + e.Name + ")"}
		}
		return TradingDayVerdict{IsTrading: true, Known: true}
	}
	holidayYearMu.Unlock()
	return TradingDayVerdict{IsTrading: true, Known: false, Reason: "本地交易日历未缓存"}
}

func lookupCachedTradingDay(t time.Time, now time.Time) (trading bool, reason string, hit bool) {
	isoDate := t.Format(time.DateOnly)
	monthKey := t.Format("2006-01")
	yearKey := strconv.Itoa(t.Year())

	holidayYearMu.Lock()
	loadTradingCalendarDiskLocked()
	if m := tradingMonthTables[monthKey]; tradingMonthFresh(m, monthKey, now) {
		if isTrading, ok := m.Days[isoDate]; ok {
			holidayYearMu.Unlock()
			if !isTrading {
				return false, "交易所休市", true
			}
			return true, "", true
		}
	}
	if f := fuyaoCalendarCache; f != nil && now.Sub(f.LoadedAt) < fuyaoCalendarTTL &&
		isoDate >= f.Start && isoDate <= f.End {
		isTrading := f.Days[isoDate]
		holidayYearMu.Unlock()
		if !isTrading {
			return false, "交易所休市", true
		}
		return true, "", true
	}
	if y := holidayYearTables[yearKey]; y != nil && now.Sub(y.LoadedAt) < holidayYearTTL {
		e, ok := y.Entries[t.Format("01-02")]
		holidayYearMu.Unlock()
		if ok && e.Holiday {
			return false, "法定节假日(" + e.Name + ")", true
		}
		return true, "", true
	}
	holidayYearMu.Unlock()
	return false, "", false
}

func fetchFuyaoTradingCalendarLive(ctx context.Context, apiKey string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fuyaoTradingCalendarURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", omUA)
	req.Header.Set("X-API-Key", apiKey)
	resp, err := calendarHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("扶摇交易日历返回 HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, tradingCalendarMaxBody+1))
	if err != nil {
		return nil, err
	}
	if len(body) > tradingCalendarMaxBody {
		return nil, fmt.Errorf("扶摇交易日历响应超限")
	}
	return body, nil
}

func parseFuyaoTradingRange(body []byte, now time.Time) (*fuyaoTradingRange, error) {
	var resp struct {
		Code    any    `json:"code"`
		Message string `json:"message"`
		Data    struct {
			Item []struct {
				Date   string `json:"date"`
				DateMS int64  `json:"date_ms"`
			} `json:"item"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, err
	}
	switch code := resp.Code.(type) {
	case nil:
	case float64:
		if code != 0 {
			return nil, fmt.Errorf("扶摇交易日历错误 code=%.0f: %s", code, resp.Message)
		}
	case string:
		if code != "" && code != "0" {
			return nil, fmt.Errorf("扶摇交易日历错误 code=%s: %s", code, resp.Message)
		}
	default:
		return nil, fmt.Errorf("扶摇交易日历返回未知 code=%v", code)
	}
	days := make(map[string]bool, len(resp.Data.Item))
	ordered := make([]string, 0, len(resp.Data.Item))
	for _, row := range resp.Data.Item {
		iso := normalizeCalendarISODate(row.Date, row.DateMS)
		if iso == "" || days[iso] {
			continue
		}
		days[iso] = true
		ordered = append(ordered, iso)
	}
	if len(ordered) < fuyaoCalendarMinDays {
		return nil, fmt.Errorf("扶摇交易日历记录不足(%d)", len(ordered))
	}
	sort.Strings(ordered)
	lastDay := ordered[len(ordered)-1]
	minAcceptableLast := now.In(TradingLocation).AddDate(0, 0, -fuyaoCalendarMaxLagDays).Format(time.DateOnly)
	if lastDay < minAcceptableLast {
		return nil, fmt.Errorf("扶摇交易日历截至 %s 过旧", lastDay)
	}
	// 扶摇日历滞后时（lastDay < today）只声明实际覆盖到 lastDay，
	// 避免把 (lastDay, today] 内的真实交易日误判为「交易所休市」，由深交所日历自然兜底。
	end := lastDay
	return &fuyaoTradingRange{
		Start:    ordered[0],
		End:      end,
		Days:     days,
		LoadedAt: now,
	}, nil
}

func normalizeCalendarISODate(raw string, ms int64) string {
	raw = strings.TrimSpace(raw)
	if len(raw) == 8 {
		if parsed, err := time.Parse("20060102", raw); err == nil {
			return parsed.Format(time.DateOnly)
		}
	}
	if len(raw) >= 10 {
		prefix := raw[:10]
		if parsed, err := time.Parse(time.DateOnly, prefix); err == nil {
			return parsed.Format(time.DateOnly)
		}
	}
	if ms > 0 {
		return time.UnixMilli(ms).In(TradingLocation).Format(time.DateOnly)
	}
	return ""
}

func getFuyaoTradingRange(now time.Time) (*fuyaoTradingRange, error) {
	apiKey := ProviderAPIKey(ProviderKeyFuyao)
	if apiKey == "" {
		return nil, fmt.Errorf("未配置 FUYAO_API_KEY")
	}
	holidayYearMu.Lock()
	loadTradingCalendarDiskLocked()
	if fuyaoCalendarCache != nil && now.Sub(fuyaoCalendarCache.LoadedAt) < fuyaoCalendarTTL {
		cached := fuyaoCalendarCache
		holidayYearMu.Unlock()
		return cached, nil
	}
	holidayYearMu.Unlock()

	val, err, _ := calendarSingleGroup.Do("fuyao-calendar", func() (any, error) {
		ctx, cancel := context.WithTimeout(context.Background(), marketRequestTimeout)
		defer cancel()
		body, err := fuyaoCalendarFetch(ctx, apiKey)
		if err != nil {
			return nil, err
		}
		parsed, err := parseFuyaoTradingRange(body, time.Now())
		if err != nil {
			return nil, err
		}
		holidayYearMu.Lock()
		fuyaoCalendarCache = parsed
		path, snap := persistTradingCalendarLocked(ctx, "fuyao", now.In(TradingLocation).Format(time.DateOnly), tradingCalendarDiskCache{Fuyao: parsed})
		holidayYearMu.Unlock()
		writeTradingCalendarDisk(path, snap)
		return parsed, nil
	})
	if err != nil {
		return nil, err
	}
	return val.(*fuyaoTradingRange), nil
}

func parseSZSETradingMonth(body []byte, monthKey string, now time.Time) (*tradingMonthTable, error) {
	var resp struct {
		Data []struct {
			Jyrq string `json:"jyrq"`
			Jybz string `json:"jybz"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, err
	}
	days := make(map[string]bool, len(resp.Data))
	prefix := monthKey + "-"
	for _, row := range resp.Data {
		iso := strings.TrimSpace(row.Jyrq)
		if !strings.HasPrefix(iso, prefix) {
			continue
		}
		if _, err := time.Parse(time.DateOnly, iso); err != nil {
			continue
		}
		switch strings.TrimSpace(row.Jybz) {
		case "1":
			days[iso] = true
		case "0":
			days[iso] = false
		default:
			return nil, fmt.Errorf("深交所月历标志无效: %q", row.Jybz)
		}
	}
	if len(days) < szseMonthMinDays {
		return nil, fmt.Errorf("深交所 %s 月历天数不足(%d)", monthKey, len(days))
	}
	return &tradingMonthTable{
		Days:     days,
		Source:   "szse",
		LoadedAt: now,
	}, nil
}

func getSZSETradingMonth(monthKey string, now time.Time) (*tradingMonthTable, error) {
	holidayYearMu.Lock()
	loadTradingCalendarDiskLocked()
	if m := tradingMonthTables[monthKey]; tradingMonthFresh(m, monthKey, now) {
		holidayYearMu.Unlock()
		return m, nil
	}
	holidayYearMu.Unlock()

	val, err, _ := calendarSingleGroup.Do("szse-month:"+monthKey, func() (any, error) {
		ctx, cancel := context.WithTimeout(context.Background(), marketRequestTimeout)
		defer cancel()
		body, err := marketJSONGet(ctx, fmt.Sprintf(szseTradingCalendarURL, monthKey), szseTradingCalendarRef)
		if err != nil {
			return nil, err
		}
		table, err := parseSZSETradingMonth(body, monthKey, time.Now())
		if err != nil {
			return nil, err
		}
		holidayYearMu.Lock()
		tradingMonthTables[monthKey] = table
		path, snap := persistTradingCalendarLocked(ctx, "szse", monthKey+"-01", tradingCalendarDiskCache{Months: map[string]*tradingMonthTable{monthKey: table}})
		holidayYearMu.Unlock()
		writeTradingCalendarDisk(path, snap)
		return table, nil
	})
	if err != nil {
		return nil, err
	}
	return val.(*tradingMonthTable), nil
}

func parseHolidayCNYear(body []byte, year int) (map[string]holidayYearEntry, error) {
	var resp struct {
		Year int `json:"year"`
		Days []struct {
			Name     string `json:"name"`
			Date     string `json:"date"`
			IsOffDay bool   `json:"isOffDay"`
		} `json:"days"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, err
	}
	if resp.Year != year || len(resp.Days) == 0 {
		return nil, fmt.Errorf("holiday-cn %d 年表数据不匹配", year)
	}
	entries := make(map[string]holidayYearEntry, len(resp.Days))
	prefix := fmt.Sprintf("%04d-", year)
	for _, d := range resp.Days {
		if !strings.HasPrefix(d.Date, prefix) || len(d.Date) != 10 {
			continue
		}
		entries[d.Date[5:]] = holidayYearEntry{
			Holiday: d.IsOffDay,
			Name:    d.Name,
		}
	}
	if len(entries) == 0 {
		return nil, fmt.Errorf("holiday-cn %d 年表为空", year)
	}
	return entries, nil
}

func parseJiejiariYear(body []byte, year int) (map[string]holidayYearEntry, error) {
	var resp map[string]struct {
		Date     string `json:"date"`
		Name     string `json:"name"`
		IsOffDay bool   `json:"isOffDay"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, err
	}
	entries := make(map[string]holidayYearEntry, len(resp))
	prefix := fmt.Sprintf("%04d-", year)
	for k, v := range resp {
		date := v.Date
		if date == "" {
			date = k
		}
		if !strings.HasPrefix(date, prefix) || len(date) != 10 {
			continue
		}
		entries[date[5:]] = holidayYearEntry{
			Holiday: v.IsOffDay,
			Name:    v.Name,
		}
	}
	if len(entries) == 0 {
		return nil, fmt.Errorf("jiejiari %d 年表为空", year)
	}
	return entries, nil
}

// getHolidayYearTable 取某年节假日年表（多源回退 + 24h 内存与磁盘缓存）。
func getHolidayYearTable(year int) (map[string]holidayYearEntry, error) {
	key := strconv.Itoa(year)
	holidayYearMu.Lock()
	loadTradingCalendarDiskLocked()
	if t, ok := holidayYearTables[key]; ok && time.Since(t.LoadedAt) < holidayYearTTL {
		entries := t.Entries
		holidayYearMu.Unlock()
		return entries, nil
	}
	holidayYearMu.Unlock()

	val, err, _ := calendarSingleGroup.Do("holiday-year:"+key, func() (any, error) {
		var lastErr error
		// 1. holiday-cn（基于国务院办公厅节假日公告）
		if body, err := fetchCalendarRaw(fmt.Sprintf(holidayCNYearURL, key)); err == nil {
			if entries, perr := parseHolidayCNYear(body, year); perr == nil {
				return storeHolidayYearTable(key, entries), nil
			} else {
				lastErr = perr
			}
		} else {
			lastErr = err
		}
		// 2. jiejiariapi
		if body, err := fetchCalendarRaw(fmt.Sprintf(jiejiariYearURL, key)); err == nil {
			if entries, perr := parseJiejiariYear(body, year); perr == nil {
				return storeHolidayYearTable(key, entries), nil
			} else {
				lastErr = perr
			}
		} else {
			lastErr = err
		}
		// 3. timor.tech（旧主源保留作末级兜底）
		var resp holidayYearResp
		if err := fetchCalendarJSON(fmt.Sprintf(timorYearURL, key), &resp); err == nil {
			if resp.Code == 0 {
				entries := resp.Holiday
				if entries == nil {
					entries = map[string]holidayYearEntry{}
				}
				return storeHolidayYearTable(key, entries), nil
			}
			lastErr = fmt.Errorf("查询%d年节假日数据失败: code %d", year, resp.Code)
		} else {
			lastErr = err
		}
		return nil, fmt.Errorf("查询%d年节假日数据失败: %v", year, lastErr)
	})
	if err != nil {
		return nil, err
	}
	return val.(map[string]holidayYearEntry), nil
}

func storeHolidayYearTable(key string, entries map[string]holidayYearEntry) map[string]holidayYearEntry {
	holidayYearMu.Lock()
	table := &holidayYearTable{Entries: entries, LoadedAt: time.Now()}
	holidayYearTables[key] = table
	path, snap := persistTradingCalendarLocked(context.Background(), "holidays", key+"-01-01", tradingCalendarDiskCache{Years: map[string]*holidayYearTable{key: table}})
	holidayYearMu.Unlock()
	writeTradingCalendarDisk(path, snap)
	return entries
}

// HolidayDayInfo 单日节假日信息（节假日名称/类型/工资倍数/连休天数）。
type HolidayDayInfo struct {
	IsHoliday bool   // true=法定假（休市），false=调休补班（上班）
	Name      string // 节假日/补班名称
	Wage      int    // 工资倍数：2=法定假（3倍工资），3=调休假（2倍工资），1=普通
	Rest      int    // 连休天数
}

// fetchHolidayDayFallback 年表不可用时的降级路径：单日 info 接口（1 次请求，与旧实现持平）。
func fetchHolidayDayFallback(date string) (*HolidayDayInfo, error) {
	var resp struct {
		Code    int `json:"code"`
		Holiday struct {
			Holiday bool   `json:"holiday"`
			Name    string `json:"name"`
			Wage    int    `json:"wage"`
			Rest    int    `json:"rest"`
		} `json:"holiday"`
	}
	err := fetchCalendarJSON(fmt.Sprintf(timorDayURL, date), &resp)
	if err != nil {
		return nil, err
	}
	if resp.Code != 0 {
		return nil, fmt.Errorf("查询节假日信息失败: code %d", resp.Code)
	}
	return &HolidayDayInfo{IsHoliday: resp.Holiday.Holiday, Name: resp.Holiday.Name, Wage: resp.Holiday.Wage, Rest: resp.Holiday.Rest}, nil
}

// IsTradingDayInfo 判断某日是否 A 股交易日。
// 返回：是否交易日、休市原因（交易日为空字符串）、节假日/补班名称（如有）、错误。
// 规则：早期周末按历史交易记录核对；现行日历的周末（含调休补班）休市。
// 工作日优先查权威交易日历（扶摇→深交所官方月历），
// 不可用时再降级国务院节假日年表与单日接口。
func IsTradingDayInfo(t time.Time) (bool, string, string, error) {
	local := t.In(TradingLocation)
	if historical, ok := historicalWeekendSession(local); ok {
		if !historical.Known {
			return false, "", "", fmt.Errorf("%s：%s", local.Format(time.DateOnly), historical.Reason)
		}
		return historical.IsTrading, historical.Reason, "", nil
	}
	if local.Weekday() == time.Saturday || local.Weekday() == time.Sunday {
		return false, "周末休市", "", nil
	}
	now := time.Now()
	if trading, reason, hit := lookupCachedTradingDay(local, now); hit {
		return trading, reason, "", nil
	}

	isoDate := local.Format(time.DateOnly)
	today := now.In(TradingLocation).Format(time.DateOnly)
	oneYearAgo := now.In(TradingLocation).AddDate(-1, 0, 5).Format(time.DateOnly)

	// 1. 扶摇交易日历（已配置 FUYAO_API_KEY 且目标落在近一年窗口内）
	if isoDate >= oneYearAgo && isoDate <= today {
		if fuyao, err := getFuyaoTradingRange(now); err == nil && isoDate >= fuyao.Start && isoDate <= fuyao.End {
			if fuyao.Days[isoDate] {
				return true, "", "", nil
			}
			return false, "交易所休市", "", nil
		}
	}

	// 2. 深交所官方月历（零 Key 权威交易所来源）
	monthKey := local.Format("2006-01")
	if month, err := getSZSETradingMonth(monthKey, now); err == nil {
		if isTrading, ok := month.Days[isoDate]; ok {
			if isTrading {
				return true, "", "", nil
			}
			return false, "交易所休市", "", nil
		}
	}

	// 3. 公共法定节假日年表（holiday-cn → jiejiariapi → timor.tech）
	if entries, err := getHolidayYearTable(local.Year()); err == nil {
		if e, ok := entries[local.Format("01-02")]; ok {
			if e.Holiday {
				return false, "法定节假日(" + e.Name + ")", e.Name, nil
			}
			return true, "", e.Name, nil
		}
		return true, "", "", nil
	}

	// 4. 末级单日接口降级
	info, ferr := fetchHolidayDayFallback(isoDate)
	if ferr != nil {
		return false, "", "", fmt.Errorf("交易日历获取失败: %v", ferr)
	}
	if info.IsHoliday {
		return false, "法定节假日(" + info.Name + ")", info.Name, nil
	}
	return true, "", info.Name, nil
}

// NextTradingDayAfter 返回 start 之后（不含 start 当日）的第 1 个 A 股交易日。
// 连续多日数据异常时提前中止，避免网络故障时退化成逐日请求打满 maxDays。
func NextTradingDayAfter(start time.Time, maxDays int) (time.Time, error) {
	if maxDays <= 0 {
		maxDays = 30
	}
	failCount := 0
	for i := 1; i <= maxDays; i++ {
		d := start.AddDate(0, 0, i)
		trading, _, _, err := IsTradingDayInfo(d)
		if err != nil {
			failCount++
			if failCount >= 3 {
				return time.Time{}, err
			}
			continue
		}
		failCount = 0
		if trading {
			return d, nil
		}
	}
	return time.Time{}, fmt.Errorf("未来%d天内未找到交易日", maxDays)
}

func fetchCalendarRaw(endpoint string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), marketRequestTimeout)
	defer cancel()
	return marketJSONGet(ctx, endpoint, "")
}

func fetchCalendarJSON(endpoint string, dst any) error {
	body, err := fetchCalendarRaw(endpoint)
	if err != nil {
		return err
	}
	return json.Unmarshal(body, dst)
}

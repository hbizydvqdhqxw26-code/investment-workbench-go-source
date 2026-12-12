// Package sources 在线源原始返回的本地缓存（各数据集共用）：像日线一样只存事实，结果由各数据集读时现算。
package sources

import (
	"container/list"
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"sync"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

const (
	tdxBackfillPace    = 2 * time.Second
	tdxBackfillTimeout = 45 * time.Second
	tdxPackageMinDate  = "2022-01-04"
)

var (
	mu               sync.Mutex
	cache            *resolve.RawCache
	tdxBackfiller    *resolve.Backfiller
	tdxWindowWarmMu  sync.Mutex
	tdxWindowWarming = map[string]bool{}
	tdxDaysMu        sync.Mutex
	tdxDays          = map[tdxDayKey]*tdxDayMemo{}
	tdxDayReads      = map[tdxDayKey]*tdxDayMemo{} // In-flight reads, including reads of evicted days.
	tdxDayLRU        list.List
	maxTDXDayMemos   = 300
)

type tdxDayKey struct {
	store resolve.Store
	day   string
}

// tdxDayMemo keeps the finalized record so RawCache still records its original
// fetched_at on every read. Its mutex covers both loading and decoding the day.
type tdxDayMemo struct {
	resolve.Store
	mu      sync.Mutex
	record  resolve.Record
	rows    []market.TDXDailyRow
	decoded bool
	// Protected by tdxDaysMu. Active readers keep an evicted entry reachable
	// until their last read finishes, so a second memo never loads the same day.
	readers int
	element *list.Element
}

func (m *tdxDayMemo) Get(ctx context.Context, key resolve.Key) (resolve.Record, bool, error) {
	if m.record.Finalized {
		return m.record, true, nil
	}
	rec, hit, err := m.Store.Get(ctx, key)
	if err == nil && hit && rec.Finalized {
		m.record = rec
	}
	return rec, hit, err
}

func (m *tdxDayMemo) Put(ctx context.Context, rec resolve.Record) error {
	err := m.Store.Put(ctx, rec)
	if err == nil && rec.Finalized {
		m.record = rec
	}
	return err
}

// Configure 换用指定的库（guanlan-data / MCP 只读打开桌面端 stock.db 时传只读 Store；测试传 MemStore）。
func Configure(store resolve.Store) {
	mu.Lock()
	defer mu.Unlock()
	switchCacheLocked(&resolve.RawCache{Store: store})
}

// switchCacheLocked 换库，并作废换库前排下的全部后台补数（调用方持有 mu）。
func switchCacheLocked(next *resolve.RawCache) {
	cache = next
	tdxDaysMu.Lock()
	tdxDays = map[tdxDayKey]*tdxDayMemo{}
	tdxDayReads = map[tdxDayKey]*tdxDayMemo{}
	tdxDayLRU.Init()
	tdxDaysMu.Unlock()
	resolve.InvalidateBackfills()
}

// Cache 当前的原始返回缓存；没配置（Configure）时不缓存，照样在线取。桌面端 main 用应用库配置它。
func Cache() resolve.RawCache {
	mu.Lock()
	defer mu.Unlock()
	if cache == nil {
		return resolve.RawCache{}
	}
	return *cache
}

// Writable 缓存能不能写：不能写（只读打开）时不排后台补数——取到了也存不下。
func Writable() bool { return resolve.Writable(Cache().Store) }

// TDXFetch 通达信盘后包的在线取数函数（测试可替换）。
var TDXFetch = market.FetchTDXDailyPackage

// TDXDay 技能端点 tdx_daily_package：某交易日（YYYY-MM-DD）沪深京 A 股与两市指数的日线行。
// 收盘日读本地缓存，没有就在线取一次并缓存（只存需要的行，约 150KB / 天）；离线模式未命中返回 resolve.ErrNotCached。
func TDXDay(ctx context.Context, day string, settled bool) ([]market.TDXDailyRow, error) {
	return ReadTDXDay(ctx, TDXCache(ctx), day, settled)
}

func acquireTDXDay(key tdxDayKey) *tdxDayMemo {
	tdxDaysMu.Lock()
	memo := tdxDays[key]
	if memo == nil {
		memo = tdxDayReads[key]
	}
	if memo == nil {
		memo = &tdxDayMemo{Store: key.store}
	}
	tdxDayReads[key] = memo
	memo.readers++
	if memo.element != nil {
		tdxDayLRU.MoveToFront(memo.element)
	}
	tdxDaysMu.Unlock()
	memo.mu.Lock()
	return memo
}

func releaseTDXDay(key tdxDayKey, memo *tdxDayMemo) {
	defer memo.mu.Unlock()
	tdxDaysMu.Lock()
	defer tdxDaysMu.Unlock()
	if tdxDayReads[key] != memo {
		return // Configure cleared this entry while the read was active.
	}
	memo.readers--
	if memo.readers == 0 {
		delete(tdxDayReads, key)
	}
	if !memo.decoded {
		if memo.element != nil {
			tdxDayLRU.Remove(memo.element)
			memo.element = nil
		}
		delete(tdxDays, key)
		return
	}
	if memo.element == nil {
		memo.element = tdxDayLRU.PushFront(key)
		tdxDays[key] = memo
	} else {
		tdxDayLRU.MoveToFront(memo.element)
	}
	for tdxDayLRU.Len() > maxTDXDayMemos {
		oldest := tdxDayLRU.Back()
		oldKey := tdxDayLRU.Remove(oldest).(tdxDayKey)
		tdxDays[oldKey].element = nil
		delete(tdxDays, oldKey)
	}
}

// ReadTDXDay reads the same daily package using the caller's resolve.RawCache.
func ReadTDXDay(ctx context.Context, cache resolve.RawCache, day string, settled bool) ([]market.TDXDailyRow, error) {
	var memo *tdxDayMemo
	_, requestScoped := cache.Store.(*tdxRequestStore)
	if settled && !requestScoped && cache.Store != nil && reflect.ValueOf(cache.Store).Comparable() {
		key := tdxDayKey{store: cache.Store, day: day}
		memo = acquireTDXDay(key)
		defer releaseTDXDay(key, memo)
		if resolve.ForceRefresh(ctx) {
			// Serialize refresh against readers and discard the previous day.
			memo.record, memo.rows, memo.decoded = resolve.Record{}, nil, false
			memo = nil
		} else {
			cache.Store = memo
		}
	}
	body, err := cache.Get(ctx, "tdx.day", day, "rows", settled, func(ctx context.Context) ([]byte, error) {
		if err := ctx.Err(); err != nil {
			return nil, err // 已作废的后台补数不再发起在线取数
		}
		rows, err := TDXFetch(ctx, day)
		if err != nil {
			return nil, err
		}
		keep := make([]market.TDXDailyRow, 0, len(rows))
		for _, row := range rows {
			_, kind, ok := contract.ClassifyCode(row.Market + row.Code)
			if (ok && kind == contract.KindStock) || tdxIndex[row.Market+row.Code] {
				keep = append(keep, row)
			}
		}
		return json.Marshal(keep)
	}, nil)
	if err != nil {
		return nil, err
	}
	if memo != nil && memo.decoded {
		return slices.Clone(memo.rows), nil
	}
	var rows []market.TDXDailyRow
	if err := json.Unmarshal(body, &rows); err != nil {
		if memo != nil {
			memo.record = resolve.Record{}
		}
		return rows, err
	}
	if memo != nil && memo.record.Finalized {
		memo.record.Payload = nil
		memo.rows, memo.decoded = rows, true
		return slices.Clone(rows), nil
	}
	return rows, nil
}

// TDXStoredDates 按降序列出本地定稿库中已有的通达信盘后日线交易日（<= maxDate，最多 limit 天），零网络调用。
func TDXStoredDates(ctx context.Context, maxDate string, limit int) ([]string, error) {
	return TDXCache(ctx).ListStoredDates(ctx, "tdx.day", "rows", maxDate, limit)
}

var tdxIndex = map[string]bool{"sh000001": true, "sz399106": true}

// TDXIndexDay 同一天盘后包里顶栏五个指数的行（全市场行情的过去日子用）。与 TDXDay 分开存，不影响已存的个股行。
func TDXIndexDay(ctx context.Context, day string) ([]market.TDXDailyRow, error) {
	return ReadTDXIndexDay(ctx, Cache(), day)
}

func ReadTDXIndexDay(ctx context.Context, cache resolve.RawCache, day string) ([]market.TDXDailyRow, error) {
	want := map[string]bool{}
	for _, code := range append(market.TrendIndexCodes(), "sz399106", "sh000016", "sh000300", "sh000905", "sh000852") {
		want[code] = true
	}
	body, err := cache.Get(ctx, "tdx.day", day, "indices", true, func(ctx context.Context) ([]byte, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		rows, err := TDXFetch(ctx, day)
		if err != nil {
			return nil, err
		}
		keep := make([]market.TDXDailyRow, 0, len(want))
		for _, row := range rows {
			if want[row.Market+row.Code] {
				keep = append(keep, row)
			}
		}
		return json.Marshal(keep)
	}, nil)
	if err != nil {
		return nil, err
	}
	var rows []market.TDXDailyRow
	return rows, json.Unmarshal(body, &rows)
}

// ArchivedTDXDates reports finalized package dates by partition, without loading payloads.
func ArchivedTDXDates(ctx context.Context, cache resolve.RawCache, indices bool) ([]string, error) {
	key := "rows"
	if indices {
		key = "indices"
	}
	return cache.ListStoredDates(ctx, "tdx.day", key, "", 0)
}

// BackfillTDXDays 把缺失的已收盘交易日盘后包加入后台低频补数队列（绝不阻塞请求路径，也不在调用方查在线日历）。
func BackfillTDXDays(dates []string) {
	if !Writable() || len(dates) == 0 {
		return
	}
	mu.Lock()
	if tdxBackfiller == nil {
		tdxBackfiller = resolve.NewBackfiller(tdxBackfillPace, func(ctx context.Context, key resolve.Key) {
			if st, _ := resolve.SystemClock().SettlementOf(key.Date, market.TDXDailyFinalizeAfter); st != resolve.Settled {
				return
			}
			reqCtx, cancel := context.WithTimeout(ctx, tdxBackfillTimeout)
			defer cancel()
			_, _ = TDXDay(reqCtx, key.Date, true)
		})
	}
	bf := tdxBackfiller
	mu.Unlock()

	keys := make([]resolve.Key, 0, len(dates))
	for _, d := range dates {
		if d < tdxPackageMinDate {
			continue
		}
		keys = append(keys, resolve.Key{Dataset: "raw.tdx.day", Date: d})
	}
	bf.Enqueue(keys...)
}

// ScheduleTDXWindowBackfill 当本地交易日历未缓存时，在后台异步预热日历并把缺口盘后包送入补数队列。
func ScheduleTDXWindowBackfill(endDate string, wantDays int) {
	if !Writable() || wantDays <= 0 {
		return
	}
	key := endDate
	tdxWindowWarmMu.Lock()
	if tdxWindowWarming[key] {
		tdxWindowWarmMu.Unlock()
		return
	}
	tdxWindowWarming[key] = true
	tdxWindowWarmMu.Unlock()
	gen := resolve.BackfillGeneration()

	go func() {
		defer func() {
			tdxWindowWarmMu.Lock()
			delete(tdxWindowWarming, key)
			tdxWindowWarmMu.Unlock()
		}()
		clk := resolve.SystemClock()
		target := endDate
		if target == "" {
			if latest, err := clk.LatestDay(); err == nil {
				target = latest
			} else {
				return
			}
		}
		days, err := clk.TradingDaysBack(target, wantDays)
		if err != nil && len(days) == 0 {
			return
		}
		if resolve.BackfillGeneration() != gen {
			return
		}
		BackfillTDXDays(days)
	}()
}

const tdxShareCapitalSource = "tdx.gbbq"

// KeepTDXShareCapitalArchive saves the verified archive under its official publication date.
func KeepTDXShareCapitalArchive(ctx context.Context, through string, body []byte) error {
	return Cache().Keep(ctx, tdxShareCapitalSource, through, "archive", body)
}

// TDXShareCapitalArchiveDate lists the latest publication without loading the file.
func TDXShareCapitalArchiveDate(ctx context.Context, cache resolve.RawCache) (string, error) {
	dates, err := cache.ListStoredDates(ctx, tdxShareCapitalSource, "archive", "", 1)
	if err != nil {
		return "", err
	}
	if len(dates) == 0 {
		return "", resolve.ErrNotCached
	}
	return dates[0], nil
}

// ReadTDXShareCapitalArchive reads the verified file at the given publication date.
func ReadTDXShareCapitalArchive(ctx context.Context, cache resolve.RawCache, date string) ([]byte, string, error) {
	ctx, fetched := resolve.WithFetchRecord(resolve.WithOffline(ctx))
	body, _, err := cache.GetVerified(ctx, tdxShareCapitalSource, date, "archive", true, nil)
	return body, fetched.Latest(), err
}

// Use 换用指定的库并返回还原函数（测试用）。
func Use(store resolve.Store) func() {
	mu.Lock()
	old := cache
	switchCacheLocked(&resolve.RawCache{Store: store})
	mu.Unlock()
	return func() {
		mu.Lock()
		switchCacheLocked(old)
		mu.Unlock()
	}
}

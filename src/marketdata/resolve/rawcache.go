package resolve

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"io"
	"sync"
	"time"
)

// ErrNotCached 离线读取（WithOffline）时本地没有这份原始返回。
var ErrNotCached = errors.New("本地没有这份在线返回，需要在线获取")

type offlineKey struct{}
type forceRefreshKey struct{}
type bypassMemoKey struct{}

// WithOffline 标记只读本地：RawCache 未命中时返回 ErrNotCached，不发网络请求（历史读取用）。
func WithOffline(ctx context.Context) context.Context {
	return context.WithValue(ctx, offlineKey{}, true)
}

// Offline 是否处在只读本地模式。
func Offline(ctx context.Context) bool { v, _ := ctx.Value(offlineKey{}).(bool); return v }

// WithBypassMemo 标记跳过易变的内存 memo / partialMemo（供手动刷新或显式重试穿透），
// 同时保留已定稿的 LayerFrozen 历史归档与 F3 熔断限流。离线约束始终优先。
func WithBypassMemo(ctx context.Context) context.Context {
	return context.WithValue(ctx, bypassMemoKey{}, true)
}

// BypassMemo 是否处在跳过易变内存缓存模式。
func BypassMemo(ctx context.Context) bool {
	if Offline(ctx) {
		return false
	}
	v, _ := ctx.Value(bypassMemoKey{}).(bool)
	return v
}

// WithForceRefresh 标记强制跳过内存与已定稿存档直连上游重取（调用方发现缺字段要求补算时用）。
func WithForceRefresh(ctx context.Context) context.Context {
	return context.WithValue(ctx, forceRefreshKey{}, true)
}

// ForceRefresh 是否处在强制重取模式。离线约束（WithOffline）始终优先于强刷。
func ForceRefresh(ctx context.Context) bool {
	if Offline(ctx) {
		return false
	}
	v, _ := ctx.Value(forceRefreshKey{}).(bool)
	return v
}

func withoutForceRefresh(ctx context.Context) context.Context {
	return context.WithValue(ctx, forceRefreshKey{}, false)
}

// RawCache 在线源原始返回的本地缓存（像日线：存事实，指标现算）。只缓存收盘日、且 ok 判定为成功的返回；
// 写一次之后只读，不覆盖、不分版本。Store 为 nil 时不缓存（照样在线取）。
type RawCache struct {
	Store Store
	Now   func() time.Time // 记录取到的时刻；nil 用系统时间
}

// FetchRecord 一次计算用到的原始返回是什么时候从在线源取到的（结果的 fetched_at 用它，而不是现算的时刻）。
type FetchRecord struct {
	mu     sync.Mutex
	latest string
}

type fetchRecordKey struct{}

// WithFetchRecord 在 ctx 上挂一个记录器：RawCache 每读到 / 取到一份原始返回都记下它的取到时刻。
func WithFetchRecord(ctx context.Context) (context.Context, *FetchRecord) {
	rec := &FetchRecord{}
	return context.WithValue(ctx, fetchRecordKey{}, rec), rec
}

// Latest 用到的原始返回里最晚的取到时刻（这份结果最早在那时可知）；没有记录返回空串。
func (r *FetchRecord) Latest() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.latest
}

func noteFetched(ctx context.Context, at string) {
	if rec, ok := ctx.Value(fetchRecordKey{}).(*FetchRecord); ok && at != "" {
		rec.mu.Lock()
		if at > rec.latest {
			rec.latest = at
		}
		rec.mu.Unlock()
	}
}

// Get 取某个来源在某个交易日（YYYY-MM-DD）的一份原始返回；key 区分同一天的不同请求（如 URL）。
// settled = 这一天已收盘、返回不会再变，才读写缓存；ok 判断返回是不是一份可以缓存的成功结果。
func (c RawCache) Get(ctx context.Context, source, day, key string, settled bool,
	fetch func(context.Context) ([]byte, error), ok func([]byte) bool) ([]byte, error) {
	k := Key{Dataset: "raw." + source, Date: day, Params: digest(key)}
	if settled && !ForceRefresh(ctx) && c.Store != nil {
		if rec, hit, err := c.Store.Get(ctx, k); err == nil && hit && rec.Finalized {
			noteFetched(ctx, rec.FetchedAt)
			RecordInput(ctx, k, InputFinalized)
			return rec.Payload, nil
		}
	}
	if Offline(ctx) {
		RecordInput(ctx, k, InputMissing)
		return nil, ErrNotCached
	}
	body, err := fetch(ctx)
	if err != nil {
		RecordInput(ctx, k, InputMissing)
		return nil, err
	}
	RecordInput(ctx, k, InputOnline)
	now := time.Now
	if c.Now != nil {
		now = c.Now
	}
	at := now().In(market.TradingLocation).Format(contract.AsOfDateTimeLayout)
	noteFetched(ctx, at)
	if settled && c.Store != nil && (ok == nil || ok(body)) {
		if packed, err := pack(body); err == nil {
			_ = c.Store.Put(ctx, Record{Key: k, Payload: packed, Status: "ok", Provider: source, FetchedAt: at, Finalized: true})
		}
	}
	return body, nil
}

// GetVerified 读取经 Keep 写入（Basis==RawVerified）的已核对原始返回；缓存未命中时走在线 fetch 但不落盘，
// 由调用方整轮核对完整后再显式逐份 Keep。用于分页/多文件数据集隔离旧的未核对原包与防止坏页被缓存固定。
func (c RawCache) GetVerified(ctx context.Context, source, day, key string, settled bool,
	fetch func(context.Context) ([]byte, error)) (body []byte, fromCache bool, err error) {
	k := Key{Dataset: "raw." + source, Date: day, Params: digest(key)}
	if settled && !ForceRefresh(ctx) && c.Store != nil {
		if rec, hit, getErr := c.Store.Get(ctx, k); getErr == nil && hit && rec.Finalized && rec.Basis == RawVerified {
			noteFetched(ctx, rec.FetchedAt)
			RecordInput(ctx, k, InputFinalized)
			return rec.Payload, true, nil
		}
	}
	if Offline(ctx) {
		RecordInput(ctx, k, InputMissing)
		return nil, false, ErrNotCached
	}
	body, err = fetch(ctx)
	if err != nil {
		RecordInput(ctx, k, InputMissing)
		return nil, false, err
	}
	RecordInput(ctx, k, InputOnline)
	now := time.Now
	if c.Now != nil {
		now = c.Now
	}
	at := now().In(market.TradingLocation).Format(contract.AsOfDateTimeLayout)
	noteFetched(ctx, at)
	return body, false, nil
}

// RawVerified 经 Keep 写入的原始返回的 Basis：整轮结果核对完整后才留下。Store 不改写同一 Basis 的完整记录，
// 所以它替换得了没核对过的旧记录（Basis 为空），核对过的不会再被改写。
const RawVerified = "整轮结果核对完整后留下的原始返回"

// Keep 把一份已核对过的在线返回写进本地，替换同一个键没核对过的旧记录。给「整轮结果完整才留原始返回」的数据集用：
// 取的时候先不存（Get 的 ok 返回 false），结果核对完整后再逐份 Keep；本地那份是坏的时也由此换掉。
func (c RawCache) Keep(ctx context.Context, source, day, key string, body []byte) error {
	if c.Store == nil {
		return ErrNoStore
	}
	packed, err := pack(body)
	if err != nil {
		return err
	}
	now := time.Now
	if c.Now != nil {
		now = c.Now
	}
	at := now().In(market.TradingLocation).Format(contract.AsOfDateTimeLayout)
	return c.Store.Put(withoutForceRefresh(ctx), Record{Key: Key{Dataset: "raw." + source, Date: day, Params: digest(key)}, Payload: packed,
		Status: "ok", Provider: source, Basis: RawVerified, FetchedAt: at, Finalized: true})
}

// CountStoredDates 只查 date/finalized，绝不加载或解压 payload。
func (c RawCache) CountStoredDates(ctx context.Context, source, key string, dates []string) int {
	if c.Store == nil || len(dates) == 0 {
		return 0
	}
	counter, ok := c.Store.(StoredDateCounter)
	if !ok {
		return 0
	}
	n, err := counter.CountFinalizedDates(ctx, "raw."+source, "", digest(key), dates)
	if err != nil {
		return 0
	}
	return n
}

// ListStoredDates 按降序列出某原始来源在本地定稿库中已有的交易日（<= maxDate，最多 limit 天）。
func (c RawCache) ListStoredDates(ctx context.Context, source, key, maxDate string, limit int) ([]string, error) {
	if c.Store == nil {
		return nil, nil
	}
	lister, ok := c.Store.(StoredDateLister)
	if !ok {
		return nil, nil
	}
	return lister.ListDates(ctx, "raw."+source, "", digest(key), maxDate, limit)
}

// PruneBefore 删掉某原始来源早于 before（YYYY-MM-DD）的全部原始返回，返回删除条数。由它算出、存在别的数据集里的结果不受影响；
// 之后要重算这些日子，只能重新在线取。Store 不支持删除或只读时返回 ErrNoStore。
func (c RawCache) PruneBefore(ctx context.Context, source, before string) (int64, error) {
	pruner, ok := c.Store.(StoredDatePruner)
	if !ok || !Writable(c.Store) {
		return 0, ErrNoStore
	}
	return pruner.PruneBefore(ctx, "raw."+source, before)
}

// Getter 把一个 HTTP JSON 取数函数包成按 URL 缓存的版本（同一交易日、同一来源）。
func (c RawCache) Getter(source, day string, settled bool, get func(context.Context, string, string) ([]byte, error),
	ok func([]byte) bool) func(context.Context, string, string) ([]byte, error) {
	return func(ctx context.Context, url, referer string) ([]byte, error) {
		return c.Get(ctx, source, day, url, settled, func(ctx context.Context) ([]byte, error) { return get(ctx, url, referer) }, ok)
	}
}

func digest(key string) string {
	sum := sha1.Sum([]byte(key))
	return hex.EncodeToString(sum[:])
}

func pack(body []byte) ([]byte, error) {
	return body, nil
}

func unpack(payload []byte) ([]byte, error) {
	compressed := payload
	if !bytes.HasPrefix(compressed, []byte{0x1f, 0x8b}) {
		decoded, err := base64.StdEncoding.DecodeString(string(payload))
		if err != nil || !bytes.HasPrefix(decoded, []byte{0x1f, 0x8b}) {
			return payload, nil
		}
		compressed = decoded
	}
	r, err := gzip.NewReader(bytes.NewReader(compressed))
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return io.ReadAll(r)
}

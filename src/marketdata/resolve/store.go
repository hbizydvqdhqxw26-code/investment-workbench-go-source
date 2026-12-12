package resolve

import (
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Record 是 Store 里的一条数据：在线源的原始事实。Finalized = 收盘日取全了，之后不再变、不会被覆盖。
type Record struct {
	Key           Key
	Payload       []byte
	Status        string
	Provider      string
	Basis         string
	AsOf          string
	FetchedAt     string
	Finalized     bool
	IntradayDraft bool // 盘中草稿。已收盘的部分结果也可能未定稿，仍可用于历史读取。
	Issues        []contract.Issue
}

func (r Record) isIntradayDraft() bool { return r.IntradayDraft && !r.Finalized }

// Store 缓存当日草稿和收盘结果；Payload 对调用方始终是未加存储编码的原始字节。
// 历史压缩格式由持久 Store 解码；调用方不得根据原始响应的内容再解压。
type Store interface {
	// Get 精确读取一个 Key 的收盘结果（含 partial）。
	Get(ctx context.Context, key Key) (Record, bool, error)
	// GetDraft 只读指定 Key 的盘中草稿，供同日降级使用。
	GetDraft(ctx context.Context, key Key) (Record, bool, error)
	// Put 规则：盘中草稿只覆盖草稿。定稿只允许新版公式或显式强刷得到的定稿覆盖。
	// 原始返回不带公式版本，存下就不变。
	Put(ctx context.Context, rec Record) error
	// Many 批量读收盘结果（含 partial），按日期索引。
	Many(ctx context.Context, dataset, subject, params string, dates []string) (map[string]Record, error)
	// LatestFinalized 只读同口径、不晚于 key.Date 的最近一条完整且非空的定稿。
	LatestFinalized(ctx context.Context, key Key, basis string) (Record, bool, error)
}

// ErrNoStore 存储不可用（未打开数据库等），解析器按未命中处理。
var ErrNoStore = errors.New("store unavailable")

// StoredDatePruner 可选能力：删掉某数据集早于 before 的全部记录（只给体量大、只留最近几天的原始返回用）。
// 只读库不实现。删除后 SQLite 文件不变小，空出的页由后续写入复用。
type StoredDatePruner interface {
	PruneBefore(ctx context.Context, dataset, before string) (int64, error)
}

// StoredDateLister 可选能力：列出有本地收盘结果的交易日（降序，<= maxDate）。
type StoredDateLister interface {
	ListDates(ctx context.Context, dataset, subject, params, maxDate string, limit int) ([]string, error)
}

// StoredDateCounter counts finalized dates without fetching or decoding payloads.
type StoredDateCounter interface {
	CountFinalizedDates(context.Context, string, string, string, []string) (int, error)
}

type FinalizedCoverage struct {
	Dataset string `json:"dataset"`
	Days    int    `json:"days"`
	First   string `json:"first"`
	Last    string `json:"last"`
}

// Coverage counts distinct finalized dates across all parameters of each dataset.
func (s *GormStore) Coverage(ctx context.Context) ([]FinalizedCoverage, error) {
	out := []FinalizedCoverage{}
	dao, err := s.db()
	if err != nil {
		return out, err
	}
	dao = dao.WithContext(ctx)
	if !dao.Migrator().HasTable(&storeRow{}) {
		return out, nil
	}
	err = dao.Model(&storeRow{}).
		Select("dataset, COUNT(DISTINCT date) AS days, MIN(date) AS first, MAX(date) AS last").
		Where("finalized = ? AND date <> ''", true).Group("dataset").Order("dataset").Scan(&out).Error
	return out, err
}

// readOnlyStore 只读包装：读照常，写一律 ErrNoStore。解析器据此不排后台核验 / 修复（写不回去）。
type readOnlyStore struct{ Store }

// ReadOnly 把任意 Store 包成只读（测试与跨进程读用）。
func ReadOnly(s Store) Store { return readOnlyStore{s} }

func (readOnlyStore) Put(context.Context, Record) error { return ErrNoStore }
func (readOnlyStore) ReadOnly() bool                    { return true }
func (r readOnlyStore) ListDates(ctx context.Context, dataset, subject, params, maxDate string, limit int) ([]string, error) {
	if lister, ok := r.Store.(StoredDateLister); ok {
		return lister.ListDates(ctx, dataset, subject, params, maxDate, limit)
	}
	return nil, nil
}

func (r readOnlyStore) CountFinalizedDates(ctx context.Context, dataset, subject, params string, dates []string) (int, error) {
	if counter, ok := r.Store.(StoredDateCounter); ok {
		return counter.CountFinalizedDates(ctx, dataset, subject, params, dates)
	}
	return 0, ErrNoStore
}

// Writable 这个 Store 能不能写（只读打开的库不能）：不能写时不排后台补数——取到了也存不下。
func Writable(s Store) bool {
	if s == nil {
		return false
	}
	ro, ok := s.(interface{ ReadOnly() bool })
	return !ok || !ro.ReadOnly()
}

// MemStore 内存实现（测试与无数据库环境）。
type MemStore struct {
	mu   sync.Mutex
	recs map[string]Record
}

func NewMemStore() *MemStore {
	return &MemStore{recs: map[string]Record{}}
}

func (m *MemStore) Get(_ context.Context, key Key) (Record, bool, error) {
	return m.get(key, false)
}

func (m *MemStore) GetDraft(_ context.Context, key Key) (Record, bool, error) {
	return m.get(key, true)
}

func (m *MemStore) get(key Key, draft bool) (Record, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.recs[key.String()]
	if !ok || rec.isIntradayDraft() != draft {
		return Record{}, false, nil
	}
	return rec, true, nil
}

func (m *MemStore) Put(ctx context.Context, rec Record) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	id := rec.Key.String()
	if old, ok := m.recs[id]; ok {
		if rec.isIntradayDraft() && !old.isIntradayDraft() {
			return nil // 迟到的异步草稿不得覆盖已收盘的结果。
		}
		if old.Finalized && (!rec.Finalized || (old.Basis == rec.Basis && !ForceRefresh(ctx))) {
			return nil
		}
	}
	m.recs[id] = rec
	return nil
}

func (m *MemStore) Many(ctx context.Context, dataset, subject, params string, dates []string) (map[string]Record, error) {
	out := make(map[string]Record, len(dates))
	for _, d := range dates {
		if rec, ok, _ := m.Get(ctx, Key{Dataset: dataset, Subject: subject, Date: d, Params: params}); ok {
			out[d] = rec
		}
	}
	return out, nil
}

func (m *MemStore) LatestFinalized(_ context.Context, key Key, basis string) (Record, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var latest Record
	for _, rec := range m.recs {
		if rec.Key.Dataset == key.Dataset && rec.Key.Subject == key.Subject && rec.Key.Params == key.Params &&
			rec.Key.Date <= key.Date && rec.Key.Date > latest.Key.Date && rec.Basis == basis &&
			rec.Finalized && rec.Status == contract.StatusOK {
			latest = rec
		}
	}
	return latest, latest.Key.Date != "", nil
}

func (m *MemStore) ListDates(_ context.Context, dataset, subject, params, maxDate string, limit int) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	dates := make([]string, 0)
	for _, rec := range m.recs {
		if rec.Key.Dataset != dataset || rec.Key.Subject != subject || rec.Key.Params != params || rec.isIntradayDraft() {
			continue
		}
		if maxDate != "" && rec.Key.Date > maxDate {
			continue
		}
		if rec.Key.Date != "" {
			dates = append(dates, rec.Key.Date)
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(dates)))
	if limit > 0 && len(dates) > limit {
		dates = dates[:limit]
	}
	return dates, nil
}

func (m *MemStore) PruneBefore(_ context.Context, dataset, before string) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var n int64
	for id, rec := range m.recs {
		if rec.Key.Dataset == dataset && rec.Key.Date < before {
			delete(m.recs, id)
			n++
		}
	}
	return n, nil
}

func (m *MemStore) CountFinalizedDates(_ context.Context, dataset, subject, params string, dates []string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, date := range dates {
		if rec, ok := m.recs[(Key{Dataset: dataset, Subject: subject, Params: params, Date: date}).String()]; ok && rec.Finalized {
			n++
		}
	}
	return n, nil
}

// storeRow 是 GormStore 的表结构：所有数据集共用一张表，按 (dataset, subject, date, params) 定位。
type storeRow struct {
	Dataset string `gorm:"primaryKey;size:64"`
	Subject string `gorm:"primaryKey;size:32"`
	Date    string `gorm:"primaryKey;size:10"`
	Params  string `gorm:"primaryKey;size:128"`
	// Keep the historical column affinity to avoid rebuilding the entire table on
	// startup. SQLite binds []byte as native BLOB even in a TEXT-affinity column.
	Payload       []byte `gorm:"type:text"`
	Status        string `gorm:"size:16"`
	Provider      string `gorm:"size:96"`
	Basis         string `gorm:"size:256"`
	AsOf          string `gorm:"size:32"`
	FetchedAt     string `gorm:"size:32"`
	Finalized     bool   `gorm:"index"`
	IntradayDraft bool   `gorm:"not null;default:false"`
	IssuesJSON    string `gorm:"type:text"`
	UpdatedAt     time.Time
}

func (storeRow) TableName() string { return "resolve_records" }

// GormStore 落在应用自己的 SQLite（stock.db）里。dao 取数时现取，启动顺序无关。
type GormStore struct {
	dao           func() *gorm.DB
	readOnly      bool
	mu            sync.Mutex
	migrated      map[*gorm.DB]bool
	historySchema map[*gorm.DB]historyColumns
}

type historyColumns struct {
	version int
	draft   bool
}

func NewGormStore(dao func() *gorm.DB) *GormStore {
	return &GormStore{dao: dao, migrated: map[*gorm.DB]bool{}}
}

// NewInitializedGormStore migrates the resolve table with the product metadata in one transaction.
func NewInitializedGormStore(dao *gorm.DB, metadata func(*gorm.DB) error) (*GormStore, error) {
	if err := dao.Transaction(func(tx *gorm.DB) error {
		if err := metadata(tx); err != nil {
			return err
		}
		return tx.AutoMigrate(&storeRow{})
	}); err != nil {
		return nil, err
	}
	store := NewGormStore(func() *gorm.DB { return dao })
	store.migrated[dao] = true
	return store, nil
}

// NewReadOnlyGormStore 只读打开别的进程的缓存库（如 guanlan-data / MCP 读桌面端 stock.db）：
// 不建表、不写入；表不存在按未命中处理。未命中时解析器照常在线取，只是不回写。
func NewReadOnlyGormStore(dao func() *gorm.DB) *GormStore {
	return &GormStore{dao: dao, readOnly: true, migrated: map[*gorm.DB]bool{}}
}

// ReadOnly 是否只读打开。
func (s *GormStore) ReadOnly() bool { return s.readOnly }

func (s *GormStore) db() (*gorm.DB, error) {
	dao := s.dao()
	if dao == nil {
		return nil, ErrNoStore
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.readOnly {
		if !s.migrated[dao] && !dao.Migrator().HasTable(&storeRow{}) {
			return nil, ErrNoStore
		}
		s.migrated[dao] = true
		return dao, nil
	}
	if !s.migrated[dao] {
		if err := dao.AutoMigrate(&storeRow{}); err != nil {
			return nil, err
		}
		s.migrated[dao] = true
	}
	return dao, nil
}

func rowToRecord(row storeRow) (Record, error) {
	payload, err := decodeStoredPayload(row.Payload, strings.HasPrefix(row.Dataset, "raw."))
	if err != nil {
		return Record{}, fmt.Errorf("decode %s/%s/%s: %w", row.Dataset, row.Subject, row.Date, err)
	}
	rec := Record{
		Key:     Key{Dataset: row.Dataset, Subject: row.Subject, Date: row.Date, Params: row.Params},
		Payload: payload, Status: row.Status, Provider: row.Provider, Basis: row.Basis,
		AsOf: row.AsOf, FetchedAt: row.FetchedAt, Finalized: row.Finalized, IntradayDraft: row.IntradayDraft,
	}
	if row.IssuesJSON != "" {
		_ = json.Unmarshal([]byte(row.IssuesJSON), &rec.Issues)
	}
	return rec, nil
}

func compressPayload(payload []byte) ([]byte, error) {
	var buf bytes.Buffer
	w, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		return nil, err
	}
	if _, err := w.Write(payload); err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func decodeStoredPayload(payload []byte, legacyRaw bool) ([]byte, error) {
	if !legacyRaw && !bytes.HasPrefix(payload, []byte{0x1f, 0x8b}) {
		return payload, nil
	}
	return unpack(payload)
}

func (s *GormStore) Get(ctx context.Context, key Key) (Record, bool, error) {
	return s.get(ctx, key, false)
}

func (s *GormStore) GetDraft(ctx context.Context, key Key) (Record, bool, error) {
	return s.get(ctx, key, true)
}

func (s *GormStore) get(ctx context.Context, key Key, draft bool) (Record, bool, error) {
	dao, err := s.db()
	if err != nil {
		return Record{}, false, err
	}
	var row storeRow
	err = dao.WithContext(ctx).Where("dataset = ? AND subject = ? AND date = ? AND params = ?",
		key.Dataset, key.Subject, key.Date, key.Params).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Record{}, false, nil
	}
	if err != nil {
		return Record{}, false, err
	}
	if (row.IntradayDraft && !row.Finalized) != draft {
		return Record{}, false, nil
	}
	rec, err := rowToRecord(row)
	return rec, err == nil, err
}

func (s *GormStore) Put(ctx context.Context, rec Record) error {
	if s.readOnly {
		return ErrNoStore
	}
	dao, err := s.db()
	if err != nil {
		return err
	}
	issues, _ := json.Marshal(rec.Issues)
	payload, err := compressPayload(rec.Payload)
	if err != nil {
		return err
	}
	row := storeRow{
		Dataset: rec.Key.Dataset, Subject: rec.Key.Subject, Date: rec.Key.Date, Params: rec.Key.Params,
		Payload: payload, Status: rec.Status, Provider: rec.Provider, Basis: rec.Basis,
		AsOf: rec.AsOf, FetchedAt: rec.FetchedAt, Finalized: rec.Finalized, IntradayDraft: rec.isIntradayDraft(), IssuesJSON: string(issues),
		UpdatedAt: time.Now(),
	}
	// Compare and update under SQLite's write lock, in the same statement.
	// Reading first would require upgrading a read transaction while other datasets write.
	overwrite := clause.Expr{
		SQL: `(NOT COALESCE(resolve_records.finalized, 0) AND (NOT excluded.intraday_draft OR resolve_records.intraday_draft))
			OR (? AND (COALESCE(resolve_records.basis, '') <> ? OR ?))`,
		Vars: []any{row.Finalized, row.Basis, ForceRefresh(ctx)},
	}
	write := dao.WithContext(ctx).Clauses(clause.OnConflict{
		UpdateAll: true,
		Where:     clause.Where{Exprs: []clause.Expression{overwrite}},
	}).Create(&row)
	if write.Error == nil && write.RowsAffected > 0 {
		recordWrite(ctx, rec.Key)
	}
	return write.Error
}

func (s *GormStore) Many(ctx context.Context, dataset, subject, params string, dates []string) (map[string]Record, error) {
	var rows []storeRow
	if err := s.readHistory(ctx, func(q *gorm.DB) error {
		return q.Where("dataset = ? AND subject = ? AND params = ? AND date IN ?", dataset, subject, params, dates).Find(&rows).Error
	}); err != nil {
		return nil, err
	}
	out := make(map[string]Record, len(rows))
	for _, row := range rows {
		rec, err := rowToRecord(row)
		if err != nil {
			return nil, err
		}
		out[row.Date] = rec
	}
	return out, nil
}

func (s *GormStore) LatestFinalized(ctx context.Context, key Key, basis string) (Record, bool, error) {
	dao, err := s.db()
	if err != nil {
		return Record{}, false, err
	}
	var row storeRow
	res := dao.WithContext(ctx).Where("dataset = ? AND subject = ? AND params = ? AND date <= ? AND basis = ? AND finalized = ? AND status = ?",
		key.Dataset, key.Subject, key.Params, key.Date, basis, true, contract.StatusOK).Order("date DESC").Limit(1).Find(&row)
	if res.Error != nil || res.RowsAffected == 0 {
		return Record{}, false, res.Error
	}
	rec, err := rowToRecord(row)
	return rec, err == nil, err
}

func (s *GormStore) CountFinalizedDates(ctx context.Context, dataset, subject, params string, dates []string) (int, error) {
	dao, err := s.db()
	if err != nil {
		return 0, err
	}
	var found []string
	err = dao.WithContext(ctx).Model(&storeRow{}).Where("dataset = ? AND subject = ? AND params = ? AND finalized = ? AND date IN ?", dataset, subject, params, true, dates).Pluck("date", &found).Error
	if err != nil {
		return 0, err
	}
	set := make(map[string]bool, len(found))
	for _, d := range found {
		set[d] = true
	}
	n := 0
	for _, d := range dates {
		if set[d] {
			n++
		}
	}
	return n, nil
}

func (s *GormStore) PruneBefore(ctx context.Context, dataset, before string) (int64, error) {
	if s.readOnly {
		return 0, ErrNoStore
	}
	dao, err := s.db()
	if err != nil {
		return 0, err
	}
	res := dao.WithContext(ctx).Where("dataset = ? AND date < ?", dataset, before).Delete(&storeRow{})
	return res.RowsAffected, res.Error
}

func (s *GormStore) ListDates(ctx context.Context, dataset, subject, params, maxDate string, limit int) ([]string, error) {
	var dates []string
	if err := s.readHistory(ctx, func(q *gorm.DB) error {
		q = q.Where("dataset = ? AND subject = ? AND params = ?", dataset, subject, params)
		if maxDate != "" {
			q = q.Where("date <= ?", maxDate)
		}
		q = q.Order("date DESC")
		if limit > 0 {
			q = q.Limit(limit)
		}
		return q.Pluck("date", &dates).Error
	}); err != nil {
		return nil, err
	}
	return dates, nil
}

func (s *GormStore) readHistory(ctx context.Context, read func(*gorm.DB) error) error {
	dao, err := s.db()
	if err != nil {
		return err
	}
	q := dao.WithContext(ctx)
	withDraftFilter := func(db *gorm.DB) error {
		return read(db.Model(&storeRow{}).Where("(finalized = ? OR intraday_draft = ?)", true, false))
	}
	if !s.readOnly {
		return withDraftFilter(q)
	}
	// Older databases contain only closing records. Check the schema and read in
	// one snapshot so a concurrent migration cannot expose a newly written draft.
	return q.Transaction(func(tx *gorm.DB) error {
		hasDraft, err := s.hasDraftColumn(tx, dao)
		if err != nil {
			return err
		}
		if !hasDraft {
			return read(tx.Model(&storeRow{}))
		}
		return withDraftFilter(tx)
	}, &sql.TxOptions{ReadOnly: true})
}

func (s *GormStore) hasDraftColumn(tx, dao *gorm.DB) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cached, ok := s.historySchema[dao]
	if ok && cached.draft {
		return true, nil
	}
	// A legacy read-only DB may be migrated by the desktop while this Store is
	// alive. Cache negative detection by schema_version in the same read snapshot.
	var version int
	if err := tx.Raw("PRAGMA schema_version").Scan(&version).Error; err != nil {
		return false, err
	}
	if ok && cached.version == version {
		return cached.draft, nil
	}
	var columns int
	if err := tx.Raw("SELECT count(*) FROM pragma_table_info('resolve_records') WHERE name = 'intraday_draft'").Scan(&columns).Error; err != nil {
		return false, err
	}
	if s.historySchema == nil {
		s.historySchema = make(map[*gorm.DB]historyColumns)
	}
	s.historySchema[dao] = historyColumns{version: version, draft: columns > 0}
	return columns > 0, nil
}

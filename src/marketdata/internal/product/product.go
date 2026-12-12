// Package product assembles the standalone data process.
package product

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/anomaly"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/breadth"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/concepts"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/constituents"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/events"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/exrights"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/financials"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/hotrank"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/index"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/kline"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/lhb"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/margin"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/minute"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/moneyflow"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/northbound"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/pools"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/quotes"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/universe"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/valuation"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market/egress"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlog "gorm.io/gorm/logger"
	modernc "modernc.org/sqlite"
)

const (
	DirName               = "guanlan-data"
	DatabaseName          = "market.db"
	SchemaVersion         = 1
	databaseBusyTimeout   = 12 * time.Second
	databaseRetryInterval = 25 * time.Millisecond
	notPersisted          = "本次结果未持久化：资料目录或行情库不可写"
)

type Options struct {
	DataDir   string
	ConfigDir string
	Writable  bool
	NoStore   bool
}

type Session struct {
	Options     Options
	DB          *gorm.DB
	Store       resolve.Store
	Warning     string
	Version     int
	ArchiveDB   *sql.DB
	ArchivePath string
	BoardsPath  string
	db          *sql.DB
	restore     func()
}

var active struct {
	sync.Mutex
	session *Session
	refs    int
}

func DefaultConfigDir() string {
	root, err := os.UserConfigDir()
	if err != nil || root == "" {
		return ""
	}
	return filepath.Join(root, DirName)
}

func DataDir(explicit string) (string, error) {
	if explicit != "" {
		return filepath.Abs(explicit)
	}
	if runtime.GOOS == "windows" {
		base, err := os.UserCacheDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(base, DirName), nil
	}
	if runtime.GOOS != "darwin" {
		if base := os.Getenv("XDG_DATA_HOME"); base != "" {
			return filepath.Abs(filepath.Join(base, DirName))
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	if runtime.GOOS == "darwin" {
		return filepath.Join(home, "Library", "Application Support", DirName), nil
	}
	return filepath.Join(home, ".local", "share", DirName), nil
}

func CheckedDataDir(explicit string) (string, error) {
	dir, err := DataDir(explicit)
	if err == nil {
		err = checkProductDir(dir)
	}
	if err != nil {
		return "", err
	}
	return dir, nil
}

func Configure(dir string) {
	if dir == "" {
		return
	}
	egress.Configure(filepath.Join(dir, "market-egress.json"))
	market.ConfigureProviderKeysFile(filepath.Join(dir, "market-api-keys.json"))
}

// Open binds one product profile for the lifetime of its session.
func Open(ctx context.Context, opts Options, productVersion string) (*Session, func() error, error) {
	var err error
	if !opts.NoStore {
		opts.DataDir, err = CheckedDataDir(opts.DataDir)
		if err != nil {
			return nil, nil, err
		}
	}
	if opts.ConfigDir == "" {
		opts.ConfigDir = DefaultConfigDir()
	}
	if opts.ConfigDir != "" {
		if opts.ConfigDir, err = filepath.Abs(opts.ConfigDir); err != nil {
			return nil, nil, err
		}
		if err := checkProductDir(opts.ConfigDir); err != nil {
			return nil, nil, errors.New("配置目录不能位于观澜桌面资料目录")
		}
	}
	active.Lock()
	defer active.Unlock()
	if s := active.session; s != nil {
		if s.Options != opts {
			return nil, nil, errors.New("guanlan-data 已打开，不能在同一进程打开不同配置")
		}
		active.refs++
		return s, release(s), nil
	}
	s := &Session{Options: opts}
	if !opts.NoStore {
		if err = s.openDatabase(ctx, productVersion); err != nil {
			return nil, nil, err
		}
		if err = s.openArchive(ctx); err != nil {
			if s.db != nil {
				s.db.Close()
			}
			return nil, nil, err
		}
	}
	clock := resolve.SystemClock()
	var egressPath, keysPath string
	if opts.ConfigDir != "" {
		egressPath = filepath.Join(opts.ConfigDir, "market-egress.json")
		keysPath = filepath.Join(opts.ConfigDir, "market-api-keys.json")
	}
	restore := []func(){
		egress.UseConfig(egressPath), market.UseProviderKeysFile(keysPath),
		sources.Use(s.Store), index.ConfigureStore(s.Store, resolve.Writable(s.Store)),
		kline.UseUnadjusted(kline.NewUnadjustedResolver(clock, s.Store)), exrights.Use(exrights.NewResolver(clock, s.Store)),
		market.UseTradingCalendarCache(s.loadCalendar, s.saveCalendar),
		anomaly.Use(nil), breadth.Use(nil), concepts.Use(nil), constituents.Use(nil),
		financials.Use(nil), hotrank.Use(nil), lhb.Use(nil), margin.Use(nil), minute.Use(nil),
		moneyflow.Use(nil), northbound.Use(nil), pools.Use(nil), quotes.Use(nil), universe.Use(nil), valuation.Use(nil),
		events.UseResolvers(events.NewForecastResolver(clock, nil, 0), events.NewUnlockResolver(clock, nil, 0),
			events.NewReduceResolver(clock, nil, 0), events.NewBuybackResolver(clock, nil, 0),
			events.NewPledgeResolver(clock, nil, 0), events.NewSurveyResolver(clock, nil, 0)),
	}
	s.restore = func() {
		for i := len(restore) - 1; i >= 0; i-- {
			restore[i]()
		}
	}
	active.session = s
	active.refs = 1
	return s, release(s), nil
}

const calendarDataset = "trading_calendar"

func (s *Session) loadCalendar(source string) [][]byte {
	lister, ok := s.Store.(resolve.StoredDateLister)
	if !ok {
		return nil
	}
	ctx := context.Background()
	limit := 0
	if source == "fuyao" {
		limit = 1
	}
	dates, err := lister.ListDates(ctx, calendarDataset, source, "", "", limit)
	if err != nil || len(dates) == 0 {
		return nil
	}
	rows, err := s.Store.Many(ctx, calendarDataset, source, "", dates)
	if err != nil {
		return nil
	}
	result := make([][]byte, 0, len(rows))
	for _, date := range dates {
		if row, ok := rows[date]; ok {
			result = append(result, row.Payload)
		}
	}
	return result
}

func (s *Session) saveCalendar(ctx context.Context, source, date string, data []byte) {
	if !resolve.Writable(s.Store) || resolve.Offline(ctx) {
		return
	}
	_ = s.Store.Put(resolve.WithForceRefresh(ctx), resolve.Record{
		Key:     resolve.Key{Dataset: calendarDataset, Subject: source, Date: date},
		Payload: data, Status: "ok", Provider: source, Finalized: true,
	})
}

func release(s *Session) func() error {
	return sync.OnceValue(func() error {
		active.Lock()
		defer active.Unlock()
		active.refs--
		if active.refs > 0 {
			return nil
		}
		s.restore()
		active.session = nil
		var marketErr, archiveErr error
		if s.db != nil {
			marketErr = s.db.Close()
		}
		if s.ArchiveDB != nil {
			archiveErr = s.ArchiveDB.Close()
		}
		return errors.Join(marketErr, archiveErr)
	})
}

func (s *Session) openArchive(ctx context.Context) error {
	boards := filepath.Join(s.Options.DataDir, BoardsName)
	if info, err := os.Stat(boards); err == nil && info.Mode().IsRegular() {
		s.BoardsPath = boards
	}
	path := filepath.Join(s.Options.DataDir, ArchiveName)
	if resolve.Writable(s.Store) {
		db, err := openWritableArchive(ctx, s.Options.DataDir)
		if err == nil {
			s.ArchiveDB, s.ArchivePath = db, path
			return nil
		}
		if !isReadOnlyError(err) {
			return err
		}
		s.Warning = notPersisted
	}
	if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
		s.ArchivePath = path
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, fs.ErrPermission) {
		return err
	}
	return nil
}

func checkProductDir(dir string) error {
	for _, systemDir := range []func() (string, error){os.UserConfigDir, os.UserCacheDir} {
		base, err := systemDir()
		if err != nil {
			continue
		}
		rel, err := filepath.Rel(filepath.Join(base, "Guanlan"), dir)
		if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return errors.New("--data-dir 不能指向观澜桌面资料目录")
		}
	}
	return nil
}

type metadata struct {
	ID             int `gorm:"primaryKey;autoIncrement:false"`
	SchemaVersion  int
	ProductVersion string
}

func (metadata) TableName() string { return "market_metadata" }

func (s *Session) openDatabase(ctx context.Context, productVersion string) error {
	path := filepath.Join(s.Options.DataDir, DatabaseName)
	existing, err := os.Stat(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, fs.ErrPermission) {
		return err
	}
	if existing != nil && existing.IsDir() {
		return errors.New("market.db 是目录")
	}
	if existing != nil {
		if err = retryDatabaseBusy(ctx, func(ctx context.Context) error { return s.openReadOnly(ctx, path) }); err != nil {
			return err
		}
		if !s.Options.Writable {
			return nil
		}
		if s.Version > SchemaVersion {
			s.Warning = newerSchemaWarning(s.Version)
			return nil
		}
		_ = s.db.Close()
		s.DB, s.db, s.Store = nil, nil, nil
	} else if !s.Options.Writable {
		return nil
	}
	err = os.MkdirAll(s.Options.DataDir, 0o700)
	if err == nil {
		err = retryDatabaseBusy(ctx, func(ctx context.Context) error { return s.openWritable(ctx, path, productVersion) })
	}
	if err == nil {
		return nil
	}
	var newer newerSchemaError
	if errors.As(err, &newer) {
		// 打开前另一个进程刚把库升级：同样只读降级。
		s.Warning = newerSchemaWarning(int(newer))
		return s.openReadOnly(ctx, path)
	}
	if !isReadOnlyError(err) {
		return err
	}
	s.Warning = notPersisted
	if existing != nil {
		return s.openReadOnly(ctx, path)
	}
	return nil
}

func (s *Session) openReadOnly(ctx context.Context, path string) error {
	dao, db, err := sqliteDB(ctx, path, false)
	if err != nil {
		return err
	}
	info, err := readMetadata(dao.WithContext(ctx))
	if err != nil {
		db.Close()
		return err
	}
	s.DB, s.db, s.Version = dao, db, info.SchemaVersion
	s.Store = resolve.NewReadOnlyGormStore(func() *gorm.DB { return dao })
	return nil
}

func (s *Session) openWritable(ctx context.Context, path, productVersion string) error {
	dao, db, err := sqliteDB(ctx, path, true)
	if err != nil {
		return err
	}
	store, err := resolve.NewInitializedGormStore(dao.WithContext(ctx), func(tx *gorm.DB) error {
		info, err := readMetadata(tx)
		if err != nil {
			return err
		}
		if info.SchemaVersion > SchemaVersion {
			return newerSchemaError(info.SchemaVersion)
		}
		if err = tx.AutoMigrate(&metadata{}); err != nil {
			return err
		}
		if info.SchemaVersion == SchemaVersion && info.ProductVersion == productVersion {
			return nil
		}
		return tx.Save(&metadata{ID: 1, SchemaVersion: SchemaVersion, ProductVersion: productVersion}).Error
	})
	if err != nil {
		db.Close()
		return err
	}
	s.DB, s.db, s.Store, s.Version = dao, db, store, SchemaVersion
	return nil
}

// newerSchemaError：库由更新的 guanlan-data 写过。读照常，写一律不做（不改库、不降级）。
type newerSchemaError int

func (e newerSchemaError) Error() string {
	return fmt.Sprintf("market.db schema_version=%d，高于本程序支持的 %d", int(e), SchemaVersion)
}

func newerSchemaWarning(version int) string {
	return fmt.Sprintf("本次结果未持久化：%v，已只读打开。要写入请用更新的 guanlan-data，或换一个 --data-dir", newerSchemaError(version))
}

func readMetadata(dao *gorm.DB) (metadata, error) {
	var info metadata
	if !dao.Migrator().HasTable(&metadata{}) {
		return info, nil
	}
	err := dao.First(&info, 1).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = nil
	}
	return info, err
}

func sqliteDB(ctx context.Context, path string, writable bool) (*gorm.DB, *sql.DB, error) {
	file := filepath.ToSlash(path)
	if runtime.GOOS == "windows" && !strings.HasPrefix(file, "/") {
		file = "/" + file
	}
	params := url.Values{"mode": {"ro"}, "_pragma": {"busy_timeout(" + strconv.FormatInt(databaseBusyTimeout.Milliseconds(), 10) + ")"}}
	if writable {
		params.Set("mode", "rwc")
		params.Set("_txlock", "immediate")
	}
	dsn := (&url.URL{Scheme: "file", Path: file, RawQuery: params.Encode()}).String()
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, nil, err
	}
	db.SetMaxOpenConns(1)
	if writable {
		if _, err = db.ExecContext(ctx, "PRAGMA journal_mode=WAL"); err != nil {
			db.Close()
			return nil, nil, err
		}
	}
	dao, err := gorm.Open(sqlite.New(sqlite.Config{Conn: db}), &gorm.Config{
		Logger:  gormlog.Default.LogMode(gormlog.Silent),
		NowFunc: resolve.SystemClock().Now,
	})
	if err != nil {
		db.Close()
		return nil, nil, err
	}
	return dao, db, nil
}

func retryDatabaseBusy(ctx context.Context, open func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(ctx, databaseBusyTimeout)
	defer cancel()
	for {
		err := open(ctx)
		var e *modernc.Error
		if !errors.As(err, &e) || (e.Code()&255 != 5 && e.Code()&255 != 6) {
			return err
		}
		timer := time.NewTimer(databaseRetryInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return fmt.Errorf("打开行情库超时: %w", err)
		case <-timer.C:
		}
	}
}

func isReadOnlyError(err error) bool {
	if errors.Is(err, fs.ErrPermission) {
		return true
	}
	var e *modernc.Error
	return errors.As(err, &e) && (e.Code()&255 == 8 || e.Code()&255 == 14)
}

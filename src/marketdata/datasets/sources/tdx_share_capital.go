package sources

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"path"
	"reflect"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market/egress"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"

	"golang.org/x/sync/singleflight"
)

// 通达信官方股本档案（gbbq）：下载、校验、解码成逐只证券的流通 / 总股本历史，并按交易日给全市场股本。
// 2026-12-04 从 backend/data/online_day_turnover_tdx.go 与 tdx_official_stock_day.go 原样迁入（M1a），
// 换手率、市值与选股器历史面板都从这里取股本；原 market.ConfigureShareCapital 注入已删除。

const (
	tdxOfficialFloatArchiveURL = egress.TDXShareArchiveURL
	tdxMaxFloatArchiveBytes    = egress.TDXShareArchiveMaxBytes
	tdxMaxFloatMemberBytes     = 16 << 20
	tdxFloatArchiveTimeout     = 40 * time.Second
	tdxFloatArchiveReuse       = 30 * time.Minute
	tdxGBBQRecordSize          = 29
	tdxMaxFloatShares          = 2_000_000_000_000
)

type ShareEvent struct {
	Day   string
	Float int64 // 流通股本（股）
	Total int64 // 总股本（股）；本地日库读出的历史没有时为 0
}

type ShareGap struct {
	Start string
	End   sql.NullString
}

type ShareHistory struct {
	Through string
	Events  []ShareEvent
	Gaps    []ShareGap
}

// CapitalOn 某日的流通股本与总股本（股）；不在覆盖范围、落在未证实的区间或缺总股本时 ok=false。
func (history ShareHistory) CapitalOn(day string) (float, total int64, ok bool) {
	shares := history.On(day)
	if !shares.Valid {
		return 0, 0, false
	}
	i := sort.Search(len(history.Events), func(i int) bool { return history.Events[i].Day > day })
	total = history.Events[i-1].Total
	return shares.Int64, total, total > 0
}

func (history ShareHistory) On(day string) sql.NullInt64 {
	i := sort.Search(len(history.Events), func(i int) bool { return history.Events[i].Day > day })
	if i == 0 || day > history.Through {
		return sql.NullInt64{}
	}
	for _, gap := range history.Gaps {
		if gap.Start <= day && (!gap.End.Valid || day < gap.End.String) {
			return sql.NullInt64{}
		}
	}
	shares := history.Events[i-1].Float
	return sql.NullInt64{Int64: shares, Valid: shares > 0}
}

type ShareArchive struct {
	data      []byte
	Through   string
	FetchedAt time.Time
	histories func() (map[string]ShareHistory, error)
}

type tdxOfficialFloatCache struct {
	mu             sync.RWMutex
	archive        ShareArchive
	persistedStore resolve.Store
	persisted      ShareArchive
	load           singleflight.Group
}

var onlineTDXFloatArchive tdxOfficialFloatCache

func (cache *tdxOfficialFloatCache) cached(now time.Time) (ShareArchive, bool) {
	cache.mu.RLock()
	defer cache.mu.RUnlock()
	archive := cache.archive
	return archive, len(archive.data) != 0 && now.Sub(archive.FetchedAt) < tdxFloatArchiveReuse
}

func (cache *tdxOfficialFloatCache) get(ctx context.Context) (ShareArchive, error) {
	if resolve.Offline(ctx) {
		cache.mu.RLock()
		archive := cache.archive
		cache.mu.RUnlock()
		if len(archive.data) != 0 {
			return archive, nil
		}
		return cache.readPublished(ctx)
	}
	if archive, ok := cache.cached(resolve.SystemClock().Now()); ok {
		return archive, nil
	}
	load := cache.load.DoChan("public-gbbq", func() (any, error) {
		if archive, ok := cache.cached(resolve.SystemClock().Now()); ok {
			return archive, nil
		}
		// Different securities can join this download. The lifetime is
		// independent of the caller that started it, but bounded.
		work, cancel := context.WithTimeout(context.Background(), tdxFloatArchiveTimeout)
		defer cancel()
		stored, _ := cache.readPublished(work)
		archive := stored
		if len(stored.data) == 0 || resolve.SystemClock().Now().Sub(stored.FetchedAt) >= tdxFloatArchiveReuse {
			var err error
			archive, err = downloadTDXOfficialFloatArchive(work, egress.TDXArchiveClient(), tdxOfficialFloatArchiveURL)
			if err != nil {
				if len(stored.data) > 0 {
					return stored, nil
				}
				return ShareArchive{}, err
			}
			if Writable() {
				_ = KeepTDXShareCapitalArchive(work, archive.Through, archive.data)
			}
			archive = archive.withHistories()
		}
		cache.mu.Lock()
		cache.archive = archive
		cache.mu.Unlock()
		return archive, nil
	})
	select {
	case result := <-load:
		if result.Err != nil {
			return ShareArchive{}, result.Err
		}
		return result.Val.(ShareArchive), nil
	case <-ctx.Done():
		return ShareArchive{}, ctx.Err()
	}
}

func (cache *tdxOfficialFloatCache) readPublished(ctx context.Context) (ShareArchive, error) {
	store := Cache()
	through, err := TDXShareCapitalArchiveDate(ctx, store)
	if err != nil {
		return ShareArchive{}, err
	}
	comparable := reflect.ValueOf(store.Store).Comparable()
	cache.mu.RLock()
	archive := cache.persisted
	sameArchive := comparable && cache.persistedStore == store.Store && archive.Through == through
	cache.mu.RUnlock()
	if sameArchive {
		return archive, nil
	}
	raw, fetchedAt, err := ReadTDXShareCapitalArchive(ctx, store, through)
	if err != nil {
		return ShareArchive{}, err
	}
	if !validTDXGBBQSize(raw) {
		return ShareArchive{}, fmt.Errorf("invalid persisted Tongdaxin float-share file length")
	}
	at, _ := time.ParseInLocation(time.DateTime, fetchedAt, market.TradingLocation)
	archive = (ShareArchive{data: raw, Through: through, FetchedAt: at}).withHistories()
	if comparable {
		cache.mu.Lock()
		if cache.persistedStore == store.Store && cache.persisted.Through == through {
			archive = cache.persisted
		} else {
			cache.persistedStore, cache.persisted = store.Store, archive
		}
		cache.mu.Unlock()
	}
	return archive, nil
}

func (archive ShareArchive) withHistories() ShareArchive {
	data, through := archive.data, archive.Through
	archive.histories = sync.OnceValues(func() (map[string]ShareHistory, error) {
		groups, words, err := tdxGBBQByStock(data)
		if err != nil {
			return nil, err
		}
		histories := make(map[string]ShareHistory, len(groups))
		for stock, records := range groups {
			if _, kind, ok := contract.ClassifyCode(stock); len(stock) != 8 || !ok || kind != contract.KindStock {
				continue
			}
			if history, err := decodeTDXShareRecords(records, stock, through, words); err == nil {
				histories[stock] = history
			}
		}
		return histories, nil
	})
	return archive
}

func downloadTDXOfficialFloatArchive(ctx context.Context, client *http.Client, address string) (ShareArchive, error) {
	var archive ShareArchive
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return archive, err
	}
	request.Header.Set("Accept-Encoding", "identity")
	request.Header.Set("User-Agent", "Mozilla/5.0")
	restrictedClient := *client
	restrictedClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	response, err := restrictedClient.Do(request)
	if err != nil {
		return archive, fmt.Errorf("download Tongdaxin float-share archive: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK || response.ContentLength > tdxMaxFloatArchiveBytes {
		return archive, fmt.Errorf("invalid Tongdaxin float-share response (HTTP %d)", response.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, tdxMaxFloatArchiveBytes+1))
	if err != nil {
		return archive, err
	}
	if len(data) > tdxMaxFloatArchiveBytes {
		return archive, fmt.Errorf("Tongdaxin float-share archive exceeded size budget")
	}
	archive, err = unzipTDXOfficialFloatArchive(data, response.Header.Get("Last-Modified"))
	if err == nil {
		archive.FetchedAt = resolve.SystemClock().Now()
	}
	return archive, err
}

func unzipTDXOfficialFloatArchive(data []byte, lastModified string) (ShareArchive, error) {
	var archive ShareArchive
	files, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil && !errors.Is(err, zip.ErrInsecurePath) {
		return archive, fmt.Errorf("open Tongdaxin float-share ZIP: %w", err)
	}
	var member *zip.File
	for _, f := range files.File {
		name := strings.ReplaceAll(f.Name, "\\", "/")
		if !strings.EqualFold(path.Base(name), "gbbq") {
			continue
		}
		cleaned := path.Clean(name)
		if member != nil || path.IsAbs(cleaned) || strings.HasPrefix(cleaned, "../") || strings.Contains(cleaned, ":") {
			return archive, fmt.Errorf("invalid Tongdaxin float-share member path")
		}
		member = f
	}
	if member == nil || !member.Mode().IsRegular() || member.Flags&1 != 0 ||
		(member.Method != zip.Store && member.Method != zip.Deflate) ||
		member.UncompressedSize64 == 0 || member.UncompressedSize64 > tdxMaxFloatMemberBytes {
		return archive, fmt.Errorf("invalid Tongdaxin float-share member")
	}

	through := ""
	// The official publication date is the earlier available source date
	// and is never extended to an undated session by the consumer.
	for _, candidate := range []time.Time{member.Modified, parseTDXPublicationTime(lastModified)} {
		if candidate.Year() >= 1990 {
			day := candidate.In(market.TradingLocation).Format(time.DateOnly)
			if through == "" || day < through {
				through = day
			}
		}
	}
	if through == "" {
		return archive, fmt.Errorf("Tongdaxin float-share coverage date missing")
	}

	body, err := member.Open()
	if err != nil {
		return archive, err
	}
	defer body.Close()
	raw, err := io.ReadAll(io.LimitReader(body, tdxMaxFloatMemberBytes+1))
	if err != nil {
		return archive, err
	}
	if uint64(len(raw)) != member.UncompressedSize64 || !validTDXGBBQSize(raw) {
		return archive, fmt.Errorf("invalid Tongdaxin float-share file length")
	}
	return ShareArchive{data: raw, Through: through}, nil
}

func parseTDXPublicationTime(raw string) time.Time {
	value, _ := http.ParseTime(raw)
	return value
}

func validTDXGBBQSize(data []byte) bool {
	if len(data) < 4 || (len(data)-4)%tdxGBBQRecordSize != 0 {
		return false
	}
	count := binary.LittleEndian.Uint32(data)
	return count != 0 && int(count) == (len(data)-4)/tdxGBBQRecordSize
}

type tdxShareCapital struct {
	float, total int64
}

type tdxShareCapitalChange struct {
	before, after tdxShareCapital
}

type tdxShareEventsOnDay struct {
	changes         map[tdxShareCapitalChange]struct{}
	unproven        bool
	invalidAbsolute bool
}

func decodeShareHistory(data []byte, stock, through string) (ShareHistory, error) {
	history := ShareHistory{Through: through}
	if _, err := time.Parse(time.DateOnly, through); err != nil {
		return history, fmt.Errorf("invalid Tongdaxin float-share history")
	}
	records, words, err := tdxGBBQStockRecords(data, stock)
	if err != nil {
		return history, err
	}
	return decodeTDXShareRecords(records, stock, through, words)
}

func tdxGBBQStockRecords(data []byte, stock string) ([][]byte, *[1042]uint32, error) {
	if !validTDXGBBQSize(data) {
		return nil, nil, fmt.Errorf("invalid Tongdaxin float-share history")
	}
	marketNumber, marketOK := contract.TDXMarket(stock)
	normalized, okKind, ok := contract.ClassifyCode(stock)
	ok = ok && okKind == contract.KindStock
	if !ok || !marketOK || normalized != stock || len(stock) != 8 {
		return nil, nil, fmt.Errorf("invalid Tongdaxin float-share security")
	}
	header := [8]byte{marketNumber}
	copy(header[1:], stock[2:])
	words, err := tdxGBBQWords()
	if err != nil {
		return nil, nil, err
	}
	var records [][]byte
	for offset := 4; offset < len(data); offset += tdxGBBQRecordSize {
		raw := data[offset : offset+tdxGBBQRecordSize]
		if decodeTDXGBBQBlock(raw[:8], &words) == header {
			records = append(records, raw)
		}
	}
	return records, &words, nil
}

// tdxGBBQByStock 把股本档案读一遍，按证券（sh600000 形式）分组记录：全市场查询时每只股票只解码自己的记录，不再各扫一遍整个档案。
func tdxGBBQByStock(data []byte) (map[string][][]byte, *[1042]uint32, error) {
	if !validTDXGBBQSize(data) {
		return nil, nil, fmt.Errorf("invalid Tongdaxin float-share history")
	}
	words, err := tdxGBBQWords()
	if err != nil {
		return nil, nil, err
	}
	prefix := map[byte]string{0: "sz", 1: "sh", 2: "bj"}
	out := map[string][][]byte{}
	for offset := 4; offset < len(data); offset += tdxGBBQRecordSize {
		raw := data[offset : offset+tdxGBBQRecordSize]
		header := decodeTDXGBBQBlock(raw[:8], &words)
		if p, ok := prefix[header[0]]; ok {
			stock := p + strings.TrimRight(string(header[1:7]), "\x00")
			out[stock] = append(out[stock], raw)
		}
	}
	return out, &words, nil
}

// decodeTDXShareRecords 一只证券的股本档案记录 → 按日期的流通股本 / 总股本历史（含未证实区间）。
func decodeTDXShareRecords(records [][]byte, stock, through string, words *[1042]uint32) (ShareHistory, error) {
	history := ShareHistory{Through: through}
	events := make(map[string]*tdxShareEventsOnDay)
	for _, raw := range records {
		event := decodeTDXGBBQBlock(raw[8:16], words)
		date := binary.LittleEndian.Uint32(event[:4])
		day, err := time.Parse("20060102", fmt.Sprintf("%08d", date))
		if err != nil || day.Year() < 1990 {
			return history, fmt.Errorf("invalid Tongdaxin float-share date %d for %s", date, stock)
		}
		dateISO := day.Format(time.DateOnly)
		category := event[4]
		values := tdxGBBQFields(raw, event, words)
		beforeFloat, beforeTotal, afterFloat, afterTotal := values[0], values[1], values[2], values[3]
		if events[dateISO] == nil {
			events[dateISO] = &tdxShareEventsOnDay{}
		}
		dayEvents := events[dateISO]
		switch category {
		case 2, 3, 5, 6, 7, 8, 9:
			before, beforeOK := validTDXGBBQCapital(beforeFloat, beforeTotal, true)
			after, afterOK := validTDXGBBQCapital(afterFloat, afterTotal, false)
			if !beforeOK || !afterOK {
				dayEvents.invalidAbsolute = true
				continue
			}
			if dayEvents.changes == nil {
				dayEvents.changes = make(map[tdxShareCapitalChange]struct{})
			}
			dayEvents.changes[tdxShareCapitalChange{before, after}] = struct{}{}
		case 1:
			dayEvents.unproven = dayEvents.unproven || afterFloat > 0 || afterTotal > 0
		case 11, 12:
			dayEvents.unproven = true
		case 13, 14:
			// These categories describe warrants rather than share capital.
		default:
			dayEvents.unproven = dayEvents.unproven || beforeFloat != afterFloat
		}
	}
	dates := make([]string, 0, len(events))
	for date := range events {
		dates = append(dates, date)
	}
	slices.Sort(dates)
	gapStart := ""
	for _, date := range dates {
		event := events[date]
		change, resolved := resolveTDXGBBQCapital(event.changes)
		if event.invalidAbsolute || len(event.changes) != 0 && !resolved || event.unproven && !resolved {
			if gapStart == "" {
				gapStart = date
			}
			continue
		}
		if !resolved {
			continue
		}
		if gapStart != "" {
			history.Gaps = append(history.Gaps, ShareGap{Start: gapStart, End: sql.NullString{String: date, Valid: true}})
			gapStart = ""
		}
		if len(history.Events) != 0 {
			previous := history.Events[len(history.Events)-1]
			if !sameTDXGBBQFloatShares(previous.Float, change.before.float) {
				previousDate, _ := time.Parse(time.DateOnly, previous.Day)
				unproven := previousDate.AddDate(0, 0, 1).Format(time.DateOnly)
				if unproven < date {
					history.Gaps = append(history.Gaps, ShareGap{Start: unproven, End: sql.NullString{String: date, Valid: true}})
				}
			}
		}
		history.Events = append(history.Events, ShareEvent{Day: date, Float: change.after.float, Total: change.after.total})
	}
	if gapStart != "" {
		history.Gaps = append(history.Gaps, ShareGap{Start: gapStart})
	}
	if len(history.Events) == 0 {
		return history, fmt.Errorf("Tongdaxin float-share file has no usable history for %s", stock)
	}
	return history, nil
}

func validTDXGBBQCapital(float, total float32, allowUnknown bool) (tdxShareCapital, bool) {
	const maxUnits = tdxMaxFloatShares / 10000
	for _, unit := range []float32{float, total} {
		if math.IsNaN(float64(unit)) || unit < 0 || unit > maxUnits {
			return tdxShareCapital{}, false
		}
	}
	capital := tdxShareCapital{
		float: int64(math.RoundToEven(float64(float) * 10000)),
		total: int64(math.RoundToEven(float64(total) * 10000)),
	}
	if allowUnknown && capital.float == 0 {
		return capital, true
	}
	valid := capital.float > 0 && capital.total > 0 &&
		(float <= total || math.Float32bits(float)-math.Float32bits(total) == 1)
	return capital, valid
}

func sameTDXGBBQFloatShares(left, right int64) bool {
	// The source uses float32 ten-thousand-share units and can describe the
	// same share count with neighbouring float32 encodings.
	_, exponent := math.Frexp(float64(max(left, right)) / 10000)
	return math.Abs(float64(left-right)) <= max(1, math.Ldexp(10000, exponent-24))
}

// Same-day absolute events are usable only if they describe a single
// before-to-after sequence. A branch, cycle or disconnected event is a gap.
func resolveTDXGBBQCapital(changes map[tdxShareCapitalChange]struct{}) (tdxShareCapitalChange, bool) {
	if len(changes) == 1 {
		for change := range changes {
			return change, true
		}
	}
	followers := make(map[tdxShareCapital]tdxShareCapital)
	predecessors := make(map[tdxShareCapital]bool)
	for change := range changes {
		if change.before == change.after {
			continue
		}
		if _, has := followers[change.before]; has || predecessors[change.after] {
			return tdxShareCapitalChange{}, false
		}
		followers[change.before] = change.after
		predecessors[change.after] = true
	}
	var origin tdxShareCapital
	origins := 0
	for state := range followers {
		if !predecessors[state] {
			origin = state
			origins++
		}
	}
	if origins != 1 {
		return tdxShareCapitalChange{}, false
	}
	end := origin
	visited := make(map[tdxShareCapital]bool)
	for {
		next, ok := followers[end]
		if !ok {
			break
		}
		if visited[end] {
			return tdxShareCapitalChange{}, false
		}
		visited[end] = true
		end = next
	}
	if len(visited) != len(followers) {
		return tdxShareCapitalChange{}, false
	}
	for change := range changes {
		if change.before == change.after && !visited[change.before] && change.before != end {
			return tdxShareCapitalChange{}, false
		}
	}
	return tdxShareCapitalChange{origin, end}, true
}

// The public binary layout and its static substitution table are shared with
// the repository's verified offline TDX importer. No account secret is used.
var tdxGBBQWords = sync.OnceValues(func() ([1042]uint32, error) {
	var words [1042]uint32
	table, err := base64.StdEncoding.DecodeString(tdxGBBQFormatTable)
	if err != nil || len(table) != len(words)*4 || fmt.Sprintf("%x", sha256.Sum256(table)) !=
		"0dda18cefbddb62f6dc94af32753d7f2494f141fde0744a2de987a7264eee675" {
		return words, fmt.Errorf("invalid Tongdaxin float-share format table")
	}
	for i := range words {
		words[i] = binary.LittleEndian.Uint32(table[i*4:])
	}
	return words, nil
})

func decodeTDXGBBQBlock(data []byte, words *[1042]uint32) [8]byte {
	left := binary.LittleEndian.Uint32(data) ^ words[17]
	right := binary.LittleEndian.Uint32(data[4:])
	for i := 16; i > 0; i-- {
		left, right = right^tdxGBBQRound(left, words)^words[i], left
	}
	var result [8]byte
	binary.LittleEndian.PutUint32(result[:4], right^words[0])
	binary.LittleEndian.PutUint32(result[4:], left)
	return result
}

func tdxGBBQRound(value uint32, words *[1042]uint32) uint32 {
	upper := words[18+(value>>24)] + words[274+((value>>16)&255)]
	return (upper ^ words[530+((value>>8)&255)]) + words[786+(value&255)]
}

const tdxGBBQFormatTable = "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" +
	"XW1W8wECOw=="

// shareCapitalOn 全市场某交易日的流通股本与总股本（通达信官方股本档案，档案读一遍、按股票分组后逐只解码）。
// 档案发布日之后的日子、或落在未证实区间的股票不给（调用方据此判断缺几只）。
func shareCapitalOn(ctx context.Context, day string) (map[string]market.ShareCapital, error) {
	archive, err := onlineTDXFloatArchive.get(ctx)
	if err != nil {
		return nil, err
	}
	if day > archive.Through {
		return nil, fmt.Errorf("通达信股本档案只到 %s，没有 %s", archive.Through, day)
	}
	histories, err := archive.histories()
	if err != nil {
		return nil, err
	}
	out := make(map[string]market.ShareCapital, len(histories))
	for stock, history := range histories {
		if float, total, ok := history.CapitalOn(day); ok {
			out[stock] = market.ShareCapital{Float: float64(float), Total: float64(total)}
		}
	}
	return out, nil
}

// shareCapitalSeries 一次解码通达信官方股本档案，返回全市场在指定交易日序列上的历史股本，
// 供选股器多日面板与历史回放计算定点换手率与流通/总市值（返回结构 code -> date -> ShareCapital）。
func shareCapitalSeries(ctx context.Context, dates []string) (map[string]map[string]market.ShareCapital, error) {
	if len(dates) == 0 {
		return map[string]map[string]market.ShareCapital{}, nil
	}
	archive, err := onlineTDXFloatArchive.get(resolve.WithOffline(ctx))
	if !resolve.Offline(ctx) && (err != nil || slices.Max(dates) > archive.Through) {
		if fresh, fetchErr := onlineTDXFloatArchive.get(ctx); fetchErr == nil || err != nil {
			archive, err = fresh, fetchErr
		}
	}
	if err != nil {
		return nil, err
	}
	validDates := make([]string, 0, len(dates))
	for _, d := range dates {
		if d != "" && d <= archive.Through {
			validDates = append(validDates, d)
		}
	}
	if len(validDates) == 0 {
		return map[string]map[string]market.ShareCapital{}, nil
	}
	histories, err := archive.histories()
	if err != nil {
		return nil, err
	}
	out := make(map[string]map[string]market.ShareCapital, len(histories))
	for stock, history := range histories {
		var byDate map[string]market.ShareCapital
		for _, day := range validDates {
			if flt, tot, ok := history.CapitalOn(day); ok {
				if byDate == nil {
					byDate = make(map[string]market.ShareCapital, len(validDates))
				}
				byDate[day] = market.ShareCapital{Float: float64(flt), Total: float64(tot)}
			}
		}
		if len(byDate) > 0 {
			out[stock] = byDate
		}
	}
	return out, nil
}

// LoadShareArchive 取股本档案：复用期内用内存，其次本地存档，过期才下载；离线 ctx 只读本地。
func LoadShareArchive(ctx context.Context) (ShareArchive, error) {
	return onlineTDXFloatArchive.get(ctx)
}

// Stock 解码一只证券（sh600000 形式）到 through 为止的股本历史。
func (archive ShareArchive) Stock(stock, through string) (ShareHistory, error) {
	return decodeShareHistory(archive.data, stock, through)
}

type (
	shareCapitalOnFunc     = func(context.Context, string) (map[string]market.ShareCapital, error)
	shareCapitalSeriesFunc = func(context.Context, []string) (map[string]map[string]market.ShareCapital, error)
)

var (
	readShareCapitalOn     shareCapitalOnFunc     = shareCapitalOn
	readShareCapitalSeries shareCapitalSeriesFunc = shareCapitalSeries
)

var errShareCapitalUnavailable = errors.New("股本档案不可用")

// ShareCapitalOn 全市场某交易日（YYYY-MM-DD）的流通股本与总股本，键为 sh600000 形式。
// 过去的日子用它从盘后包的成交量、收盘价算换手率与市值。
func ShareCapitalOn(ctx context.Context, day string) (map[string]market.ShareCapital, error) {
	return readShareCapitalOn(ctx, day)
}

// ShareCapitalSeries 一次解码返回全市场在指定交易日集合上的逐日股本，结构为 code -> date -> ShareCapital。
func ShareCapitalSeries(ctx context.Context, dates []string) (map[string]map[string]market.ShareCapital, error) {
	return readShareCapitalSeries(ctx, dates)
}

// UseShareCapitalOn 替换按日股本读取并返回还原函数；fn 为 nil 表示股本档案不可用。测试用，生产代码不调用。
func UseShareCapitalOn(fn shareCapitalOnFunc) (restore func()) {
	if fn == nil {
		fn = func(context.Context, string) (map[string]market.ShareCapital, error) {
			return nil, errShareCapitalUnavailable
		}
	}
	old := readShareCapitalOn
	readShareCapitalOn = fn
	return func() { readShareCapitalOn = old }
}

// UseShareCapitalSeries 替换多日股本读取并返回还原函数；fn 为 nil 表示股本档案不可用。测试用，生产代码不调用。
func UseShareCapitalSeries(fn shareCapitalSeriesFunc) (restore func()) {
	if fn == nil {
		fn = func(context.Context, []string) (map[string]map[string]market.ShareCapital, error) {
			return nil, errShareCapitalUnavailable
		}
	}
	old := readShareCapitalSeries
	readShareCapitalSeries = fn
	return func() { readShareCapitalSeries = old }
}

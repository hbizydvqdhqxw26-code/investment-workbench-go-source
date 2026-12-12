package market

import (
	"archive/zip"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market/egress"
	"io"
	"net/http"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

const (
	tdxOfficialDayArchiveURL    = egress.TDXDayArchiveURL
	tdxOfficialTimeout          = 2 * marketRequestTimeout
	tdxOfficialDirectoryTimeout = 3 * marketRequestTimeout
	tdxOfficialBlockSize        = 512 << 10
	tdxOfficialTailBytes        = 65_557
	tdxOfficialMaxArchive       = 16 << 30
	tdxOfficialMaxDownload      = egress.TDXDayArchiveMaxRange
	tdxOfficialMaxRequests      = 32
	tdxOfficialMaxDirectory     = 8 << 20
	tdxOfficialMaxEntries       = 50_000
	tdxOfficialMaxDayBytes      = 2 << 20
)

var errTDXArchiveChanged = egress.ErrTDXArchiveChanged
var errTDXDayMemberMissing = errors.New("TDX day archive entry unavailable")

var tdxDailyArchive tdxOfficialDayDirectoryCache

// ReadTDXArchiveDaily downloads one member of the version-pinned public ZIP.
func ReadTDXArchiveDaily(ctx context.Context, code, through string, limit int, now time.Time) ([]DailyRawBar, bool, error) {
	symbol, kind, valid := contract.ClassifyCode(code)
	if !valid || (kind != contract.KindStock && kind != contract.KindIndex) {
		return nil, false, fmt.Errorf("invalid TDX archive symbol")
	}
	body, err := tdxDailyArchive.readDayMember(ctx, egress.TDXArchiveClient(), symbol, now)
	if err != nil {
		return nil, false, err
	}
	return parseTDXArchiveDaily(body, through, limit, kind == contract.KindIndex)
}

func newTDXZIPReader(ctx context.Context, client *http.Client, archiveURL string) *tdxZIPReader {
	if client == nil {
		client = egress.TDXArchiveClient()
	}
	httpClient := *client
	httpClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &tdxZIPReader{ctx: ctx, client: &httpClient, url: archiveURL, blocks: make(map[int64][]byte)}
}

func (remote *tdxZIPReader) loadDirectory() (int, error) {
	tail, err := remote.readRange(-tdxOfficialTailBytes, -1)
	if err != nil {
		return 0, fmt.Errorf("read TDX ZIP tail: %w", err)
	}
	remote.tail = tdxZIPSpan{start: remote.size - int64(len(tail)), bytes: tail}
	directory, err := tdxZIPDirectoryBounds(remote)
	if err != nil {
		return 0, err
	}
	if directory.start < remote.tail.start {
		end := directory.end
		if end >= remote.tail.start {
			end = remote.tail.start - 1
		}
		data, err := remote.readRange(directory.start, end)
		if err != nil {
			return 0, fmt.Errorf("read TDX ZIP directory: %w", err)
		}
		remote.directory = tdxZIPSpan{start: directory.start, bytes: data}
	}
	return directory.count, nil
}

func (remote *tdxZIPReader) openArchive(count int) (*zip.Reader, error) {
	archive, err := zip.NewReader(remote, remote.size)
	// The official ZIP contains Windows-style separators. Nothing is extracted
	// to a path, and the selected member is checked after slash normalization.
	if err != nil && !errors.Is(err, zip.ErrInsecurePath) {
		return nil, fmt.Errorf("open TDX archive: %w", err)
	}
	if len(archive.File) != count {
		return nil, fmt.Errorf("TDX archive directory count changed")
	}
	return archive, nil
}

func (remote *tdxZIPReader) readDayMember(code string, count int) ([]byte, error) {
	archive, err := remote.openArchive(count)
	if err != nil {
		return nil, err
	}
	var entry *zip.File
	for _, file := range archive.File {
		name := strings.ReplaceAll(file.Name, "\\", "/")
		if !strings.EqualFold(path.Base(name), code+".day") {
			continue
		}
		cleaned := path.Clean(name)
		if path.IsAbs(cleaned) || strings.HasPrefix(cleaned, "../") || strings.Contains(cleaned, ":") {
			return nil, fmt.Errorf("invalid TDX day archive path")
		}
		if entry != nil {
			return nil, fmt.Errorf("duplicate TDX day archive entry")
		}
		entry = file
	}
	if entry == nil {
		return nil, errTDXDayMemberMissing
	}
	if !entry.Mode().IsRegular() || entry.Flags&1 != 0 ||
		(entry.Method != zip.Store && entry.Method != zip.Deflate) ||
		entry.CompressedSize64 == 0 || entry.CompressedSize64 > tdxOfficialMaxDayBytes ||
		entry.UncompressedSize64 == 0 || entry.UncompressedSize64 > tdxOfficialMaxDayBytes {
		return nil, fmt.Errorf("invalid TDX day archive entry")
	}
	// The first member read starts at its local header. Read ahead only the
	// selected compressed member plus room for its header and descriptor.
	remote.memberReadAhead = int64(entry.CompressedSize64) + 8<<10
	member, err := entry.Open()
	if err != nil {
		return nil, fmt.Errorf("open TDX day member: %w", err)
	}
	defer member.Close()
	day, err := io.ReadAll(io.LimitReader(member, tdxOfficialMaxDayBytes+1))
	if err != nil {
		return nil, fmt.Errorf("decompress TDX day member: %w", err)
	}
	if len(day) > tdxOfficialMaxDayBytes || uint64(len(day)) != entry.UncompressedSize64 {
		return nil, fmt.Errorf("TDX day member size mismatch")
	}
	return day, nil
}

// Only the official archive uses this cache. Each member still gets a private
// reader and budgets, and every uncached byte range must match the index version.
type tdxOfficialDayDirectoryCache struct {
	mu    sync.RWMutex
	index *tdxOfficialDayIndex
	load  singleflight.Group
}

type tdxOfficialDayIndex struct {
	size            int64
	etag, ifRange   string
	modified        time.Time
	tail, directory tdxZIPSpan
	count           int
	fetchedAt       time.Time
}

func (cache *tdxOfficialDayDirectoryCache) cached(now time.Time) *tdxOfficialDayIndex {
	cache.mu.RLock()
	defer cache.mu.RUnlock()
	if cache.index == nil || now.In(TradingLocation).Format(time.DateOnly) != cache.index.fetchedAt.In(TradingLocation).Format(time.DateOnly) {
		return nil
	}
	return cache.index
}

func (cache *tdxOfficialDayDirectoryCache) get(ctx context.Context, client *http.Client, now time.Time) (*tdxOfficialDayIndex, error) {
	if index := cache.cached(now); index != nil {
		return index, nil
	}
	pending := cache.load.DoChan(tdxOfficialDayArchiveURL, func() (any, error) {
		if index := cache.cached(now); index != nil {
			return index, nil
		}
		work, cancel := context.WithTimeout(context.Background(), tdxOfficialDirectoryTimeout)
		defer cancel()
		remote := newTDXZIPReader(work, client, tdxOfficialDayArchiveURL)
		count, err := remote.loadDirectory()
		if err != nil {
			return nil, err
		}
		if _, err = remote.openArchive(count); err != nil {
			return nil, err
		}
		index := &tdxOfficialDayIndex{
			size: remote.size, etag: remote.etag, ifRange: remote.ifRange, modified: remote.modified,
			tail: remote.tail, directory: remote.directory, count: count, fetchedAt: now,
		}
		cache.mu.Lock()
		cache.index = index
		cache.mu.Unlock()
		return index, nil
	})
	select {
	case result := <-pending:
		if result.Err != nil {
			return nil, result.Err
		}
		return result.Val.(*tdxOfficialDayIndex), nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (cache *tdxOfficialDayDirectoryCache) readDayMember(ctx context.Context, client *http.Client, code string, now time.Time) ([]byte, error) {
	for attempt := 0; attempt < 2; attempt++ {
		index, err := cache.get(ctx, client, now)
		if err != nil {
			return nil, err
		}
		work, cancel := context.WithTimeout(ctx, tdxOfficialTimeout)
		remote := newTDXZIPReader(work, client, tdxOfficialDayArchiveURL)
		remote.size, remote.etag, remote.modified, remote.ifRange = index.size, index.etag, index.modified, index.ifRange
		remote.tail, remote.directory = index.tail, index.directory
		day, err := remote.readDayMember(code, index.count)
		cancel()
		if !errors.Is(err, errTDXArchiveChanged) && !errors.Is(err, errTDXDayMemberMissing) {
			return day, err
		}
		cache.mu.Lock()
		if cache.index == index {
			cache.index = nil
		}
		cache.mu.Unlock()
		if errors.Is(err, errTDXDayMemberMissing) && attempt == 1 {
			return nil, err
		}
	}
	return nil, errTDXArchiveChanged
}

// The ReaderAt is private to one call and one zip reader. Aligned blocks avoid
// issuing an HTTP request for each short central-directory and deflate read.
type tdxZIPReader struct {
	ctx             context.Context
	client          *http.Client
	url             string
	size            int64
	etag            string
	modified        time.Time
	ifRange         string
	requests        int
	downloaded      int64
	tail            tdxZIPSpan
	directory       tdxZIPSpan
	member          tdxZIPSpan
	memberReadAhead int64
	blocks          map[int64][]byte
}

type tdxZIPSpan struct {
	start int64
	bytes []byte
}

func (s tdxZIPSpan) at(offset int64) []byte {
	if index := offset - s.start; index >= 0 && index < int64(len(s.bytes)) {
		return s.bytes[index:]
	}
	return nil
}

func (r *tdxZIPReader) ReadAt(dst []byte, offset int64) (int, error) {
	if offset < 0 {
		return 0, fmt.Errorf("invalid TDX archive offset")
	}
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	n := 0
	for n < len(dst) && offset < r.size {
		cached := r.tail.at(offset)
		if cached == nil {
			cached = r.directory.at(offset)
		}
		if cached == nil {
			cached = r.member.at(offset)
		}
		if cached != nil {
			copied := copy(dst[n:], cached)
			n += copied
			offset += int64(copied)
			continue
		}
		if r.memberReadAhead > 0 {
			length := r.memberReadAhead
			if need := int64(len(dst) - n); need > length {
				length = need
			}
			end := offset + length - 1
			if end >= r.size {
				end = r.size - 1
			}
			block, err := r.readRange(offset, end)
			if err != nil {
				return n, err
			}
			r.member = tdxZIPSpan{start: offset, bytes: block}
			continue
		}
		start := offset / tdxOfficialBlockSize * tdxOfficialBlockSize
		block, exists := r.blocks[start]
		if !exists {
			end := start + tdxOfficialBlockSize - 1
			if end >= r.size {
				end = r.size - 1
			}
			var err error
			block, err = r.readRange(start, end)
			if err != nil {
				return n, err
			}
			r.blocks[start] = block
		}
		copied := copy(dst[n:], block[offset-start:])
		n += copied
		offset += int64(copied)
	}
	if n < len(dst) {
		return n, io.EOF
	}
	return n, nil
}

func (r *tdxZIPReader) readRange(start, end int64) ([]byte, error) {
	length := end - start + 1
	if length <= 0 || r.requests >= tdxOfficialMaxRequests || r.downloaded+length > tdxOfficialMaxDownload {
		return nil, fmt.Errorf("TDX archive range budget exceeded")
	}
	request, err := http.NewRequestWithContext(r.ctx, http.MethodGet, r.url, nil)
	if err != nil {
		return nil, err
	}
	if start < 0 {
		request.Header.Set("Range", fmt.Sprintf("bytes=%d", start))
	} else {
		request.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", start, end))
	}
	request.Header.Set("Accept-Encoding", "identity")
	if r.ifRange != "" {
		request.Header.Set("If-Range", r.ifRange)
	}
	r.requests++
	response, err := r.client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusPartialContent {
		if r.ifRange != "" && response.StatusCode == http.StatusOK {
			return nil, fmt.Errorf("TDX archive expected partial content, got HTTP 200: %w", errTDXArchiveChanged)
		}
		return nil, fmt.Errorf("TDX archive expected partial content, got HTTP %d", response.StatusCode)
	}
	if encoding := strings.TrimSpace(response.Header.Get("Content-Encoding")); encoding != "" && !strings.EqualFold(encoding, "identity") {
		return nil, fmt.Errorf("TDX archive range returned encoded bytes")
	}
	ranges := response.Header.Values("Content-Range")
	if len(ranges) != 1 {
		return nil, fmt.Errorf("invalid TDX archive Content-Range")
	}
	begin, finish, size, ok := parseTDXContentRange(ranges[0])
	if start < 0 && ok {
		start, end = size-length, size-1
		if start < 0 {
			start = 0
		}
		length = end - start + 1
	}
	if ok && r.size != 0 && size != r.size {
		return nil, fmt.Errorf("invalid TDX archive Content-Range: %w", errTDXArchiveChanged)
	}
	if !ok || begin != start || finish != end || size > tdxOfficialMaxArchive {
		return nil, fmt.Errorf("invalid TDX archive Content-Range")
	}
	if response.ContentLength >= 0 && response.ContentLength != length {
		return nil, fmt.Errorf("invalid TDX archive range length")
	}
	if err := r.verifyVersion(response.Header); err != nil {
		return nil, err
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, length+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) != length {
		return nil, fmt.Errorf("incomplete TDX archive range")
	}
	r.downloaded += length
	r.size = size
	return body, nil
}

func (r *tdxZIPReader) verifyVersion(header http.Header) error {
	etag := strings.TrimSpace(header.Get("ETag"))
	lastModified := strings.TrimSpace(header.Get("Last-Modified"))
	modified, _ := http.ParseTime(lastModified)
	if r.ifRange == "" {
		r.etag, r.modified = etag, modified
		switch {
		case strongTDXArchiveETag(etag):
			r.ifRange = etag
		case !modified.IsZero():
			r.ifRange = lastModified
		default:
			return fmt.Errorf("TDX archive has no usable version validator")
		}
		return nil
	}
	if strongTDXArchiveETag(r.etag) {
		if etag != r.etag {
			return fmt.Errorf("TDX archive ETag changed: %w", errTDXArchiveChanged)
		}
	} else if !modified.Equal(r.modified) {
		return fmt.Errorf("TDX archive modification time changed: %w", errTDXArchiveChanged)
	}
	if (!r.modified.IsZero() && !modified.IsZero() && !modified.Equal(r.modified)) ||
		(r.etag != "" && etag != "" && etag != r.etag) {
		return errTDXArchiveChanged
	}
	return nil
}

func strongTDXArchiveETag(value string) bool {
	if len(value) < 2 || value[0] != '"' || value[len(value)-1] != '"' {
		return false
	}
	for i := 1; i < len(value)-1; i++ {
		if value[i] == '"' || value[i] < 0x21 || value[i] == 0x7f {
			return false
		}
	}
	return true
}

func parseTDXContentRange(value string) (start, end, size int64, ok bool) {
	parts := strings.Fields(value)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "bytes") {
		return 0, 0, 0, false
	}
	interval, total, hasTotal := strings.Cut(parts[1], "/")
	first, last, hasEnd := strings.Cut(interval, "-")
	a, errA := strconv.ParseUint(first, 10, 63)
	b, errB := strconv.ParseUint(last, 10, 63)
	c, errC := strconv.ParseUint(total, 10, 63)
	return int64(a), int64(b), int64(c), hasTotal && hasEnd && errA == nil && errB == nil && errC == nil && a <= b && b < c
}

type tdxZIPDirectory struct {
	start, end int64
	count      int
}

// Check EOCD before archive/zip preallocates its file list.
func tdxZIPDirectoryBounds(r *tdxZIPReader) (tdxZIPDirectory, error) {
	const endSize, signature = 22, 0x06054b50
	for _, window := range []int64{1024, 65 * 1024} {
		if window > r.size {
			window = r.size
		}
		tail := make([]byte, window)
		offset := r.size - int64(len(tail))
		if _, err := r.ReadAt(tail, offset); err != nil {
			return tdxZIPDirectory{}, err
		}
		for i := len(tail) - endSize; i >= 0; i-- {
			if binary.LittleEndian.Uint32(tail[i:]) != signature {
				continue
			}
			commentSize := int(binary.LittleEndian.Uint16(tail[i+20:]))
			if i+endSize+commentSize > len(tail) {
				break
			}
			return checkTDXZIPDirectory(r, tail[i:i+endSize], offset+int64(i))
		}
		if int64(len(tail)) == r.size {
			break
		}
	}
	return tdxZIPDirectory{}, fmt.Errorf("TDX archive end record unavailable")
}

func checkTDXZIPDirectory(r *tdxZIPReader, end []byte, pos int64) (tdxZIPDirectory, error) {
	u16, u32 := binary.LittleEndian.Uint16, binary.LittleEndian.Uint32
	disk, dirDisk := uint32(u16(end[4:])), uint32(u16(end[6:]))
	entriesOnDisk, count := uint64(u16(end[8:])), uint64(u16(end[10:]))
	size, offset := uint64(u32(end[12:])), uint64(u32(end[16:]))
	if count == 0xffff || size == 0xffffffff || offset == 0xffffffff {
		extended, recordPos, err := readTDXZIP64End(r, pos)
		if err != nil {
			return tdxZIPDirectory{}, err
		}
		u64 := binary.LittleEndian.Uint64
		disk, dirDisk = u32(extended[16:]), u32(extended[20:])
		entriesOnDisk, count = u64(extended[24:]), u64(extended[32:])
		size, offset = u64(extended[40:]), u64(extended[48:])
		pos = recordPos
	}
	if disk != 0 || dirDisk != 0 || entriesOnDisk != count || count == 0 || count > tdxOfficialMaxEntries ||
		size > tdxOfficialMaxDirectory || size < count*46 || offset > uint64(pos) || size > uint64(pos)-offset {
		return tdxZIPDirectory{}, fmt.Errorf("TDX archive directory exceeds limits")
	}
	return tdxZIPDirectory{start: pos - int64(size), end: pos - 1, count: int(count)}, nil
}

func readTDXZIP64End(r *tdxZIPReader, pos int64) ([]byte, int64, error) {
	var locator [20]byte
	var end [56]byte
	if pos < int64(len(locator)+len(end)) {
		return nil, 0, fmt.Errorf("invalid TDX ZIP64 locator offset")
	}
	locatorPos := pos - int64(len(locator))
	if _, err := r.ReadAt(locator[:], locatorPos); err != nil {
		return nil, 0, err
	}
	u32, u64 := binary.LittleEndian.Uint32, binary.LittleEndian.Uint64
	recordPos := u64(locator[8:])
	if u32(locator[:]) != 0x07064b50 || u32(locator[4:]) != 0 || u32(locator[16:]) != 1 ||
		recordPos > uint64(locatorPos)-uint64(len(end)) {
		return nil, 0, fmt.Errorf("invalid TDX ZIP64 locator")
	}
	if _, err := r.ReadAt(end[:], int64(recordPos)); err != nil {
		return nil, 0, err
	}
	recordSize := u64(end[4:])
	if u32(end[:]) != 0x06064b50 || recordSize < 44 || recordSize > uint64(locatorPos)-recordPos-12 {
		return nil, 0, fmt.Errorf("invalid TDX ZIP64 end record")
	}
	return end[:], int64(recordPos), nil
}

package sources

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"encoding/binary"
	"math"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/internal/testsupport"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"

	"gorm.io/gorm"
)

func TestShareArchiveRejectsUndatedArchive(t *testing.T) {
	data := make([]byte, 4+tdxGBBQRecordSize)
	binary.LittleEndian.PutUint32(data, 1)
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	member, err := writer.Create("gbbq")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := member.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := unzipTDXOfficialFloatArchive(buffer.Bytes(), ""); err == nil {
		t.Fatal("undated float-share archive accepted")
	}
}

func tdxTestGBBQZip(t *testing.T, data []byte) []byte {
	t.Helper()
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	header := &zip.FileHeader{Name: "gbbq", Method: zip.Deflate}
	header.SetModTime(time.Date(2026, 10, 26, 9, 0, 0, 0, time.UTC))
	member, err := writer.CreateHeader(header)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := member.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func tdxTestGBBQRecord(t *testing.T, market byte, code string, date uint32, category byte, values ...float32) []byte {
	t.Helper()
	record := make([]byte, tdxGBBQRecordSize)
	record[0] = market
	copy(record[1:8], code)
	binary.LittleEndian.PutUint32(record[8:12], date)
	record[12] = category
	for i, value := range values {
		binary.LittleEndian.PutUint32(record[13+i*4:], math.Float32bits(value))
	}
	words, err := tdxGBBQWords()
	if err != nil {
		t.Fatal(err)
	}
	for offset := 0; offset < 24; offset += 8 {
		block := record[offset : offset+8]
		left := binary.LittleEndian.Uint32(block[4:])
		right := binary.LittleEndian.Uint32(block) ^ words[0]
		for i := 1; i <= 16; i++ {
			left, right = right, left^tdxGBBQRound(right, &words)^words[i]
		}
		binary.LittleEndian.PutUint32(block, left^words[17])
		binary.LittleEndian.PutUint32(block[4:], right)
	}
	return record
}

// 全市场查询：档案读一遍按股票分组，每只股票只解码自己的记录；按日期取到流通股本与总股本（股本变动当天起用新值）。
func TestTDXShareCapitalByStockWithTotals(t *testing.T) {
	records := [][]byte{
		tdxTestGBBQRecord(t, 1, "600000", 20200101, 5, 0, 0, 290, 300),
		tdxTestGBBQRecord(t, 0, "002413", 20200101, 5, 0, 0, 100, 131.9),
		tdxTestGBBQRecord(t, 0, "002413", 20261020, 5, 100, 131.9, 100, 137.2),
	}
	raw := make([]byte, 4)
	binary.LittleEndian.PutUint32(raw, uint32(len(records)))
	for _, record := range records {
		raw = append(raw, record...)
	}
	archive, err := unzipTDXOfficialFloatArchive(tdxTestGBBQZip(t, raw), "Fri, 23 Oct 2026 00:10:00 GMT")
	if err != nil {
		t.Fatal(err)
	}
	groups, words, err := tdxGBBQByStock(archive.data)
	if err != nil || len(groups) != 2 || len(groups["sz002413"]) != 2 {
		t.Fatalf("groups=%d err=%v", len(groups), err)
	}
	for _, tt := range []struct {
		stock, day   string
		float, total int64
	}{
		{"sh600000", "2026-10-23", 2_900_000, 3_000_000},
		{"sz002413", "2026-10-19", 1_000_000, 1_319_000},
		{"sz002413", "2026-10-20", 1_000_000, 1_372_000},
	} {
		history, err := decodeTDXShareRecords(groups[tt.stock], tt.stock, archive.Through, words)
		if err != nil {
			t.Fatal(err)
		}
		float, total, ok := history.CapitalOn(tt.day)
		if !ok || float != tt.float || total != tt.total {
			t.Errorf("%s %s = %d/%d ok=%v, want %d/%d", tt.stock, tt.day, float, total, ok, tt.float, tt.total)
		}
	}
	// 单只查询（日 K 换手率用）照旧可用。
	if h, err := archive.Stock("sz002413", archive.Through); err != nil || h.On("2026-10-20").Int64 != 1_000_000 {
		t.Fatalf("single-stock decode: %+v %v", h, err)
	}
}

type shareArchiveReadCountingStore struct {
	*resolve.GormStore
	reads atomic.Int64
}

func (s *shareArchiveReadCountingStore) Get(ctx context.Context, key resolve.Key) (resolve.Record, bool, error) {
	s.reads.Add(1)
	return s.GormStore.Get(ctx, key)
}

func TestScreenerTDXShareCapitalSeriesReadsPersistedArchiveOnColdStart(t *testing.T) {
	dao := testsupport.TempDB(t)
	conn := func() *gorm.DB { return dao }
	t.Cleanup(Use(resolve.NewGormStore(conn)))
	onlineTDXFloatArchive.mu.Lock()
	saved := onlineTDXFloatArchive.archive
	onlineTDXFloatArchive.archive = ShareArchive{}
	onlineTDXFloatArchive.mu.Unlock()
	t.Cleanup(func() {
		onlineTDXFloatArchive.mu.Lock()
		onlineTDXFloatArchive.archive = saved
		onlineTDXFloatArchive.mu.Unlock()
	})
	record := tdxTestGBBQRecord(t, 1, "600000", 20221001, 5, 0, 0, 1000, 2000)
	raw := append([]byte{1, 0, 0, 0}, record...)
	if err := KeepTDXShareCapitalArchive(t.Context(), "2026-10-23", raw); err != nil {
		t.Fatal(err)
	}
	store := &shareArchiveReadCountingStore{GormStore: resolve.NewReadOnlyGormStore(conn)}
	t.Cleanup(Use(store))
	ctx := resolve.WithOffline(t.Context())
	caps, err := ShareCapitalSeries(ctx, []string{"2026-10-23", "2026-10-26"})
	if err != nil || caps["sh600000"]["2026-10-23"].Float != 10_000_000 || len(caps["sh600000"]) != 1 {
		t.Fatalf("cached capital=%+v err=%v", caps, err)
	}
	firstReads := store.reads.Load()
	capitalOn, err := ShareCapitalOn(ctx, "2026-10-23")
	if err != nil || capitalOn["sh600000"].Float != 10_000_000 || firstReads == 0 || store.reads.Load() != firstReads {
		t.Fatalf("warm lookup capital=%+v err=%v, payload reads changed from %d to %d", capitalOn, err, firstReads, store.reads.Load())
	}
}

// wantSZ001330History 是下面档案记录解码后的完整股本历史；data 包的换手率测试用同一份数值。
var wantSZ001330History = ShareHistory{
	Through: "2026-10-23",
	Events: []ShareEvent{
		{Day: "2022-10-01", Float: 1_000_000, Total: 2_000_000},
		{Day: "2026-10-19", Float: 1_250_000, Total: 2_000_000},
		{Day: "2026-10-23", Float: 1_500_000, Total: 2_000_000},
	},
	Gaps: []ShareGap{{Start: "2026-10-20", End: sql.NullString{String: "2026-10-23", Valid: true}}},
}

// 只用能证实的生效股本：同日两笔变动连成一条链才采信，类别 11 起到下一次可证实变动前是缺口。
func TestShareArchiveDecodesOnlyProvenEffectiveFloatShares(t *testing.T) {
	records := [][]byte{
		tdxTestGBBQRecord(t, 0, "001330", 20221001, 5, 0, 0, 100, 200),
		tdxTestGBBQRecord(t, 1, "600000", 20221001, 5, 0, 0, 1000, 2000),
		tdxTestGBBQRecord(t, 0, "001330", 20261019, 2, 110, 200, 125, 200),
		tdxTestGBBQRecord(t, 0, "001330", 20261019, 2, 100, 200, 110, 200),
		tdxTestGBBQRecord(t, 0, "001330", 20261020, 11, 0, 0, 0, 0),
		tdxTestGBBQRecord(t, 0, "001330", 20261023, 6, 125, 200, 150, 200),
	}
	raw := make([]byte, 4)
	binary.LittleEndian.PutUint32(raw, uint32(len(records)))
	for _, record := range records {
		raw = append(raw, record...)
	}
	archive, err := unzipTDXOfficialFloatArchive(tdxTestGBBQZip(t, raw), "Fri, 23 Oct 2026 00:10:00 GMT")
	if err != nil || archive.Through != "2026-10-23" {
		t.Fatalf("decode source coverage: %#v, %v", archive, err)
	}
	history, err := archive.Stock("sz001330", archive.Through)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(history, wantSZ001330History) {
		t.Fatalf("history = %+v, want %+v", history, wantSZ001330History)
	}
	for _, test := range []struct {
		day   string
		float int64
	}{
		{"2022-09-30", 0}, {"2026-10-19", 1_250_000}, {"2026-10-20", 0},
		{"2026-10-22", 0}, {"2026-10-23", 1_500_000}, {"2026-10-26", 0},
	} {
		if got := history.On(test.day); got.Int64 != test.float || got.Valid != (test.float > 0) {
			t.Errorf("%s float shares = %v, want %d", test.day, got, test.float)
		}
	}
}

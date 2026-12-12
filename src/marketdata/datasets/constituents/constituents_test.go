package constituents

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
)

func buildMinimalXLSX(t *testing.T, rows [][]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	var sheet strings.Builder
	sheet.WriteString(`<?xml version="1.0" encoding="UTF-8"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>`)
	for rIdx, row := range rows {
		sheet.WriteString(`<row>`)
		for cIdx, val := range row {
			col := string(rune('A' + cIdx))
			sheet.WriteString(`<c r="` + col + `" t="inlineStr"><is><t>` + val + `</t></is></c>`)
		}
		_ = rIdx
		sheet.WriteString(`</row>`)
	}
	sheet.WriteString(`</sheetData></worksheet>`)
	w, err := zw.Create("xl/worksheets/sheet1.xml")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write([]byte(sheet.String()))
	_ = zw.Close()
	return buf.Bytes()
}

func buildMinimalBIFF8XLS(t *testing.T, rows [][]string) []byte {
	t.Helper()
	// Build SST strings + worksheet LABELSST records inside minimal OLE2 container.
	var sstStrings []string
	sstIndex := map[string]int{}
	addStr := func(s string) int {
		if idx, ok := sstIndex[s]; ok {
			return idx
		}
		idx := len(sstStrings)
		sstStrings = append(sstStrings, s)
		sstIndex[s] = idx
		return idx
	}
	for _, r := range rows {
		for _, c := range r {
			addStr(c)
		}
	}

	writeRec := func(buf *bytes.Buffer, rt uint16, data []byte) {
		_ = binary.Write(buf, binary.LittleEndian, rt)
		_ = binary.Write(buf, binary.LittleEndian, uint16(len(data)))
		buf.Write(data)
	}

	var globals bytes.Buffer
	writeRec(&globals, 0x0809, make([]byte, 16))
	var sstBuf bytes.Buffer
	_ = binary.Write(&sstBuf, binary.LittleEndian, uint32(len(sstStrings)))
	_ = binary.Write(&sstBuf, binary.LittleEndian, uint32(len(sstStrings)))
	for _, s := range sstStrings {
		runes := []rune(s)
		_ = binary.Write(&sstBuf, binary.LittleEndian, uint16(len(runes)))
		sstBuf.WriteByte(0x01) // UTF-16LE
		for _, r := range runes {
			_ = binary.Write(&sstBuf, binary.LittleEndian, uint16(r))
		}
	}
	writeRec(&globals, 0x00FC, sstBuf.Bytes())
	writeRec(&globals, 0x000A, nil)

	var sheet bytes.Buffer
	writeRec(&sheet, 0x0809, make([]byte, 16))
	for rIdx, r := range rows {
		for cIdx, v := range r {
			var cell [10]byte
			binary.LittleEndian.PutUint16(cell[0:2], uint16(rIdx))
			binary.LittleEndian.PutUint16(cell[2:4], uint16(cIdx))
			binary.LittleEndian.PutUint32(cell[6:10], uint32(sstIndex[v]))
			writeRec(&sheet, 0x00FD, cell[:])
		}
	}
	writeRec(&sheet, 0x000A, nil)

	wb := append(globals.Bytes(), sheet.Bytes()...)

	// Pack minimal OLE2 with 512-byte sectors:
	// sector 0 = directory, sector 1 = FAT, sector 2.. = Workbook
	const secSize = 512
	wbSectors := (len(wb) + secSize - 1) / secSize
	totalSectors := 2 + wbSectors
	out := make([]byte, (1+totalSectors)*secSize)

	// Header
	copy(out[0:8], []byte{0xd0, 0xcf, 0x11, 0xe0, 0xa1, 0xb1, 0x1a, 0xe1})
	binary.LittleEndian.PutUint16(out[30:32], 9) // 512 bytes
	binary.LittleEndian.PutUint32(out[44:48], 1) // 1 FAT sector
	binary.LittleEndian.PutUint32(out[48:52], 0) // dir at sector 0
	binary.LittleEndian.PutUint32(out[68:72], 0xFFFFFFFE)
	binary.LittleEndian.PutUint32(out[76:80], 1) // FAT at sector 1
	for i := 1; i < 109; i++ {
		binary.LittleEndian.PutUint32(out[76+i*4:80+i*4], 0xFFFFFFFF)
	}

	// Sector 0: Directory
	dirOff := secSize
	writeEntry := func(slot int, name string, etype byte, startSec int32, size uint32) {
		e := out[dirOff+slot*128 : dirOff+(slot+1)*128]
		runes := []rune(name)
		for i, r := range runes {
			binary.LittleEndian.PutUint16(e[i*2:i*2+2], uint16(r))
		}
		binary.LittleEndian.PutUint16(e[64:66], uint16((len(runes)+1)*2))
		e[66] = etype
		binary.LittleEndian.PutUint32(e[116:120], uint32(startSec))
		binary.LittleEndian.PutUint32(e[120:124], size)
	}
	writeEntry(0, "Root Entry", 5, -2, 0)
	writeEntry(1, "Workbook", 2, 2, uint32(len(wb)))

	// Sector 1: FAT
	fatOff := 2 * secSize
	setFAT := func(idx int, val int32) {
		binary.LittleEndian.PutUint32(out[fatOff+idx*4:fatOff+idx*4+4], uint32(val))
	}
	setFAT(0, -2) // dir EOC
	setFAT(1, -3) // FAT sector
	for i := 0; i < wbSectors; i++ {
		if i == wbSectors-1 {
			setFAT(2+i, -2)
		} else {
			setFAT(2+i, int32(2+i+1))
		}
	}

	// Sector 2..: Workbook bytes
	copy(out[3*secSize:], wb)
	return out
}

func TestConstituentsParseXLSAndXLSXAndMultiIndexMembership(t *testing.T) {
	defer sources.Use(resolve.NewMemStore())()
	csi300 := buildMinimalBIFF8XLS(t, [][]string{
		{"日期Date", "指数代码IndexCode", "成份券代码ConstituentCode", "成份券名称ConstituentName"},
		{"20261124", "000300", "300750", "宁德时代"},
		{"20261124", "000300", "600519", "贵州茅台"},
		{"20261124", "000300", "688981", "中芯国际"},
	})
	csi688 := buildMinimalBIFF8XLS(t, [][]string{
		{"日期Date", "指数代码IndexCode", "成份券代码ConstituentCode", "成份券名称ConstituentName"},
		{"20261124", "000688", "688981", "中芯国际"},
	})
	cni399 := buildMinimalXLSX(t, [][]string{
		{"日期", "样本代码", "样本简称", "权重（%）"},
		{"2026-11-24", "300750", "宁德时代", "14.95"},
	})

	clk := testkit.ResolveClock(testkit.At("2026-11-24 15:30"), testkit.Calendar{})
	r := NewResolver(clk, func(ctx context.Context, endpoint, referer string) ([]byte, error) {
		switch {
		case strings.Contains(endpoint, "000300"):
			return csi300, nil
		case strings.Contains(endpoint, "000688"):
			return csi688, nil
		case strings.Contains(endpoint, "399006"):
			return cni399, nil
		default:
			return csi300, nil
		}
	}, 0)
	defer Use(r)()

	snap, _ := Latest(context.Background())
	byCode := map[string][]string{}
	for _, row := range snap.Rows {
		byCode[row.Code] = row.Indexes
	}
	if len(byCode["sz300750"]) < 2 {
		t.Fatalf("expected sz300750 in multiple indexes (沪深300+创业板指), got %v", byCode["sz300750"])
	}
	if len(byCode["sh688981"]) < 2 {
		t.Fatalf("expected sh688981 in multiple indexes (沪深300+科创50), got %v", byCode["sh688981"])
	}
	// Synthetic files have < MinCount rows, so CoveredIndexes must NOT falsely mark any index complete!
	if len(snap.CoveredIndexes) != 0 {
		t.Fatalf("expected empty CoveredIndexes when rows < MinCount, got %v", snap.CoveredIndexes)
	}
}

func TestExcelSecurityBoundsAndCompatibility(t *testing.T) {
	// 1. XLSX extreme column ref (XFD1 = col 16383) must be rejected instead of allocating huge dense slices.
	var bombBuf bytes.Buffer
	zw := zip.NewWriter(&bombBuf)
	w, _ := zw.Create("xl/worksheets/sheet1.xml")
	_, _ = w.Write([]byte(`<?xml version="1.0"?><worksheet><sheetData><row><c r="XFD1" t="inlineStr"><is><t>600519</t></is></c></row></sheetData></worksheet>`))
	_ = zw.Close()
	if _, err := parseXLSXRows(bombBuf.Bytes()); err == nil {
		t.Fatalf("expected error for extreme XLSX column ref XFD1")
	}

	// 2. XLSX workbook.xml + workbook.xml.rels resolving non-sheet1 worksheet path
	var relBuf bytes.Buffer
	zw2 := zip.NewWriter(&relBuf)
	w1, _ := zw2.Create("xl/workbook.xml")
	_, _ = w1.Write([]byte(`<?xml version="1.0"?><workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="Data" sheetId="1" r:id="rId7"/></sheets></workbook>`))
	w2, _ := zw2.Create("xl/_rels/workbook.xml.rels")
	_, _ = w2.Write([]byte(`<?xml version="1.0"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId7" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/custom_sheet.xml"/></Relationships>`))
	w3, _ := zw2.Create("xl/worksheets/custom_sheet.xml")
	_, _ = w3.Write([]byte(`<?xml version="1.0"?><worksheet><sheetData><row><c r="A1" t="inlineStr"><is><t>样本代码</t></is></c></row><row><c r="A2" t="inlineStr"><is><t>300750</t></is></c></row></sheetData></worksheet>`))
	_ = zw2.Close()
	rows, err := parseXLSXRows(relBuf.Bytes())
	if err != nil || len(rows) != 2 || rows[1][0] != "300750" {
		t.Fatalf("expected workbook.xml.rels sheet resolution to parse 300750, got rows=%v err=%v", rows, err)
	}

	// 3. BIFF8 malicious huge SST uniqueCount must fail fast without OOM
	var badSST [12]byte
	binary.LittleEndian.PutUint32(badSST[0:4], 100000000)
	binary.LittleEndian.PutUint32(badSST[4:8], 0x7FFFFFFF)
	if _, err := parseBIFF8SST([][]byte{badSST[:]}); err == nil {
		t.Fatalf("expected error for oversized BIFF8 SST uniqueCount")
	}

	// 4. OLE2 DIFAT cycle must be rejected cleanly
	ole := make([]byte, 3*512)
	copy(ole[0:8], []byte{0xd0, 0xcf, 0x11, 0xe0, 0xa1, 0xb1, 0x1a, 0xe1})
	binary.LittleEndian.PutUint16(ole[30:32], 9)
	binary.LittleEndian.PutUint32(ole[68:72], 0) // firstDifatSec = 0
	binary.LittleEndian.PutUint32(ole[72:76], 2) // numDifatSecs = 2
	for i := 0; i < 127; i++ {
		binary.LittleEndian.PutUint32(ole[512+i*4:512+i*4+4], 0xFFFFFFFF)
	}
	binary.LittleEndian.PutUint32(ole[512+127*4:512+128*4], 0) // self-cycle to sector 0
	if _, err := extractOLE2Workbook(ole); err == nil {
		t.Fatalf("expected OLE2 DIFAT cycle error")
	}

	// 5. BIFF8 numeric cells (NUMBER + RK) + MiniFAT small Workbook stream
	xlsNum := buildNumericMiniFATXLS(t)
	numRows, err := parseBIFF8Rows(xlsNum)
	if err != nil || len(numRows) != 3 {
		t.Fatalf("expected MiniFAT numeric XLS to parse 3 rows, got rows=%v err=%v", numRows, err)
	}
	codes, err := parseIndexMembers(IndexDef{Code: "000300", Label: "沪深300", Provider: "csi"}, xlsNum)
	if err != nil || len(codes) != 2 || codes[0] != "sh600519" || codes[1] != "sz000001" {
		t.Fatalf("expected numeric codes [sh600519 sz000001], got codes=%v err=%v", codes, err)
	}

	// 6. LatestStored(ctx, historicalDate) must NOT return a newer snapshot!
	store := resolve.NewMemStore()
	defer sources.Use(store)()
	clk := testkit.ResolveClock(testkit.At("2026-11-24 16:00"), testkit.Calendar{})
	defer Use(NewResolver(clk, nil, 0))()
	testkit.Put(t, store, resolve.Key{Dataset: DatasetID, Date: "2026-11-24"}, Snapshot{
		AsOf: "2026-11-24", Provider: SourceOfficial,
		CoveredIndexes: []string{"沪深300"},
		Rows:           []Row{{Code: "sh600519", Indexes: []string{"沪深300"}}},
	}, SourceOfficial, Basis)
	if _, ok := LatestStored(context.Background(), "2026-11-20"); ok {
		t.Fatalf("LatestStored(2026-11-20) must NOT return 2026-11-24 snapshot")
	}

	// 7. B6 regression: streaming XLSX decoder enforces maxExcelRows BEFORE allocating full table
	var manyRows strings.Builder
	manyRows.WriteString(`<?xml version="1.0"?><worksheet><sheetData>`)
	for i := 0; i <= maxExcelRows; i++ {
		manyRows.WriteString(`<row><c r="A1" t="inlineStr"><is><t>1</t></is></c></row>`)
	}
	manyRows.WriteString(`</sheetData></worksheet>`)
	if _, err := streamParseXLSXSheet([]byte(manyRows.String()), nil); err == nil {
		t.Fatalf("B6 regression: expected streaming XLSX parser to reject > %d rows", maxExcelRows)
	}
}

func buildNumericMiniFATXLS(t *testing.T) []byte {
	t.Helper()
	writeRec := func(buf *bytes.Buffer, rt uint16, data []byte) {
		_ = binary.Write(buf, binary.LittleEndian, rt)
		_ = binary.Write(buf, binary.LittleEndian, uint16(len(data)))
		buf.Write(data)
	}
	var wb bytes.Buffer
	writeRec(&wb, 0x0809, make([]byte, 16))
	writeRec(&wb, 0x000A, nil)
	writeRec(&wb, 0x0809, make([]byte, 16))
	header := "ConstituentCode"
	var lbl bytes.Buffer
	_ = binary.Write(&lbl, binary.LittleEndian, uint16(0))
	_ = binary.Write(&lbl, binary.LittleEndian, uint16(0))
	_ = binary.Write(&lbl, binary.LittleEndian, uint16(0))
	_ = binary.Write(&lbl, binary.LittleEndian, uint16(len(header)))
	lbl.WriteByte(0x00)
	lbl.WriteString(header)
	writeRec(&wb, 0x0204, lbl.Bytes())
	var num [14]byte
	binary.LittleEndian.PutUint16(num[0:2], 1)
	binary.LittleEndian.PutUint16(num[2:4], 0)
	binary.LittleEndian.PutUint64(num[6:14], math.Float64bits(600519)) // float64(600519)
	writeRec(&wb, 0x0203, num[:])
	var rk [10]byte
	binary.LittleEndian.PutUint16(rk[0:2], 2)
	binary.LittleEndian.PutUint16(rk[2:4], 0)
	binary.LittleEndian.PutUint32(rk[6:10], (1<<2)|0x02) // integer 1 -> 000001
	writeRec(&wb, 0x027E, rk[:])
	writeRec(&wb, 0x000A, nil)

	wbBytes := wb.Bytes()
	const secSize = 512
	const miniSecSize = 64
	miniSecs := (len(wbBytes) + miniSecSize - 1) / miniSecSize
	out := make([]byte, 5*secSize)
	copy(out[0:8], []byte{0xd0, 0xcf, 0x11, 0xe0, 0xa1, 0xb1, 0x1a, 0xe1})
	binary.LittleEndian.PutUint16(out[30:32], 9)
	binary.LittleEndian.PutUint16(out[32:34], 6)
	binary.LittleEndian.PutUint32(out[44:48], 1)
	binary.LittleEndian.PutUint32(out[48:52], 0)
	binary.LittleEndian.PutUint32(out[56:60], 4096)
	binary.LittleEndian.PutUint32(out[60:64], 2)
	binary.LittleEndian.PutUint32(out[64:68], 1)
	binary.LittleEndian.PutUint32(out[68:72], 0xFFFFFFFE)
	binary.LittleEndian.PutUint32(out[76:80], 1)
	for i := 1; i < 109; i++ {
		binary.LittleEndian.PutUint32(out[76+i*4:80+i*4], 0xFFFFFFFF)
	}
	dirOff := secSize
	writeEntry := func(slot int, name string, etype byte, startSec int32, size uint32) {
		e := out[dirOff+slot*128 : dirOff+(slot+1)*128]
		runes := []rune(name)
		for i, r := range runes {
			binary.LittleEndian.PutUint16(e[i*2:i*2+2], uint16(r))
		}
		binary.LittleEndian.PutUint16(e[64:66], uint16((len(runes)+1)*2))
		e[66] = etype
		binary.LittleEndian.PutUint32(e[116:120], uint32(startSec))
		binary.LittleEndian.PutUint32(e[120:124], size)
	}
	writeEntry(0, "Root Entry", 5, 3, uint32(miniSecs*miniSecSize))
	writeEntry(1, "Workbook", 2, 0, uint32(len(wbBytes)))
	fatOff := 2 * secSize
	setFAT := func(idx int, val int32) {
		binary.LittleEndian.PutUint32(out[fatOff+idx*4:fatOff+idx*4+4], uint32(val))
	}
	setFAT(0, -2)
	setFAT(1, -3)
	setFAT(2, -2)
	setFAT(3, -2)
	miniFatOff := 3 * secSize
	for i := 0; i < miniSecs; i++ {
		next := int32(-2)
		if i < miniSecs-1 {
			next = int32(i + 1)
		}
		binary.LittleEndian.PutUint32(out[miniFatOff+i*4:miniFatOff+i*4+4], uint32(next))
	}
	copy(out[4*secSize:], wbBytes)
	return out
}

func TestConstituentsLatestSessionWorkbookFormatAndCoverage(t *testing.T) {
	t.Cleanup(sources.Use(resolve.NewMemStore()))
	cniRows := [][]string{{"创业板指数样本"}, {"日期", "样本　代码", "样本简称"}}
	for i := range 100 {
		cniRows = append(cniRows, []string{"2026-11-24", fmt.Sprintf("%06d", 300750+i), "标的"})
	}
	cni := buildMinimalXLSX(t, cniRows)
	csiRows := [][]string{{"日期Date", "指数代码IndexCode", "成份券代码ConstituentCode"}}
	for i := range 300 {
		csiRows = append(csiRows, []string{"20261124", "000300", fmt.Sprintf("%06d", 600000+i)})
	}
	// Official attachments can be re-encoded without changing the .xls URL.
	csi := buildMinimalXLSX(t, csiRows)
	clk := testkit.ResolveClock(testkit.At("2026-11-25 00:01"), testkit.Calendar{})
	r := NewResolver(clk, func(_ context.Context, endpoint, _ string) ([]byte, error) {
		switch {
		case strings.Contains(endpoint, "000300cons.xls"):
			return csi, nil
		case strings.Contains(endpoint, "399006"):
			return cni, nil
		default:
			return nil, fmt.Errorf("missing test download")
		}
	}, 0)
	env := r.Resolve(t.Context(), resolve.Key{Date: "2026-11-24"})
	if env.Value.AsOf != "2026-11-24" || len(env.Value.Rows) != 400 || len(env.Value.CoveredIndexes) != 2 ||
		env.Value.IndexCounts["沪深300"] != 300 || env.Value.IndexCounts["创业板指"] != 100 {
		t.Fatalf("constituents status=%s counts=%v issues=%+v", env.Status, env.Value.IndexCounts, env.Issues)
	}
	if _, err := parseIndexMembers(TrackedIndexes[1], csi); err == nil {
		t.Fatal("沪深300 membership accepted for 中证500")
	}
}

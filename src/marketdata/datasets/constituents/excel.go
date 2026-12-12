package constituents

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"path"
	"strconv"
	"strings"
	"unicode/utf16"
)

const (
	maxXLSXUncompressedBytes = 16 << 20 // 16 MiB per XML entry
	maxBIFF8StreamBytes      = 16 << 20 // 16 MiB max OLE2 stream
	maxExcelRows             = 20000    // CSI/CNI index files are <= 2,000 rows
	maxExcelCols             = 128      // Reject sparse extreme column refs like XFD1
	maxExcelCells            = 500000
	maxBIFF8SSTCount         = 200000
)

func readZipFileBounded(f *zip.File, limit int64) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	b, err := io.ReadAll(io.LimitReader(rc, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, fmt.Errorf("xlsx entry %q exceeds %d bytes uncompressed limit", f.Name, limit)
	}
	return b, nil
}

// parseXLSXRows extracts cell strings from the first worksheet of an OOXML .xlsx file
// using only the Go standard library (resolves workbook.xml -> workbook.xml.rels target,
// enforces decompression/dimension limits, supports inlineStr, sharedStrings, and raw values).
func parseXLSXRows(raw []byte) ([][]string, error) {
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return nil, fmt.Errorf("invalid xlsx zip: %w", err)
	}
	filesByPath := make(map[string]*zip.File, len(zr.File))
	for _, f := range zr.File {
		norm := strings.ToLower(strings.TrimPrefix(path.Clean(strings.ReplaceAll(f.Name, "\\", "/")), "/"))
		filesByPath[norm] = f
	}

	var shared []string
	if f, ok := filesByPath["xl/sharedstrings.xml"]; ok {
		b, err := readZipFileBounded(f, maxXLSXUncompressedBytes)
		if err != nil {
			return nil, err
		}
		shared, err = parseXLSXSharedStrings(b)
		if err != nil {
			return nil, err
		}
	}

	sheetPath, err := resolveFirstXLSXSheetPath(filesByPath)
	if err != nil {
		return nil, err
	}
	sheetFile, ok := filesByPath[sheetPath]
	if !ok {
		return nil, fmt.Errorf("xlsx missing worksheet %q", sheetPath)
	}
	sheetData, err := readZipFileBounded(sheetFile, maxXLSXUncompressedBytes)
	if err != nil {
		return nil, err
	}
	return streamParseXLSXSheet(sheetData, shared)
}

// streamParseXLSXSheet streams worksheet XML token-by-token so row, column, and cell bounds
// are enforced BEFORE allocating row slices (prevents memory amplification inside compressed XML).
func streamParseXLSXSheet(sheetData []byte, shared []string) ([][]string, error) {
	dec := xml.NewDecoder(bytes.NewReader(sheetData))
	out := make([][]string, 0, 128)
	totalCells := 0

	var (
		inSheetData bool
		inRow       bool
		inCell      bool
		inV         bool
		inIS        bool
		inT         bool
		rowCells    map[int]string
		rowMaxCol   int
		cellIdxInR  int
		cellCol     int
		cellType    string
		cellV       strings.Builder
		cellIS      strings.Builder
	)

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("decode xlsx worksheet: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "sheetData":
				inSheetData = true
			case "row":
				if !inSheetData {
					continue
				}
				if len(out) >= maxExcelRows {
					return nil, fmt.Errorf("xlsx row count exceeds limit %d", maxExcelRows)
				}
				inRow = true
				rowCells = make(map[int]string, 16)
				rowMaxCol = -1
				cellIdxInR = 0
			case "c":
				if !inRow {
					continue
				}
				totalCells++
				if totalCells > maxExcelCells {
					return nil, fmt.Errorf("xlsx total cells exceeds limit %d", maxExcelCells)
				}
				inCell = true
				cellType = ""
				var ref string
				for _, attr := range t.Attr {
					switch attr.Name.Local {
					case "r":
						ref = attr.Value
					case "t":
						cellType = attr.Value
					}
				}
				col := xlsxColIndex(ref)
				if col < 0 {
					col = cellIdxInR
				}
				if col >= maxExcelCols {
					return nil, fmt.Errorf("xlsx cell ref %q column %d exceeds limit %d", ref, col, maxExcelCols)
				}
				cellCol = col
				cellIdxInR++
				cellV.Reset()
				cellIS.Reset()
			case "v":
				if inCell {
					inV = true
				}
			case "is":
				if inCell {
					inIS = true
				}
			case "t":
				if inIS {
					inT = true
				}
			}
		case xml.CharData:
			if inV {
				cellV.Write(t)
			} else if inT {
				cellIS.Write(t)
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "sheetData":
				inSheetData = false
			case "t":
				inT = false
			case "is":
				inIS = false
			case "v":
				inV = false
			case "c":
				if inCell {
					var text string
					switch cellType {
					case "inlineStr":
						text = cellIS.String()
					case "s":
						if i, err := strconv.Atoi(strings.TrimSpace(cellV.String())); err == nil && i >= 0 && i < len(shared) {
							text = shared[i]
						}
					default:
						text = cellV.String()
					}
					rowCells[cellCol] = strings.TrimSpace(text)
					if cellCol > rowMaxCol {
						rowMaxCol = cellCol
					}
					inCell = false
				}
			case "row":
				if inRow {
					if rowMaxCol >= 0 {
						row := make([]string, rowMaxCol+1)
						for col, v := range rowCells {
							row[col] = v
						}
						out = append(out, row)
					}
					inRow = false
					rowCells = nil
				}
			}
		}
	}
	return out, nil
}

func resolveFirstXLSXSheetPath(filesByPath map[string]*zip.File) (string, error) {
	wbFile, hasWB := filesByPath["xl/workbook.xml"]
	relsFile, hasRels := filesByPath["xl/_rels/workbook.xml.rels"]
	if hasWB && hasRels {
		wbBytes, err := readZipFileBounded(wbFile, maxXLSXUncompressedBytes)
		if err != nil {
			return "", err
		}
		relsBytes, err := readZipFileBounded(relsFile, maxXLSXUncompressedBytes)
		if err != nil {
			return "", err
		}
		type wbSheet struct {
			RID string `xml:"http://schemas.openxmlformats.org/officeDocument/2006/relationships id,attr"`
		}
		type wbDoc struct {
			Sheets []wbSheet `xml:"sheets>sheet"`
		}
		type relEntry struct {
			ID     string `xml:"Id,attr"`
			Target string `xml:"Target,attr"`
		}
		type relsDoc struct {
			Rels []relEntry `xml:"Relationship"`
		}
		var wb wbDoc
		var rels relsDoc
		if err := xml.Unmarshal(wbBytes, &wb); err == nil && len(wb.Sheets) > 0 && wb.Sheets[0].RID != "" {
			if err := xml.Unmarshal(relsBytes, &rels); err == nil {
				for _, rel := range rels.Rels {
					if rel.ID == wb.Sheets[0].RID && rel.Target != "" {
						target := strings.ReplaceAll(rel.Target, "\\", "/")
						var joined string
						if strings.HasPrefix(target, "/") {
							joined = strings.TrimPrefix(path.Clean(target), "/")
						} else {
							joined = strings.TrimPrefix(path.Clean(path.Join("xl", target)), "/")
						}
						return strings.ToLower(joined), nil
					}
				}
			}
		}
	}
	return "xl/worksheets/sheet1.xml", nil
}

func parseXLSXSharedStrings(raw []byte) ([]string, error) {
	dec := xml.NewDecoder(bytes.NewReader(raw))
	out := make([]string, 0, 128)
	totalChars := 0
	var (
		inSI bool
		inT  bool
		cur  strings.Builder
	)
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("decode xlsx sharedStrings: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "si":
				if len(out) >= maxBIFF8SSTCount {
					return nil, fmt.Errorf("xlsx sharedStrings count exceeds limit %d", maxBIFF8SSTCount)
				}
				inSI = true
				cur.Reset()
			case "t":
				if inSI {
					inT = true
				}
			}
		case xml.CharData:
			if inT {
				totalChars += len(t)
				if totalChars > maxXLSXUncompressedBytes {
					return nil, fmt.Errorf("xlsx sharedStrings total text exceeds %d bytes", maxXLSXUncompressedBytes)
				}
				cur.Write(t)
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "t":
				inT = false
			case "si":
				if inSI {
					out = append(out, cur.String())
					inSI = false
				}
			}
		}
	}
	return out, nil
}

func xlsxColIndex(ref string) int {
	col := 0
	found := false
	for i := 0; i < len(ref); i++ {
		ch := ref[i]
		if ch >= 'A' && ch <= 'Z' {
			col = col*26 + int(ch-'A'+1)
			found = true
		} else if ch >= 'a' && ch <= 'z' {
			col = col*26 + int(ch-'a'+1)
			found = true
		} else {
			break
		}
		if col > maxExcelCols+1 {
			return maxExcelCols
		}
	}
	if !found {
		return -1
	}
	return col - 1
}

// parseBIFF8Rows extracts string and numeric cells from the first worksheet of a standard
// OLE2/CFBF BIFF8 .xls workbook (CSI official constituent files). Supports FAT and MiniFAT streams.
func parseBIFF8Rows(raw []byte) ([][]string, error) {
	wb, err := extractOLE2Workbook(raw)
	if err != nil {
		return nil, err
	}
	var sst []string
	var sheetOffsets []int
	pos := 0
	for pos+4 <= len(wb) {
		recType := binary.LittleEndian.Uint16(wb[pos : pos+2])
		recLen := int(binary.LittleEndian.Uint16(wb[pos+2 : pos+4]))
		pos += 4
		if pos+recLen > len(wb) {
			break
		}
		recData := wb[pos : pos+recLen]
		pos += recLen

		switch recType {
		case 0x0085: // BOUNDSHEET
			if len(recData) >= 4 {
				sheetOffsets = append(sheetOffsets, int(binary.LittleEndian.Uint32(recData[0:4])))
			}
		case 0x00FC: // SST (+ optional CONTINUE records)
			chunks := [][]byte{recData}
			for pos+4 <= len(wb) {
				nextType := binary.LittleEndian.Uint16(wb[pos : pos+2])
				nextLen := int(binary.LittleEndian.Uint16(wb[pos+2 : pos+4]))
				if nextType != 0x003C || pos+4+nextLen > len(wb) {
					break
				}
				chunks = append(chunks, wb[pos+4:pos+4+nextLen])
				pos += 4 + nextLen
			}
			sst, err = parseBIFF8SST(chunks)
			if err != nil {
				return nil, err
			}
		case 0x000A: // EOF of workbook globals
			goto parseSheet
		}
	}

parseSheet:
	start := pos
	if len(sheetOffsets) > 0 && sheetOffsets[0] >= 0 && sheetOffsets[0] < len(wb) {
		start = sheetOffsets[0]
	}
	cells := map[int]map[int]string{}
	maxRow, maxCol := -1, -1
	cellCount := 0
	setCell := func(r, c int, v string) error {
		if r < 0 || r >= maxExcelRows || c < 0 || c >= maxExcelCols {
			return fmt.Errorf("xls cell (%d,%d) exceeds limits (%d,%d)", r, c, maxExcelRows, maxExcelCols)
		}
		cellCount++
		if cellCount > maxExcelCells {
			return fmt.Errorf("xls cell count exceeds limit %d", maxExcelCells)
		}
		if cells[r] == nil {
			cells[r] = map[int]string{}
		}
		cells[r][c] = strings.TrimSpace(v)
		if r > maxRow {
			maxRow = r
		}
		if c > maxCol {
			maxCol = c
		}
		return nil
	}

	pos = start
	for pos+4 <= len(wb) {
		recType := binary.LittleEndian.Uint16(wb[pos : pos+2])
		recLen := int(binary.LittleEndian.Uint16(wb[pos+2 : pos+4]))
		pos += 4
		if pos+recLen > len(wb) {
			break
		}
		d := wb[pos : pos+recLen]
		pos += recLen
		switch recType {
		case 0x00FD: // LABELSST
			if len(d) >= 10 {
				r := int(binary.LittleEndian.Uint16(d[0:2]))
				c := int(binary.LittleEndian.Uint16(d[2:4]))
				idx := int(binary.LittleEndian.Uint32(d[6:10]))
				if idx >= 0 && idx < len(sst) {
					if err := setCell(r, c, sst[idx]); err != nil {
						return nil, err
					}
				}
			}
		case 0x0204: // LABEL
			if len(d) >= 9 {
				r := int(binary.LittleEndian.Uint16(d[0:2]))
				c := int(binary.LittleEndian.Uint16(d[2:4]))
				cch := int(binary.LittleEndian.Uint16(d[6:8]))
				flags := d[8]
				s, decErr := decodeBIFF8StringSimple(d[9:], cch, flags&0x01 != 0)
				if decErr == nil {
					if err := setCell(r, c, s); err != nil {
						return nil, err
					}
				}
			}
		case 0x0203: // NUMBER (IEEE-754 float64)
			if len(d) >= 14 {
				r := int(binary.LittleEndian.Uint16(d[0:2]))
				c := int(binary.LittleEndian.Uint16(d[2:4]))
				val := math.Float64frombits(binary.LittleEndian.Uint64(d[6:14]))
				if err := setCell(r, c, formatBIFFNumber(val)); err != nil {
					return nil, err
				}
			}
		case 0x027E: // RK
			if len(d) >= 10 {
				r := int(binary.LittleEndian.Uint16(d[0:2]))
				c := int(binary.LittleEndian.Uint16(d[2:4]))
				val := decodeBIFFRK(binary.LittleEndian.Uint32(d[6:10]))
				if err := setCell(r, c, formatBIFFNumber(val)); err != nil {
					return nil, err
				}
			}
		case 0x00BD: // MULRK
			if len(d) >= 12 {
				r := int(binary.LittleEndian.Uint16(d[0:2]))
				colFirst := int(binary.LittleEndian.Uint16(d[2:4]))
				colLast := int(binary.LittleEndian.Uint16(d[len(d)-2:]))
				count := colLast - colFirst + 1
				if count > 0 && 4+count*6+2 <= len(d) {
					for i := 0; i < count; i++ {
						rk := binary.LittleEndian.Uint32(d[4+i*6+2 : 4+i*6+6])
						if err := setCell(r, colFirst+i, formatBIFFNumber(decodeBIFFRK(rk))); err != nil {
							return nil, err
						}
					}
				}
			}
		case 0x000A: // EOF
			goto doneSheet
		}
	}

doneSheet:
	if maxRow < 0 || maxCol < 0 {
		return nil, fmt.Errorf("xls worksheet contains no readable cells")
	}
	rows := make([][]string, 0, maxRow+1)
	for r := 0; r <= maxRow; r++ {
		cm := cells[r]
		if len(cm) == 0 {
			continue
		}
		row := make([]string, maxCol+1)
		for c, v := range cm {
			row[c] = v
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func decodeBIFFRK(rk uint32) float64 {
	var v float64
	if rk&0x02 != 0 {
		v = float64(int32(rk) >> 2)
	} else {
		bits := uint64(rk&0xFFFFFFFC) << 32
		v = math.Float64frombits(bits)
	}
	if rk&0x01 != 0 {
		v /= 100.0
	}
	return v
}

func formatBIFFNumber(v float64) string {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return ""
	}
	if math.Abs(v) < 1e15 && math.Trunc(v) == v {
		return strconv.FormatInt(int64(v), 10)
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

func extractOLE2Workbook(raw []byte) ([]byte, error) {
	oleMagic := []byte{0xd0, 0xcf, 0x11, 0xe0, 0xa1, 0xb1, 0x1a, 0xe1}
	if len(raw) < 512 || !bytes.Equal(raw[:8], oleMagic) {
		return nil, fmt.Errorf("not an OLE2 xls container")
	}
	secShift := binary.LittleEndian.Uint16(raw[30:32])
	if secShift < 9 || secShift > 12 {
		return nil, fmt.Errorf("unsupported OLE2 sector shift %d", secShift)
	}
	secSize := 1 << secShift
	if len(raw) < secSize {
		return nil, fmt.Errorf("truncated OLE2 header")
	}
	totalSectors := (len(raw) - secSize) / secSize
	if totalSectors <= 0 {
		return nil, fmt.Errorf("OLE2 container has no sectors")
	}

	miniSecShift := binary.LittleEndian.Uint16(raw[32:34])
	miniSecSize := 64
	if miniSecShift >= 4 && miniSecShift <= secShift {
		miniSecSize = 1 << miniSecShift
	}
	firstDirSec := int32(binary.LittleEndian.Uint32(raw[48:52]))
	miniCutoff := int(binary.LittleEndian.Uint32(raw[56:60]))
	if miniCutoff <= 0 {
		miniCutoff = 4096
	}
	firstMiniFatSec := int32(binary.LittleEndian.Uint32(raw[60:64]))
	firstDifatSec := int32(binary.LittleEndian.Uint32(raw[68:72]))
	numDifatSecs := int(binary.LittleEndian.Uint32(raw[72:76]))
	if numDifatSecs < 0 || numDifatSecs > totalSectors {
		return nil, fmt.Errorf("OLE2 DIFAT sector count %d exceeds physical sectors %d", numDifatSecs, totalSectors)
	}

	sectorSlice := func(sec int32) ([]byte, error) {
		if sec < 0 || int(sec) >= totalSectors {
			return nil, fmt.Errorf("sector %d out of range [0,%d)", sec, totalSectors)
		}
		off := (int(sec) + 1) * secSize
		if off < 0 || off+secSize > len(raw) {
			return nil, fmt.Errorf("sector %d out of range", sec)
		}
		return raw[off : off+secSize], nil
	}

	// Collect FAT sector IDs from header DIFAT (109 entries) + optional DIFAT chain, rejecting cycles/duplicates.
	var fatSecs []int32
	seenFat := make(map[int32]bool)
	addFatSec := func(v int32) error {
		if v < 0 {
			return nil
		}
		if int(v) >= totalSectors {
			return fmt.Errorf("OLE2 FAT sector %d out of range [0,%d)", v, totalSectors)
		}
		if seenFat[v] {
			return fmt.Errorf("OLE2 duplicate FAT sector %d", v)
		}
		seenFat[v] = true
		fatSecs = append(fatSecs, v)
		return nil
	}
	for i := 0; i < 109; i++ {
		v := int32(binary.LittleEndian.Uint32(raw[76+i*4 : 80+i*4]))
		if err := addFatSec(v); err != nil {
			return nil, err
		}
	}
	curDifat := firstDifatSec
	seenDifat := make(map[int32]bool)
	for step := 0; step < numDifatSecs && curDifat >= 0; step++ {
		if seenDifat[curDifat] {
			return nil, fmt.Errorf("OLE2 DIFAT cycle at sector %d", curDifat)
		}
		seenDifat[curDifat] = true
		buf, err := sectorSlice(curDifat)
		if err != nil {
			return nil, err
		}
		entries := secSize/4 - 1
		for i := 0; i < entries; i++ {
			v := int32(binary.LittleEndian.Uint32(buf[i*4 : i*4+4]))
			if err := addFatSec(v); err != nil {
				return nil, err
			}
		}
		curDifat = int32(binary.LittleEndian.Uint32(buf[entries*4 : entries*4+4]))
	}
	if len(fatSecs) == 0 {
		return nil, fmt.Errorf("OLE2 missing FAT sectors")
	}

	// Assemble FAT table (bounded by physical sectors).
	fat := make([]int32, 0, len(fatSecs)*(secSize/4))
	for _, fs := range fatSecs {
		buf, err := sectorSlice(fs)
		if err != nil {
			return nil, err
		}
		for i := 0; i < secSize/4; i++ {
			fat = append(fat, int32(binary.LittleEndian.Uint32(buf[i*4:i*4+4])))
		}
	}

	readChain := func(start int32, limit int) ([]byte, error) {
		if limit > maxBIFF8StreamBytes {
			return nil, fmt.Errorf("OLE2 stream size %d exceeds limit %d", limit, maxBIFF8StreamBytes)
		}
		var out bytes.Buffer
		cur := start
		seen := make(map[int32]bool)
		for cur >= 0 {
			if int(cur) >= len(fat) || int(cur) >= totalSectors {
				return nil, fmt.Errorf("OLE2 FAT sector %d out of range", cur)
			}
			if seen[cur] {
				return nil, fmt.Errorf("OLE2 FAT cycle detected at sector %d", cur)
			}
			seen[cur] = true
			buf, err := sectorSlice(cur)
			if err != nil {
				return nil, err
			}
			if out.Len()+len(buf) > maxBIFF8StreamBytes && (limit <= 0 || limit > maxBIFF8StreamBytes) {
				return nil, fmt.Errorf("OLE2 stream exceeds %d bytes limit", maxBIFF8StreamBytes)
			}
			out.Write(buf)
			if limit > 0 && out.Len() >= limit {
				break
			}
			cur = fat[cur]
		}
		b := out.Bytes()
		if limit > 0 && len(b) > limit {
			b = b[:limit]
		}
		return b, nil
	}

	dirBytes, err := readChain(firstDirSec, 0)
	if err != nil {
		return nil, err
	}

	var (
		rootStartSec int32 = -1
		rootSize     int
		wbFound      bool
		wbStartSec   int32
		wbSize       int
	)
	for off := 0; off+128 <= len(dirBytes); off += 128 {
		e := dirBytes[off : off+128]
		nlen := int(binary.LittleEndian.Uint16(e[64:66]))
		etype := e[66]
		if etype == 5 && rootStartSec < 0 { // Root Storage Entry holds the MiniStream
			rootStartSec = int32(binary.LittleEndian.Uint32(e[116:120]))
			rootSize = int(binary.LittleEndian.Uint32(e[120:124]))
			continue
		}
		if etype != 2 || nlen < 2 || nlen > 64 {
			continue
		}
		name := decodeUTF16LE(e[:nlen-2])
		if strings.EqualFold(name, "Workbook") || strings.EqualFold(name, "Book") {
			wbFound = true
			wbStartSec = int32(binary.LittleEndian.Uint32(e[116:120]))
			wbSize = int(binary.LittleEndian.Uint32(e[120:124]))
			break
		}
	}
	if !wbFound {
		return nil, fmt.Errorf("OLE2 container missing Workbook stream")
	}
	if wbSize > maxBIFF8StreamBytes {
		return nil, fmt.Errorf("OLE2 Workbook size %d exceeds limit %d", wbSize, maxBIFF8StreamBytes)
	}

	// MS-CFB: streams smaller than miniCutoff are stored in the Root Entry's MiniStream via MiniFAT.
	if wbSize > 0 && wbSize < miniCutoff && firstMiniFatSec >= 0 && rootStartSec >= 0 && rootSize > 0 {
		miniFatBytes, err := readChain(firstMiniFatSec, 0)
		if err != nil {
			return nil, fmt.Errorf("read OLE2 MiniFAT: %w", err)
		}
		miniStream, err := readChain(rootStartSec, rootSize)
		if err != nil {
			return nil, fmt.Errorf("read OLE2 MiniStream: %w", err)
		}
		miniFat := make([]int32, len(miniFatBytes)/4)
		for i := range miniFat {
			miniFat[i] = int32(binary.LittleEndian.Uint32(miniFatBytes[i*4 : i*4+4]))
		}
		totalMiniSecs := len(miniStream) / miniSecSize
		var out bytes.Buffer
		cur := wbStartSec
		seen := make(map[int32]bool)
		for cur >= 0 {
			if int(cur) >= len(miniFat) || int(cur) >= totalMiniSecs {
				return nil, fmt.Errorf("OLE2 MiniFAT sector %d out of range", cur)
			}
			if seen[cur] {
				return nil, fmt.Errorf("OLE2 MiniFAT cycle detected at sector %d", cur)
			}
			seen[cur] = true
			off := int(cur) * miniSecSize
			out.Write(miniStream[off : off+miniSecSize])
			if out.Len() >= wbSize {
				break
			}
			cur = miniFat[cur]
		}
		b := out.Bytes()
		if len(b) > wbSize {
			b = b[:wbSize]
		}
		return b, nil
	}

	return readChain(wbStartSec, wbSize)
}

type biffStreamReader struct {
	chunks [][]byte
	ci     int
	off    int
}

func (r *biffStreamReader) readBytes(n int) ([]byte, error) {
	if n < 0 || n > maxBIFF8StreamBytes {
		return nil, fmt.Errorf("BIFF8 read length %d out of bounds", n)
	}
	out := make([]byte, 0, n)
	for len(out) < n {
		if r.ci >= len(r.chunks) {
			return nil, io.ErrUnexpectedEOF
		}
		avail := len(r.chunks[r.ci]) - r.off
		if avail == 0 {
			r.ci++
			r.off = 0
			continue
		}
		take := min(n-len(out), avail)
		out = append(out, r.chunks[r.ci][r.off:r.off+take]...)
		r.off += take
	}
	return out, nil
}

func (r *biffStreamReader) skipBytes(n int) error {
	if n < 0 {
		return fmt.Errorf("BIFF8 negative skip %d", n)
	}
	for n > 0 {
		if r.ci >= len(r.chunks) {
			return io.ErrUnexpectedEOF
		}
		avail := len(r.chunks[r.ci]) - r.off
		if avail == 0 {
			r.ci++
			r.off = 0
			continue
		}
		take := min(n, avail)
		r.off += take
		n -= take
	}
	return nil
}

func (r *biffStreamReader) readSSTString() (string, error) {
	hdr, err := r.readBytes(3)
	if err != nil {
		return "", err
	}
	cch := int(binary.LittleEndian.Uint16(hdr[0:2]))
	flags := hdr[2]
	highByte := flags&0x01 != 0
	var rtRuns, extLen int
	if flags&0x08 != 0 {
		b, err := r.readBytes(2)
		if err != nil {
			return "", err
		}
		rtRuns = int(binary.LittleEndian.Uint16(b))
	}
	if flags&0x04 != 0 {
		b, err := r.readBytes(4)
		if err != nil {
			return "", err
		}
		extLen = int(binary.LittleEndian.Uint32(b))
	}

	var sb strings.Builder
	rem := cch
	for rem > 0 {
		if r.ci >= len(r.chunks) {
			return "", io.ErrUnexpectedEOF
		}
		avail := len(r.chunks[r.ci]) - r.off
		if avail == 0 {
			// Stepping into a CONTINUE record mid-string: byte 0 is the new encoding flag.
			r.ci++
			r.off = 0
			if r.ci >= len(r.chunks) || len(r.chunks[r.ci]) == 0 {
				return "", io.ErrUnexpectedEOF
			}
			highByte = r.chunks[r.ci][0]&0x01 != 0
			r.off = 1
			avail = len(r.chunks[r.ci]) - 1
		}
		charSize := 1
		if highByte {
			charSize = 2
		}
		canChars := avail / charSize
		if canChars == 0 {
			return "", fmt.Errorf("misaligned BIFF8 SST character boundary")
		}
		takeChars := min(rem, canChars)
		chunk := r.chunks[r.ci][r.off : r.off+takeChars*charSize]
		r.off += takeChars * charSize
		if highByte {
			sb.WriteString(decodeUTF16LE(chunk))
		} else {
			for _, b := range chunk {
				sb.WriteRune(rune(b))
			}
		}
		rem -= takeChars
	}
	if rtRuns > 0 {
		if err := r.skipBytes(rtRuns * 4); err != nil {
			return "", err
		}
	}
	if extLen > 0 {
		if err := r.skipBytes(extLen); err != nil {
			return "", err
		}
	}
	return sb.String(), nil
}

func parseBIFF8SST(chunks [][]byte) ([]string, error) {
	if len(chunks) == 0 || len(chunks[0]) < 8 {
		return nil, fmt.Errorf("invalid BIFF8 SST header")
	}
	totalBytes := 0
	for _, ch := range chunks {
		totalBytes += len(ch)
	}
	uniqueCountRaw := binary.LittleEndian.Uint32(chunks[0][4:8])
	maxPossible := (totalBytes - 8) / 3 // Every SST entry requires at least 3 header bytes
	if uniqueCountRaw > uint32(maxBIFF8SSTCount) || int(uniqueCountRaw) > maxPossible {
		return nil, fmt.Errorf("BIFF8 SST unique count %d exceeds payload bound %d", uniqueCountRaw, min(maxBIFF8SSTCount, maxPossible))
	}
	uniqueCount := int(uniqueCountRaw)
	reader := &biffStreamReader{chunks: chunks, ci: 0, off: 8}
	out := make([]string, 0, min(uniqueCount, 1024))
	for i := 0; i < uniqueCount; i++ {
		s, err := reader.readSSTString()
		if err != nil {
			return nil, fmt.Errorf("BIFF8 SST string %d/%d: %w", i, uniqueCount, err)
		}
		out = append(out, s)
	}
	return out, nil
}

func decodeBIFF8StringSimple(b []byte, cch int, highByte bool) (string, error) {
	if highByte {
		if len(b) < cch*2 {
			return "", io.ErrUnexpectedEOF
		}
		return decodeUTF16LE(b[:cch*2]), nil
	}
	if len(b) < cch {
		return "", io.ErrUnexpectedEOF
	}
	var sb strings.Builder
	for _, ch := range b[:cch] {
		sb.WriteRune(rune(ch))
	}
	return sb.String(), nil
}

func decodeUTF16LE(b []byte) string {
	n := len(b) / 2
	u := make([]uint16, n)
	for i := 0; i < n; i++ {
		u[i] = binary.LittleEndian.Uint16(b[i*2 : i*2+2])
	}
	return string(utf16.Decode(u))
}

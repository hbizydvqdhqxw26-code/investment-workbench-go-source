package sources

import (
	"encoding/binary"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
)

// TDXExrights is a type-1 record in the official gbbq archive. Quantities and
// dividends are per ten shares. RightsPrice is yuan per subscribed share.
type TDXExrights struct {
	Day                                                string
	CashPerTen, RightsPrice, BonusPerTen, RightsPerTen float64
}

// Exrights reads events through a date covered by this archive.
func (archive ShareArchive) Exrights(code, through string) ([]TDXExrights, error) {
	if through > archive.Through {
		return nil, fmt.Errorf("通达信除权档案截至 %s，未覆盖 %s", archive.Through, through)
	}
	return DecodeTDXExrights(archive.data, code, through)
}

// DecodeTDXExrights decodes the type-1 rows of the same gbbq used for share
// history. A listed security absent from the archive has unknown coverage.
func DecodeTDXExrights(data []byte, code, through string) ([]TDXExrights, error) {
	if _, err := time.Parse(time.DateOnly, through); err != nil {
		return nil, err
	}
	records, words, err := tdxGBBQStockRecords(data, code)
	if err != nil {
		return nil, err
	}
	if len(records) == 0 {
		return nil, fmt.Errorf("通达信除权档案无 %s 的记录", code)
	}
	rows := make(map[string]TDXExrights)
	for _, record := range records {
		header := decodeTDXGBBQBlock(record[8:16], words)
		if header[4] != 1 {
			continue
		}
		at, err := time.Parse("20060102", strconv.FormatUint(uint64(binary.LittleEndian.Uint32(header[:4])), 10))
		if err != nil || at.Year() < 1990 {
			return nil, fmt.Errorf("通达信除权档案包含 %s 的无效除权日期", code)
		}
		day := at.Format(time.DateOnly)
		if day > through {
			continue
		}
		values := tdxGBBQFields(record, header, words)
		for _, v := range values {
			if v < 0 || math.IsInf(float64(v), 0) || math.IsNaN(float64(v)) {
				return nil, fmt.Errorf("通达信 %s %s 除权条款无效", code, day)
			}
		}
		row := TDXExrights{day, float64(values[0]), float64(values[1]), float64(values[2]), float64(values[3])}
		if earlier, exists := rows[day]; exists && earlier != row {
			return nil, fmt.Errorf("通达信 %s %s 除权条款重复且冲突", code, day)
		}
		rows[day] = row
	}
	out := make([]TDXExrights, 0, len(rows))
	for _, row := range rows {
		out = append(out, row)
	}
	slices.SortFunc(out, func(a, b TDXExrights) int { return strings.Compare(a.Day, b.Day) })
	return out, nil
}

func tdxGBBQFields(raw []byte, header [8]byte, words *[1042]uint32) [4]float32 {
	block := decodeTDXGBBQBlock(raw[16:24], words)
	var data [16]byte
	copy(data[:3], header[5:])
	copy(data[3:11], block[:])
	copy(data[11:], raw[24:])
	var fields [4]float32
	for i := range fields {
		fields[i] = math.Float32frombits(binary.LittleEndian.Uint32(data[i*4:]))
	}
	return fields
}

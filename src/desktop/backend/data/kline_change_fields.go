package data

import (
	"fmt"
	"strings"
)

// PopulateKLineChangeFields fills missing ChangePercent and ChangeValue on a
// chronological K-line slice in Go (single source of truth across TickFlow,
// Fuyao, Tencent, TDX and cached SQLite bars).
//
// Rules:
//   - Never overwrites non-empty upstream ChangePercent / ChangeValue.
//   - Never mutates PreClose (raw PreClose semantics are required by screener
//     limit-price checks in kline_source_indicators.go).
//   - Uses priorClose (from the bar immediately preceding a sliced display
//     window, when > 0) so even index 0 of a sliced 420-bar chart gets its exact
//     return.
//   - Strictly requires refClose > 0 so negative historical QFQ closes never
//     produce inverted/infinite percentages.
func PopulateKLineChangeFields(rows []KLineData, priorClose float64, adjust string) {
	prevClose := 0.0
	if priorClose > 0 {
		prevClose = priorClose
	}
	for i := range rows {
		bar := &rows[i]
		closePrice, okClose := onlineDayNumber(bar.Close)
		refClose := prevClose
		sameBasisPreClose := adjust == "none" ||
			(bar.RawClose != "" && strings.TrimSpace(bar.RawClose) == strings.TrimSpace(bar.Close))
		if bar.PreClose != "" && sameBasisPreClose {
			if pc, ok := onlineDayNumber(bar.PreClose); ok && pc > 0 {
				refClose = pc
			}
		}
		if okClose && refClose > 0 {
			if strings.TrimSpace(bar.ChangePercent) == "" {
				bar.ChangePercent = fmt.Sprintf("%.2f", (closePrice/refClose-1)*100)
			}
			if strings.TrimSpace(bar.ChangeValue) == "" {
				bar.ChangeValue = fmt.Sprintf("%.2f", closePrice-refClose)
			}
		}
		if okClose {
			prevClose = closePrice
		} else {
			prevClose = 0
		}
	}
}

// populateKLineChangeFieldsOnResult applies PopulateKLineChangeFields using
// copy-on-write so shared cached slices are never mutated in place.
func populateKLineChangeFieldsOnResult(result *KLineSourceResult, priorClose float64) {
	if !hasOnlineDayRows(result) {
		return
	}
	rows := *result.Data
	needsFill := false
	for i := range rows {
		if strings.TrimSpace(rows[i].ChangePercent) == "" || strings.TrimSpace(rows[i].ChangeValue) == "" {
			needsFill = true
			break
		}
	}
	if !needsFill {
		return
	}
	copied := append([]KLineData(nil), rows...)
	PopulateKLineChangeFields(copied, priorClose, result.Adjustment)
	result.Data = &copied
}

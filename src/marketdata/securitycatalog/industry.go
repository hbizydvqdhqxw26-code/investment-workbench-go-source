package securitycatalog

import (
	"strings"
	"sync"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"

	"gorm.io/gorm"
)

var (
	industryMu            sync.RWMutex
	industryDB            *gorm.DB
	industryIndex         map[string]string
	screenerIndustryDB    *gorm.DB
	screenerIndustryIndex map[string]string
)

// ResetStockIndustryIndex clears the loaded industry and name tables after catalog refreshes.
func ResetStockIndustryIndex() {
	industryMu.Lock()
	industryDB = nil
	industryIndex = nil
	screenerIndustryDB = nil
	screenerIndustryIndex = nil
	industryMu.Unlock()
	ResetStockNameIndex()
}

// StockIndustryMap loads the shared A-share industry display mapping from the
// security catalog (priority: tushare_stock_basic.bk_name -> industry ->
// all_stock_info.industry), indexed by both canonical prefixed code (e.g.
// sh600519) and 6-digit code (e.g. 600519).
//
// Results are reused per *gorm.DB connection when non-empty and cleared via
// ResetStockIndustryIndex or whenever a different connection is passed.
func StockIndustryMap(conn *gorm.DB) map[string]string {
	if conn == nil {
		return nil
	}
	industryMu.RLock()
	if industryDB == conn && len(industryIndex) > 0 {
		loaded := industryIndex
		industryMu.RUnlock()
		return loaded
	}
	industryMu.RUnlock()

	loaded := loadStockIndustryMap(conn)
	if len(loaded) == 0 {
		return nil
	}
	industryMu.Lock()
	industryDB = conn
	industryIndex = loaded
	industryMu.Unlock()
	return loaded
}

func loadStockIndustryMap(conn *gorm.DB) map[string]string {
	out := make(map[string]string)
	set := func(rawCode, value string) {
		value = strings.TrimSpace(value)
		if value == "" {
			return
		}
		prefixed, six := canonicalIndustryKeys(rawCode)
		if prefixed != "" {
			if _, exists := out[prefixed]; !exists {
				out[prefixed] = value
			}
		}
		if six != "" {
			if _, exists := out[six]; !exists {
				out[six] = value
			}
		}
	}

	type basicRow struct {
		TsCode   string
		Symbol   string
		BKName   string
		Industry string
	}
	var basics []basicRow
	if err := conn.Table("tushare_stock_basic").
		Select("ts_code, symbol, bk_name, industry").
		Where("bk_name != '' OR industry != ''").
		Find(&basics).Error; err == nil && len(basics) > 0 {
		for _, r := range basics {
			code := strings.TrimSpace(r.TsCode)
			if code == "" {
				code = strings.TrimSpace(r.Symbol)
			}
			if bk := strings.TrimSpace(r.BKName); bk != "" {
				set(code, bk)
			}
		}
		for _, r := range basics {
			code := strings.TrimSpace(r.TsCode)
			if code == "" {
				code = strings.TrimSpace(r.Symbol)
			}
			if ind := strings.TrimSpace(r.Industry); ind != "" {
				set(code, ind)
			}
		}
	} else {
		var legacy []struct {
			TsCode   string
			Industry string
		}
		if err2 := conn.Table("stock_basic").
			Select("ts_code, industry").
			Where("industry != ''").
			Find(&legacy).Error; err2 == nil {
			for _, r := range legacy {
				set(r.TsCode, r.Industry)
			}
		}
	}

	var allRows []struct {
		SecuCode string `gorm:"column:secucode"`
		Code     string `gorm:"column:sec_uri_tycode"`
		Industry string `gorm:"column:industry"`
	}
	if err := conn.Table("all_stock_info").
		Select("secucode, sec_uri_tycode, industry").
		Where("industry != ''").
		Find(&allRows).Error; err == nil {
		for _, r := range allRows {
			code := strings.TrimSpace(r.SecuCode)
			if code == "" {
				code = strings.TrimSpace(r.Code)
			}
			set(code, r.Industry)
		}
	}
	return out
}

// StockScreenerIndustryMap loads the legacy screener industry table
// (tushare_stock_basic.industry -> stock_basic.industry) without bk_name
// overrides, preserving saved screener and dynamic board rule matches.
func StockScreenerIndustryMap(conn *gorm.DB) map[string]string {
	if conn == nil {
		return nil
	}
	industryMu.RLock()
	if screenerIndustryDB == conn && len(screenerIndustryIndex) > 0 {
		loaded := screenerIndustryIndex
		industryMu.RUnlock()
		return loaded
	}
	industryMu.RUnlock()

	var basics []struct {
		TsCode   string
		Industry string
	}
	if err := conn.Table("tushare_stock_basic").Select("ts_code, industry").Where("industry != ''").Find(&basics).Error; err != nil || len(basics) == 0 {
		if err2 := conn.Table("stock_basic").Select("ts_code, industry").Where("industry != ''").Find(&basics).Error; err2 != nil || len(basics) == 0 {
			return nil
		}
	}
	loaded := make(map[string]string, len(basics)*2)
	for _, r := range basics {
		val := strings.TrimSpace(r.Industry)
		if val == "" {
			continue
		}
		prefixed, six := canonicalIndustryKeys(r.TsCode)
		if prefixed != "" {
			loaded[prefixed] = val
		}
		if six != "" {
			loaded[six] = val
		}
	}
	if len(loaded) == 0 {
		return nil
	}
	industryMu.Lock()
	screenerIndustryDB = conn
	screenerIndustryIndex = loaded
	industryMu.Unlock()
	return loaded
}

func canonicalIndustryKeys(raw string) (prefixed, six string) {
	if norm, ok := contract.NormalizeCode(raw); ok {
		return norm, norm[2:]
	}
	return "", ""
}

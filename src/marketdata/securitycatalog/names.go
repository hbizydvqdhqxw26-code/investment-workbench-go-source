package securitycatalog

import (
	"strings"
	"sync"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"

	"gorm.io/gorm"
)

var (
	nameMu    sync.RWMutex
	nameDB    *gorm.DB
	nameIndex map[string]string
)

// ResetStockNameIndex clears the cached code->name lookup table after catalog refreshes.
func ResetStockNameIndex() {
	nameMu.Lock()
	nameDB = nil
	nameIndex = nil
	nameMu.Unlock()
}

// LookupName resolves a canonical security display name from the local security
// catalog (all_stock_info -> tushare_stock_basic -> tushare_index_basic ->
// known index catalog -> fund_basic -> HK/US tables). It returns "" when unknown
// and never substitutes the raw code as a fake name.
func LookupName(conn *gorm.DB, rawCode string) string {
	key := canonicalNameKey(rawCode)
	if key == "" {
		return ""
	}
	if idx := StockNameMap(conn); len(idx) > 0 {
		if name := idx[key]; name != "" {
			return name
		}
	}
	if name := knownIndexName(key); name != "" {
		return name
	}
	return ""
}

// StockNameMap loads the shared security code->name mapping indexed strictly by
// market-qualified canonical codes (e.g. sh600410, sh000001, sz000001) so A-share
// stocks and indices that share 6-digit numbers never collide.
func StockNameMap(conn *gorm.DB) map[string]string {
	if conn == nil {
		return nil
	}
	nameMu.RLock()
	if nameDB == conn && len(nameIndex) > 0 {
		loaded := nameIndex
		nameMu.RUnlock()
		return loaded
	}
	nameMu.RUnlock()

	loaded := loadStockNameMap(conn)
	if len(loaded) == 0 {
		return nil
	}
	nameMu.Lock()
	nameDB = conn
	nameIndex = loaded
	nameMu.Unlock()
	return loaded
}

func canonicalNameKey(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if code, _, ok := contract.ClassifyCode(s); ok {
		return code
	}
	if norm, ok := contract.NormalizeCode(s); ok {
		return norm
	}
	return strings.ToLower(s)
}

func knownIndexName(key string) string {
	for _, item := range market.KnownIndexCatalog() {
		full := strings.ToLower(strings.TrimSpace(item.Market)) + strings.TrimSpace(item.Code)
		if full == key {
			return strings.TrimSpace(item.Name)
		}
	}
	return ""
}

func loadStockNameMap(conn *gorm.DB) map[string]string {
	out := make(map[string]string)
	set := func(rawCode, value string) {
		value = strings.TrimSpace(value)
		if value == "" {
			return
		}
		key := canonicalNameKey(rawCode)
		if key == "" || strings.EqualFold(value, key) {
			return
		}
		if _, exists := out[key]; !exists {
			out[key] = value
		}
	}

	// 1. 优先使用每日启动刷新的 all_stock_info（涵盖最新更名、摘帽与新股）
	var allRows []struct {
		SecuCode string `gorm:"column:secucode"`
		Name     string `gorm:"column:sec_uri_tynameabbr"`
	}
	if err := conn.Table("all_stock_info").
		Select("secucode, sec_uri_tynameabbr").
		Where("sec_uri_tynameabbr != ''").
		Find(&allRows).Error; err == nil {
		for _, r := range allRows {
			set(r.SecuCode, r.Name)
		}
	}

	// 2. 回退 tushare_stock_basic（保留 A 股静态基础名录）
	var basics []struct {
		TsCode string
		Name   string
	}
	if err := conn.Table("tushare_stock_basic").
		Select("ts_code, name").
		Where("name != ''").
		Find(&basics).Error; err == nil && len(basics) > 0 {
		for _, r := range basics {
			set(r.TsCode, r.Name)
		}
	} else {
		var legacy []struct {
			TsCode string
			Name   string
		}
		if err2 := conn.Table("stock_basic").
			Select("ts_code, name").
			Where("name != ''").
			Find(&legacy).Error; err2 == nil {
			for _, r := range legacy {
				set(r.TsCode, r.Name)
			}
		}
	}

	// 3. 指数基础库（严格按带市场后缀 ts_code 索引，避免 sh000001 与 sz000001 冲突）
	var indices []struct {
		TsCode string
		Name   string
	}
	if err := conn.Table("tushare_index_basic").
		Select("ts_code, name").
		Where("market in ? AND name != ''", []string{"SSE", "SZSE"}).
		Find(&indices).Error; err == nil {
		for _, r := range indices {
			set(r.TsCode, r.Name)
		}
	}
	for _, item := range market.KnownIndexCatalog() {
		set(strings.ToLower(strings.TrimSpace(item.Market))+strings.TrimSpace(item.Code), item.Name)
	}

	// 4. 场内基金（仅收录可识别交易所号段的 ETF/LOF）
	var funds []struct {
		Code string
		Name string
	}
	if err := conn.Table("fund_basic").
		Select("code, name").
		Where("name != ''").
		Find(&funds).Error; err == nil {
		for _, r := range funds {
			if ts := fundCodeToTsCode(r.Code); ts != "" {
				set(ts, r.Name)
			}
		}
	}

	// 5. 港股 / 美股基础库
	var hkRows []struct {
		Code string
		Name string
	}
	if err := conn.Table("stock_base_info_hk").
		Select("code, name").
		Where("name != ''").
		Find(&hkRows).Error; err == nil {
		for _, r := range hkRows {
			set(r.Code, r.Name)
		}
	}
	var usRows []struct {
		Code string
		Name string
	}
	if err := conn.Table("stock_base_info_us").
		Select("code, name").
		Where("name != ''").
		Find(&usRows).Error; err == nil {
		for _, r := range usRows {
			set(r.Code, r.Name)
		}
	}

	return out
}

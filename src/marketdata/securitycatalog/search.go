package securitycatalog

import (
	"context"
	"fmt"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"strings"

	"gorm.io/gorm"
)

type Match struct {
	StockBasic
	Source string
}

type Matches struct {
	FirstError error
	Rows       []Match
	Tables     []string
	Errors     map[string]string
}

// Search uses the local tables in existing display precedence and records the
// outcome of each lookup separately. The desktop binding can keep its legacy
// error return while read-only consumers can retain known partial matches.
func Search(ctx context.Context, db *gorm.DB, key string) Matches {
	result := Matches{Rows: []Match{}, Tables: []string{}, Errors: map[string]string{}}
	db = db.WithContext(ctx)
	key = localLookupKey(key)
	match := "%" + key + "%"
	var stocks []StockBasic
	var indices []IndexBasic
	var hk []StockInfoHK
	var us []StockInfoUS
	var other []AllStockInfo
	for _, read := range []struct {
		label string
		query *gorm.DB
		dest  any
	}{
		{"A 股基础库", db.Where("name like ? or ts_code like ? or cnspell like ?", match, match, match), &stocks},
		{"指数基础库", db.Where("market in ?", []string{"SSE", "SZSE"}).Where("name like ? or ts_code like ?", match, match), &indices},
		{"港股基础库", db.Where("name like ? or code like ?", match, match), &hk},
		{"美股基础库", db.Where("name like ? or code like ? or e_name like ?", match, match, match), &us},
		{"证券代码库", db.Where("secucode like ? or sec_uri_tynameabbr like ?", match, match), &other},
	} {
		if err := read.query.Order("id").Find(read.dest).Error; err != nil {
			result.Errors[read.label] = err.Error()
			if result.FirstError == nil {
				result.FirstError = fmt.Errorf("搜索%s：%w", read.label, err)
			}
			continue
		}
		result.Tables = append(result.Tables, read.label)
	}
	seen := map[string]bool{}
	appendUnique := func(item StockBasic, source string) {
		if item.TsCode != "" && !seen[item.TsCode] {
			seen[item.TsCode] = true
			result.Rows = append(result.Rows, Match{StockBasic: item, Source: source})
		}
	}
	for _, item := range stocks {
		appendUnique(item, "A 股基础库")
	}
	for _, item := range indices {
		appendUnique(StockBasic{TsCode: item.TsCode, Name: item.Name, Fullname: item.FullName, Symbol: item.Symbol, Market: item.Market, ListDate: item.ListDate}, "指数基础库")
	}
	for _, item := range knownIndices(key) {
		appendUnique(item, "指数行情目录")
	}
	for _, item := range hk {
		appendUnique(StockBasic{TsCode: item.Code, Name: item.Name, Fullname: item.Name, Market: "HK"}, "港股基础库")
	}
	for _, item := range us {
		code := strings.ToLower(strings.Replace(item.Code, "us", "gb_", 1))
		appendUnique(StockBasic{TsCode: code, Name: item.Name, Fullname: item.Name, Market: "US"}, "美股基础库")
	}
	for _, item := range other {
		appendUnique(StockBasic{TsCode: item.SECUCODE, Name: item.SECURITYNAMEABBR, Fullname: item.SECURITYNAMEABBR, Market: item.MARKET}, "证券代码库")
	}
	return result
}

// knownIndices 内置指数行情目录里名称或代码含 key 的条目（不读库）。
func knownIndices(key string) []StockBasic {
	var out []StockBasic
	if key == "" {
		return out
	}
	for _, item := range market.KnownIndexCatalog() {
		tsCode := strings.ToUpper(item.Code) + "." + strings.ToUpper(item.Market)
		if !strings.Contains(item.Name, key) && !strings.Contains(tsCode, strings.ToUpper(key)) {
			continue
		}
		out = append(out, StockBasic{TsCode: tsCode, Name: item.Name, Fullname: item.Name, Symbol: item.Code, Market: strings.ToUpper(item.Market)})
	}
	return out
}

// SearchUniverse 不读本机库：在在线证券名单（沪深京 A 股）与内置指数目录里按名称或代码片段查找。
// 港美股、基金与拼音检索只有本机目录才有，这里不覆盖。
func SearchUniverse(key string, list []market.UniverseSecurity, source string) []Match {
	key = localLookupKey(key)
	rows := []Match{}
	if key == "" {
		return rows
	}
	upper := strings.ToUpper(key)
	for _, item := range list {
		tsCode := item.Code + "." + strings.ToUpper(item.Market)
		if item.Ignore || (!strings.Contains(item.Name, key) && !strings.Contains(tsCode, upper)) {
			continue
		}
		rows = append(rows, Match{StockBasic: StockBasic{TsCode: tsCode, Name: item.Name, Symbol: item.Code, Market: strings.ToUpper(item.Market)}, Source: source})
	}
	for _, item := range knownIndices(key) {
		rows = append(rows, Match{StockBasic: item, Source: "指数行情目录"})
	}
	return rows
}

func ReadFunds(ctx context.Context, db *gorm.DB, key string) ([]FundBasic, error) {
	match := "%" + key + "%"
	funds := []FundBasic{}
	err := db.WithContext(ctx).Where("code like ? or name like ? or full_name like ?", match, match, match).
		Order("id").Limit(10).Find(&funds).Error
	if err != nil {
		return nil, fmt.Errorf("读取基金基础库：%w", err)
	}
	return funds, nil
}

func AddFunds(rows []Match, funds []FundBasic, source string) []Match {
	seen := make(map[string]bool, len(rows)+len(funds))
	for _, match := range rows {
		seen[match.TsCode] = true
	}
	for _, fund := range funds {
		if !contract.IsOnExchangeFund(fund.Code) {
			continue
		}
		tsCode := fundCodeToTsCode(fund.Code)
		if tsCode == "" || seen[tsCode] {
			continue
		}
		seen[tsCode] = true
		rows = append(rows, Match{StockBasic: StockBasic{TsCode: tsCode, Name: fund.Name, Fullname: fund.FullName, Market: tsCode[len(tsCode)-2:]}, Source: source})
	}
	return rows
}

// fundCodeToTsCode 场内基金纯代码转 ts_code（如 513310 → 513310.SH，159915 → 159915.SZ）
func fundCodeToTsCode(code string) string {
	return contract.SuffixCode(code)
}

func CatalogLabels() []string {
	return []string{"A 股基础库", "指数基础库", "港股基础库", "美股基础库", "证券代码库"}
}

func localLookupKey(key string) string {
	key = strings.TrimSpace(key)
	if code, ok := contract.NormalizeCode(key); ok && len(key) != 6 {
		return code[2:] + "." + strings.ToUpper(code[:2])
	}
	return key
}

func FundLookupKey(key string) string {
	key = strings.TrimSpace(key)
	if code, ok := contract.NormalizeCode(key); ok && contract.IsOnExchangeFund(code[2:]) {
		inferred, _ := contract.NormalizeCode(code[2:])
		if inferred == code {
			return code[2:]
		}
	}
	return key
}

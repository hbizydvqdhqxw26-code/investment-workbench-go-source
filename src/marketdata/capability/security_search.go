package capability

import (
	"context"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/universe"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/securitycatalog"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

type SecuritySearchInput struct {
	Query     string `json:"query" jsonschema:"Security name, code fragment or explicit exchange code"`
	Limit     int    `json:"limit,omitempty" jsonschema:"Maximum returned matches, 1 to 50 (default 20)"`
	OnlineETF bool   `json:"online_etf,omitempty" jsonschema:"Permit one read-only Eastmoney ETF suggestion request when the local fund lookup does not hit"`
}

type securitySearchRow struct {
	Code       *string `json:"code"`
	Symbol     *string `json:"symbol"`
	SourceCode string  `json:"source_code"`
	Name       string  `json:"name"`
	FullName   *string `json:"full_name"`
	Market     *string `json:"market"`
	Source     string  `json:"source"`
}

// universeSource 独立取数时证券目录的来源名（在线证券名单数据集）。
const universeSource = "在线证券名单"

func (source AnomalySource) SecuritySearch(ctx context.Context, in SecuritySearchInput) Packet {
	p := Packet{Layer: "live", Provider: text("本机证券目录"), Projection: "security_search",
		Params: map[string]any{}, Errors: map[string]string{}}
	in.Query = strings.TrimSpace(in.Query)
	if in.Limit == 0 {
		in.Limit = 20
	}
	if in.Query == "" || utf8.RuneCountInString(in.Query) > 80 || in.Limit < 1 || in.Limit > 50 {
		p.Status, p.Errors["query"] = "unavailable", "query 须含 1 至 80 个字符，limit 须在 1 至 50 之间"
		return p
	}
	p.Params = map[string]any{"query": in.Query, "limit": in.Limit, "online_etf": in.OnlineETF}
	result := securitycatalog.Matches{Rows: []securitycatalog.Match{}, Tables: []string{}, Errors: map[string]string{}}
	fundLocal, fundOnline := "unavailable", "not_requested"
	var localFunds []securitycatalog.FundBasic
	var localError error
	if source.Standalone || source.HistoryDB == "" {
		// 独立取数没有本机证券目录：A 股名单在线取（datasets/universe），指数用内置目录。
		p.Provider = text(universeSource)
		list, note, err := universe.Get(ctx)
		if err != nil {
			p.Errors["证券名单"] = err.Error()
		} else {
			result.Tables = append(result.Tables, universeSource, "指数行情目录")
			result.Rows = securitycatalog.SearchUniverse(in.Query, list, universeSource)
			if note != "" {
				p.Errors["证券名单"] = note
			}
			if _, isCode := contract.NormalizeCode(in.Query); !isCode && !universeHasNames(list) {
				// 扶摇全市场快照只有代码没有名称：按名称查不到不等于「确实没有」，写成缺口，不报 empty。
				p.Errors["证券名单"] = strings.TrimPrefix(p.Errors["证券名单"]+"；", "；") + "本次在线名单不含证券名称，按名称检索不可用；可改用代码检索"
			}
		}
	} else if dao, closeDB, err := OpenHistoryReadOnly(source.HistoryDB); err != nil {
		p.Errors["catalog"] = err.Error()
	} else {
		defer closeDB()
		result = securitycatalog.Search(ctx, dao, in.Query)
		localFunds, localError = securitycatalog.ReadFunds(ctx, dao, securitycatalog.FundLookupKey(in.Query))
		if localError == nil {
			fundLocal = "empty"
			if len(localFunds) > 0 {
				fundLocal = "ok"
			}
			result.Rows = securitycatalog.AddFunds(result.Rows, localFunds, "基金基础库")
		}
	}
	for label, detail := range result.Errors {
		p.Errors[label] = detail
	}
	if localError != nil {
		p.Errors["基金基础库"] = localError.Error()
	}
	if in.OnlineETF {
		fundOnline = "not_needed"
		if len(localFunds) == 0 {
			var online []securitycatalog.FundBasic
			err := resolve.ErrNotCached
			if !resolve.Offline(ctx) {
				online, err = securitycatalog.OnlineFunds(ctx, market.MarketSourceClient(), securitycatalog.FundLookupKey(in.Query))
			}
			fundOnline = "unavailable"
			if err != nil {
				p.Errors["东方财富ETF补源"] = err.Error()
			} else {
				if len(result.Tables) > 0 || fundLocal != "unavailable" {
					p.Provider = text(*p.Provider + " / 东方财富 ETF 搜索")
				} else {
					p.Provider = text("东方财富 ETF 搜索")
				}
				result.Rows = securitycatalog.AddFunds(result.Rows, online, "东方财富 ETF 搜索")
				fundOnline = "empty"
				for _, fund := range online {
					if contract.IsOnExchangeFund(fund.Code) {
						fundOnline = "ok"
						break
					}
				}
			}
		}
	}
	p.Status = "ok"
	if len(p.Errors) > 0 {
		if len(result.Rows) == 0 {
			p.Status = "unavailable"
		} else {
			p.Status = "partial"
		}
	} else if len(result.Rows) == 0 {
		p.Status = "empty"
	}
	p.Note = text("证券目录为本次读取时可见内容，as_of 无统一源日期。东方财富补源仅在明确开启且本地基金候选为空时只读查询。没有本机证券目录时只查在线 A 股名单与内置指数目录（不含港美股、基金与拼音检索）。")
	if p.Status == "unavailable" {
		return p
	}
	p.FetchedAt = text(resolve.SystemClock().Now().In(market.TradingLocation).Format(contract.AsOfDateTimeLayout))
	score := func(m securitycatalog.Match) int {
		if strings.EqualFold(m.Name, in.Query) || strings.EqualFold(m.Fullname, in.Query) || strings.EqualFold(m.TsCode, in.Query) {
			return 0
		}
		if code, ok := contract.NormalizeCode(in.Query); ok {
			if rowCode, valid := contract.NormalizeCode(m.TsCode); valid && rowCode == code {
				return 0
			}
		}
		if strings.HasPrefix(strings.ToLower(m.Name), strings.ToLower(in.Query)) || strings.HasPrefix(strings.ToLower(m.TsCode), strings.ToLower(in.Query)) {
			return 1
		}
		return 2
	}
	sort.SliceStable(result.Rows, func(i, j int) bool { return score(result.Rows[i]) < score(result.Rows[j]) })
	rows := make([]securitySearchRow, 0, min(len(result.Rows), in.Limit))
	for _, m := range result.Rows[:min(len(result.Rows), in.Limit)] {
		row := securitySearchRow{SourceCode: m.TsCode, Name: m.Name, FullName: text(m.Fullname), Market: text(m.Market), Source: m.Source}
		if code, ok := contract.NormalizeCode(m.TsCode); ok {
			row.Code = &code
		} else if symbol, ok := contract.NormalizeQuoteCode(m.TsCode); ok {
			row.Symbol = &symbol
		}
		rows = append(rows, row)
	}
	gaps := []string{}
	for _, label := range append([]string{"catalog", "证券名单", "基金基础库", "东方财富ETF补源"}, securitycatalog.CatalogLabels()...) {
		if detail := p.Errors[label]; detail != "" {
			gaps = append(gaps, label+"："+detail)
		}
	}
	evidence := map[string]any{"tables_read": result.Tables, "fund_local": fundLocal, "etf_online": fundOnline, "matched": len(result.Rows),
		"returned": len(rows), "truncated": len(result.Rows) > len(rows)}
	if fundOnline == "ok" || fundOnline == "empty" || fundOnline == "unavailable" {
		evidence["etf_endpoint"] = securitycatalog.FundSuggestionsURL
	}
	p.Data = &Result{CurrentState: rows, Evidence: evidence, Gaps: gaps}
	return p
}

// OpenHistoryReadOnly 只读打开本机 stock.db（query_only），供 guanlan-data / MCP 与桌面端并行读取。
func OpenHistoryReadOnly(path string) (*gorm.DB, func(), error) {
	database, err := openArchiveSQLite(path)
	if err != nil {
		return nil, func() {}, err
	}
	dao, err := gorm.Open(sqlite.New(sqlite.Config{Conn: database, DriverName: "sqlite"}), &gorm.Config{
		DisableAutomaticPing: true, Logger: gormlogger.Default.LogMode(gormlogger.Silent),
	})
	if err != nil {
		_ = database.Close()
		return nil, func() {}, err
	}
	return dao, func() { _ = database.Close() }, nil
}

// universeHasNames 名单里有没有真正的证券名称：来源缺名称时把代码填进名称（扶摇快照给 sh600519），也算没有。
func universeHasNames(list []market.UniverseSecurity) bool {
	for _, item := range list {
		name := strings.TrimSpace(item.Name)
		if name != "" && !strings.EqualFold(name, item.Code) && !strings.EqualFold(name, item.Market+item.Code) {
			return true
		}
	}
	return false
}

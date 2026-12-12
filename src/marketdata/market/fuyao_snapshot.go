package market

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market/egress"
)

var (
	stockNameLookup     atomic.Pointer[func() map[string]string]
	stockIndustryLookup atomic.Pointer[func() map[string]string]
)

// ConfigureStockNameLookup registers a fallback name table (keyed by prefixed or 6-digit code)
// used when a market quote source omits Chinese stock names (e.g. fuyao snapshot).
func ConfigureStockNameLookup(fn func() map[string]string) func() {
	var next *func() map[string]string
	if fn != nil {
		next = &fn
	}
	prev := stockNameLookup.Swap(next)
	return func() { stockNameLookup.CompareAndSwap(next, prev) }
}

// ConfigureStockIndustryLookup registers a shared security catalog industry lookup
// (keyed by prefixed or 6-digit code) used to fill blank display industries.
func ConfigureStockIndustryLookup(fn func() map[string]string) func() {
	var next *func() map[string]string
	if fn != nil {
		next = &fn
	}
	prev := stockIndustryLookup.Swap(next)
	return func() { stockIndustryLookup.CompareAndSwap(next, prev) }
}

// LookupStockIndustry looks up the catalog display industry for code (prefixed or 6-digit).
func LookupStockIndustry(code string) string {
	fnPtr := stockIndustryLookup.Load()
	if fnPtr == nil || *fnPtr == nil {
		return ""
	}
	industries := (*fnPtr)()
	return lookupCodeValue(industries, code)
}

func canonicalQuoteCode(raw string) string {
	code, _ := contract.NormalizeQuoteCode(raw)
	return code
}

func lookupCodeValue(table map[string]string, code string) string {
	if len(table) == 0 {
		return ""
	}
	raw := strings.TrimSpace(code)
	if raw == "" {
		return ""
	}
	if v := strings.TrimSpace(table[raw]); v != "" {
		return v
	}
	prefixed := canonicalQuoteCode(raw)
	if prefixed != "" && prefixed != raw {
		if v := strings.TrimSpace(table[prefixed]); v != "" {
			return v
		}
	}
	if len(prefixed) == 8 {
		if v := strings.TrimSpace(table[prefixed[2:]]); v != "" {
			return v
		}
	}
	return ""
}

func isMissingStockName(code, name string) bool {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return true
	}
	if strings.EqualFold(trimmed, code) {
		return true
	}
	if len(code) > 2 && strings.EqualFold(trimmed, code[2:]) {
		return true
	}
	return false
}

func hydrateQuoteNames(rows []MarketSnapshotRow) {
	need := false
	for i := range rows {
		if isMissingStockName(rows[i].Code, rows[i].Name) {
			need = true
			break
		}
	}
	if !need {
		return
	}
	fnPtr := stockNameLookup.Load()
	if fnPtr == nil || *fnPtr == nil {
		return
	}
	names := (*fnPtr)()
	if len(names) == 0 {
		return
	}
	for i := range rows {
		if !isMissingStockName(rows[i].Code, rows[i].Name) {
			continue
		}
		code := rows[i].Code
		resolved := strings.TrimSpace(names[code])
		if resolved == "" && len(code) > 2 {
			resolved = strings.TrimSpace(names[code[2:]])
		}
		if resolved != "" && !isMissingStockName(code, resolved) {
			rows[i].Name = resolved
			rows[i].IsST = strings.Contains(strings.ToUpper(resolved), "ST")
		}
	}
}

func hydrateQuoteIndustry(rows []MarketSnapshotRow) {
	need := false
	for i := range rows {
		if strings.TrimSpace(rows[i].Industry) == "" {
			need = true
			break
		}
	}
	if !need {
		return
	}
	fnPtr := stockIndustryLookup.Load()
	if fnPtr == nil || *fnPtr == nil {
		return
	}
	industries := (*fnPtr)()
	if len(industries) == 0 {
		return
	}
	for i := range rows {
		if strings.TrimSpace(rows[i].Industry) != "" {
			continue
		}
		if ind := lookupCodeValue(industries, rows[i].Code); ind != "" {
			rows[i].Industry = ind
		}
	}
}

func hydrateQuoteNamesCopy(rows []MarketSnapshotRow) []MarketSnapshotRow {
	needName := false
	needIndustry := false
	for i := range rows {
		if !needName && isMissingStockName(rows[i].Code, rows[i].Name) {
			needName = true
		}
		if !needIndustry && strings.TrimSpace(rows[i].Industry) == "" {
			needIndustry = true
		}
		if needName && needIndustry {
			break
		}
	}
	if !needName && !needIndustry {
		return rows
	}
	copied := append([]MarketSnapshotRow(nil), rows...)
	if needName {
		hydrateQuoteNames(copied)
	}
	if needIndustry {
		hydrateQuoteIndustry(copied)
	}
	return copied
}

const fuyaoSnapshotEndpoint = "https://fuyao.aicubes.cn/api/a-share/prices/snapshot?limit=6000&offset=0"
const fuyaoSnapshotResponseLimit = 24 << 20

type fuyaoSnapshotEnvelope struct {
	Code    any    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		Timestamp int64               `json:"timestamp"`
		Item      []fuyaoSnapshotItem `json:"item"`
		Data      []fuyaoSnapshotItem `json:"data"`
	} `json:"data"`
}

type fuyaoSnapshotItem struct {
	ThsCode   string   `json:"thscode"`
	Ticker    string   `json:"ticker"`
	Name      string   `json:"name"`
	LastPrice *float64 `json:"last_price"`
	OpenPrice *float64 `json:"open_price"`
	HighPrice *float64 `json:"high_price"`
	LowPrice  *float64 `json:"low_price"`
	PrevPrice *float64 `json:"prev_price"`
	ChangePct *float64 `json:"price_change_ratio_pct"`
	Volume    *float64 `json:"volume"`   // 股
	Amount    *float64 `json:"amount"`   // 元
	Turnover  *float64 `json:"turnover"` // 旧报文的成交额字段（元）
}

// FuyaoSnapshotCapitalWarning marks the capital fields that need to be derived outside the source response.
const FuyaoSnapshotCapitalWarning = "扶摇快照不含换手率和市值"

// FetchFuyaoSnapshot 取扶摇即时全市场快照（技能 fuyao_snapshot）。指数、换手率和市值没有相应字段。
func FetchFuyaoSnapshot(ctx context.Context) (MarketQuotes, error) {
	key := strings.TrimSpace(ProviderAPIKey(ProviderKeyFuyao))
	if key == "" {
		return MarketQuotes{}, fmt.Errorf("未配置扶摇 API Key")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fuyaoSnapshotEndpoint, nil)
	if err != nil {
		return MarketQuotes{}, err
	}
	req.Header.Set("X-API-Key", key)
	req.Header.Set("Accept", "application/json")
	// 沿用原快照的默认传输和代理配置。带凭证的请求只发往约定主机，不跟随重定向。
	resp, err := egress.Transport().RoundTrip(req)
	if err != nil {
		return MarketQuotes{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return MarketQuotes{}, fmt.Errorf("扶摇全市场快照 HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, fuyaoSnapshotResponseLimit))
	if err != nil {
		return MarketQuotes{}, err
	}
	return parseFuyaoSnapshot(body)
}

func parseFuyaoSnapshot(body []byte) (MarketQuotes, error) {
	var env fuyaoSnapshotEnvelope
	if err := json.Unmarshal(body, &env); err != nil {
		return MarketQuotes{}, fmt.Errorf("解析扶摇全市场快照失败：%w", err)
	}
	if env.Code != nil && fmt.Sprint(env.Code) != "0" {
		return MarketQuotes{}, fmt.Errorf("扶摇接口错误 code=%v: %s", env.Code, env.Message)
	}
	items := env.Data.Item
	if len(items) == 0 {
		items = env.Data.Data
	}
	asOf := ""
	if env.Data.Timestamp > 0 {
		asOf = time.UnixMilli(env.Data.Timestamp).In(TradingLocation).Format(time.DateTime)
	}
	rows := make([]MarketSnapshotRow, 0, len(items))
	for _, item := range items {
		raw := strings.TrimSpace(item.ThsCode)
		if raw == "" {
			raw = item.Ticker
		}
		code, ok := contract.NormalizeCode(raw)
		if !ok {
			continue
		}
		_, kind, valid := contract.ClassifyCode(code)
		if !valid || kind != contract.KindStock {
			continue
		}
		derived, _ := contract.DeriveQuoteRow(code, false, item.LastPrice, item.OpenPrice, item.PrevPrice, item.HighPrice, item.LowPrice, nil)
		pct := derived.ChangePct
		if pct == nil {
			pct = item.ChangePct
		}
		var volume *float64
		if item.Volume != nil {
			v := *item.Volume / 100
			volume = &v
		}
		amount := item.Amount
		if amount == nil {
			amount = item.Turnover
		}
		name := strings.TrimSpace(item.Name)
		if name == "" {
			name = code
		}
		rows = append(rows, MarketSnapshotRow{
			Code: code, Name: name, Price: item.LastPrice, PreClose: item.PrevPrice,
			Open: item.OpenPrice, High: item.HighPrice, Low: item.LowPrice,
			ChangePct: pct, OpenPct: derived.OpenPct, Amplitude: derived.Amplitude,
			Volume: volume, Amount: amount, Board: contract.BoardForCode(code),
			IsST: strings.Contains(strings.ToUpper(name), "ST"), AsOf: asOf,
		})
	}
	if len(rows) == 0 {
		return MarketQuotes{}, fmt.Errorf("扶摇全市场快照无有效 A 股行")
	}
	hydrateQuoteNames(rows)
	return MarketQuotes{Rows: rows, Universe: len(rows), AsOf: asOf, Provider: "扶摇",
		Warning: FuyaoSnapshotCapitalWarning, IndexError: "扶摇快照不含顶栏指数"}, nil
}

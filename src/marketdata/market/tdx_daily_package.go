package market

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"

	"golang.org/x/sync/singleflight"
	"golang.org/x/text/encoding/simplifiedchinese"
)

const (
	tdxDailyURL     = "https://www.tdx.com.cn/products/data/data/g4day/"
	tdxBeijingStart = "2022-05-06"
	tdxCodeSize     = 150
	tdxQuoteSize    = 512
	tdxArchiveLimit = 32 << 20
	tdxMemberLimit  = 64 << 20
	tdxCachedDays   = 8
)

// The official 2026-11-20 package was published at 16:10:06 China time; 16:41 allows a 30-minute buffer.
const TDXDailyReadyMinute = 16*60 + 41

// TDXDailyFinalizeAfter is the time from market close to the shared daily-package cutoff.
const TDXDailyFinalizeAfter = time.Duration(TDXDailyReadyMinute-MinuteAfternoonClose) * time.Minute

var (
	tdxMarkets = [...]string{"sh", "sz", "bj"}
	// Measured lower bounds, one per exchange, from the a-stock-data-pro daily package parser.
	tdxMinPriced = [...]int{10000, 3000, 50}
	tdxFetches   singleflight.Group
	tdxCacheMu   sync.Mutex
	tdxCache     = make(map[string][]TDXDailyRow)
	tdxCacheDays []string
)

// TDXDailyRow is one priced daily record from an exchange in a Tongdaxin package.
type TDXDailyRow struct {
	Date, Market, Code, Name          string
	Open, High, Low, Close, PrevClose float64
	AmountYuan                        float64
	AmountMissing                     bool `json:",omitempty"`
	Volume                            uint64
}

// TradeAmount returns the source amount, leaving an invalid amount unknown.
func (r TDXDailyRow) TradeAmount() *float64 {
	if r.AmountMissing {
		return nil
	}
	return &r.AmountYuan
}

// FetchTDXDailyPackage shares finished archives across breadth and both index subjects.
func FetchTDXDailyPackage(ctx context.Context, day string) ([]TDXDailyRow, error) {
	date, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	value, err, _ := tdxFetches.Do(day, func() (any, error) {
		tdxCacheMu.Lock()
		cached := tdxCache[day]
		tdxCacheMu.Unlock()
		if cached != nil {
			return cached, nil
		}

		body, err := downloadTDXDailyPackage(ctx, date.Format("20060102"))
		if err != nil {
			return nil, err
		}
		rows, err := parseTDXDailyPackage(body, day, tdxMinPriced)
		if err != nil {
			return nil, err
		}
		tdxCacheMu.Lock()
		defer tdxCacheMu.Unlock()
		if len(tdxCacheDays) == tdxCachedDays {
			delete(tdxCache, tdxCacheDays[0])
			tdxCacheDays = tdxCacheDays[1:]
		}
		tdxCache[day] = rows
		tdxCacheDays = append(tdxCacheDays, day)
		return rows, nil
	})
	if err != nil {
		return nil, err
	}
	return slices.Clone(value.([]TDXDailyRow)), nil
}

func downloadTDXDailyPackage(ctx context.Context, ymd string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, tdxDailyURL+ymd+".zip", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", omUA)
	req.Header.Set("Accept", "application/zip, application/octet-stream")
	// Use the shared market route, leaving the ZIP deadline to the caller.
	transport := egressJSONClient.GetClient().Transport
	if transport == nil {
		transport = http.DefaultTransport
	}
	resp, err := transport.RoundTrip(req)
	if err != nil {
		return nil, fmt.Errorf("下载通达信 %s 盘后包：%w", ymd, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, fmt.Errorf("通达信 %s 盘后包尚未发布（HTTP 404）", ymd)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("通达信 %s 盘后包：HTTP %d", ymd, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, tdxArchiveLimit+1))
	if err != nil {
		return nil, err
	}
	if len(body) > tdxArchiveLimit {
		return nil, fmt.Errorf("通达信 %s 盘后包超过大小上限", ymd)
	}
	log.Printf("TDX daily package %s downloaded_bytes=%d", ymd, len(body))
	return body, nil
}

// The 150-byte code / 512-byte quote layout follows the verified a-stock-data-pro
// parser and jing2uo/tdx2db (MIT). Validate even rows that will not enter A-share breadth.
func parseTDXDailyPackage(body []byte, day string, minPriced [3]int) ([]TDXDailyRow, error) {
	date, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return nil, err
	}
	archive, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		return nil, fmt.Errorf("通达信 %s 盘后包解压：%w", day, err)
	}
	members := make(map[string]*zip.File)
	for _, file := range archive.File {
		if members[file.Name] != nil {
			return nil, fmt.Errorf("通达信盘后包重复文件 %s", file.Name)
		}
		members[file.Name] = file
	}
	var rows []TDXDailyRow
	for i, market := range tdxMarkets {
		prefix := market + date.Format("060102")
		codes, quotes := members[prefix+".cod"], members[prefix+".md1"]
		if market == "bj" && day < tdxBeijingStart && codes == nil && quotes == nil {
			continue
		}
		if codes == nil || quotes == nil {
			return nil, fmt.Errorf("通达信盘后包缺少 %s.cod 或 %s.md1", prefix, prefix)
		}
		codeData, err := readTDXMember(codes)
		if err != nil {
			return nil, err
		}
		quoteData, err := readTDXMember(quotes)
		if err != nil {
			return nil, err
		}
		blockCount := len(codeData) / tdxCodeSize
		if len(codeData)%tdxCodeSize != 0 || len(quoteData)%tdxQuoteSize != 0 || len(quoteData)/tdxQuoteSize != blockCount {
			return nil, fmt.Errorf("通达信 %s 代码表与行情块长度不符", prefix)
		}
		seen := make(map[string]bool, blockCount)
		used := make([]bool, blockCount)
		before := len(rows)
		for off := 0; off < len(codeData); off += tdxCodeSize {
			rec := codeData[off : off+tdxCodeSize]
			code := string(rec[:6])
			seq := int(binary.LittleEndian.Uint16(rec[32:34]))
			if !tdxDigits(code) || seen[code] || seq >= blockCount || used[seq] {
				return nil, fmt.Errorf("通达信 %s 代码或行情序号无效：%q #%d", prefix, code, seq)
			}
			seen[code], used[seq] = true, true
			block := quoteData[seq*tdxQuoteSize : (seq+1)*tdxQuoteSize]
			row, err := tdxDailyRow(day, market, code, rec[40:72], block)
			if err != nil {
				return nil, err
			}
			if row.Close > 0 {
				rows = append(rows, row)
			}
		}
		if len(rows)-before < minPriced[i] {
			return nil, fmt.Errorf("通达信 %s 有价样本 %d，低于下限 %d", prefix, len(rows)-before, minPriced[i])
		}
	}
	return rows, nil
}

func readTDXMember(file *zip.File) ([]byte, error) {
	if file.UncompressedSize64 > tdxMemberLimit {
		return nil, fmt.Errorf("通达信盘后包文件 %s 超过大小上限", file.Name)
	}
	src, err := file.Open()
	if err != nil {
		return nil, err
	}
	defer src.Close()
	return io.ReadAll(src)
}

func tdxDailyRow(day, market, code string, name []byte, raw []byte) (TDXDailyRow, error) {
	read := func(offset int) float64 {
		return math.Float64frombits(binary.LittleEndian.Uint64(raw[offset:]))
	}
	row := TDXDailyRow{
		Date: day, Market: market, Code: code,
		PrevClose: read(4), Open: read(12), High: read(20), Low: read(28), Close: read(36),
		Volume: binary.LittleEndian.Uint64(raw[56:]), AmountYuan: read(72),
	}
	for _, value := range []float64{row.PrevClose, row.Open, row.High, row.Low, row.Close} {
		if math.IsNaN(value) || math.IsInf(value, 0) {
			return TDXDailyRow{}, fmt.Errorf("通达信 %s%s 行情含非有限数", market, code)
		}
	}
	if row.AmountYuan < 0 || math.IsNaN(row.AmountYuan) || math.IsInf(row.AmountYuan, 0) {
		row.AmountYuan, row.AmountMissing = 0, true
	}
	if row.Close > 0 {
		n, _, _ := bytes.Cut(name, []byte{0})
		decoded, err := simplifiedchinese.GBK.NewDecoder().Bytes(n)
		if err == nil && !strings.ContainsRune(string(decoded), '\uFFFD') {
			row.Name = strings.TrimSpace(string(decoded))
		}
	}
	return row, nil
}

func tdxDigits(code string) bool {
	if len(code) != 6 {
		return false
	}
	for _, digit := range code {
		if digit < '0' || digit > '9' {
			return false
		}
	}
	return true
}

func tdxAShare(market, code string) bool {
	_, kind, ok := contract.ClassifyCode(market + code)
	return ok && kind == contract.KindStock
}

// BreadthFromTDXRows applies the same nonzero-trade rule as the live market snapshot.
func BreadthFromTDXRows(day string, rows []TDXDailyRow) BreadthHistoryDay {
	asOf := tdxCloseAsOf(day)
	quotes := tdxSnapshotRows(day, rows, nil)
	ov := MarketOverview{Universe: len(quotes)}
	fillMarketBreadth(&ov, quotes)
	amount := marketBreadthAmount(quotes)
	counts := make([]int, len(ov.Bins))
	for i, bin := range ov.Bins {
		counts[i] = bin.Count
	}
	return BreadthHistoryDay{
		Date: day, Up: ov.Up, Down: ov.Down, Flat: ov.Flat, Sample: ov.Sample, Source: "tdx-daily-package",
		BinCounts: counts,
		Status:    contract.StatusOK, Phase: "close", AsOf: asOf, Universe: ov.Universe,
		Quoted: len(quotes), MedianPct: ov.Median, AmountYuan: amount,
	}
}

func tdxCloseAsOf(day string) string {
	return fmt.Sprintf("%s %02d:%02d:00", day, MinuteAfternoonClose/60, MinuteAfternoonClose%60)
}

// tdxSnapshotRows 盘后包的 A 股行 → 行情行。成交量：盘后包是股，行情行与实时来源一致用手。
// shares 给了时按当天股本算换手率（成交股数 ÷ 流通股本 × 100%）、流通市值与总市值（未复权收盘价 × 股本）。
func tdxSnapshotRows(day string, rows []TDXDailyRow, shares map[string]ShareCapital) []MarketSnapshotRow {
	asOf := tdxCloseAsOf(day)
	var quotes []MarketSnapshotRow
	for _, row := range rows {
		if row.Date != day || !tdxAShare(row.Market, row.Code) || row.Close <= 0 || row.PrevClose <= 0 {
			continue
		}
		row := row
		var openPtr, highPtr, lowPtr *float64
		if row.Open > 0 {
			openPtr = &row.Open
		}
		if row.High > 0 {
			highPtr = &row.High
		}
		if row.Low > 0 {
			lowPtr = &row.Low
		}
		suspended := row.Open <= 0 && row.High <= 0 && row.Low <= 0 && row.Volume == 0
		hands := float64(row.Volume) / 100
		derived, _ := contract.DeriveQuoteRow(row.Market+row.Code, suspended, &row.Close, openPtr, &row.PrevClose, highPtr, lowPtr, nil)
		q := MarketSnapshotRow{
			Code: row.Market + row.Code, Name: row.Name, Price: &row.Close, PreClose: &row.PrevClose, Open: openPtr, High: highPtr, Low: lowPtr, Suspended: suspended,
			ChangePct: derived.ChangePct, OpenPct: derived.OpenPct, Amplitude: derived.Amplitude, Volume: &hands, Amount: row.TradeAmount(), AsOf: asOf,
			Board: contract.BoardForCode(row.Market + row.Code), IsST: strings.Contains(strings.ToUpper(row.Name), "ST"),
		}
		if c, ok := shares[q.Code]; ok && c.Float > 0 && c.Total > 0 {
			turnover, floatMV, totalMV := float64(row.Volume)/c.Float*100, row.Close*c.Float, row.Close*c.Total
			q.Turnover, q.FloatMV, q.TotalMV = &turnover, &floatMV, &totalMV
		}
		quotes = append(quotes, q)
	}
	return quotes
}

// QuotesFromTDX 用通达信盘后包与当天股本算出某个已收盘交易日的全市场行情（能按日期回取的在线来源）。
// 个股行来自 stocks，顶栏指数来自 indices。缺股本、行情字段或指数会写进 Warning / IndexError。
// 盘后包没有量比、涨速、主力净额：这几项是盘中实时字段，过去的日子不提供。
func QuotesFromTDX(day string, stocks, indices []TDXDailyRow, shares map[string]ShareCapital) MarketQuotes {
	q := MarketQuotes{Rows: tdxSnapshotRows(day, stocks, shares), AsOf: tdxCloseAsOf(day), Provider: "通达信盘后包 + 股本档案"}
	q.Universe = len(q.Rows)
	noShares, missingStockFields := 0, 0
	for _, r := range q.Rows {
		noTrades := SnapshotRowNoTrades(r)
		if r.Turnover == nil && !noTrades {
			noShares++
		}
		if r.Name == "" || (r.Amount == nil && !noTrades) {
			missingStockFields++
		}
	}
	var warnings []string
	if noShares > 0 {
		warnings = append(warnings, fmt.Sprintf("股本档案缺 %d 只，这些股票没有换手率与市值", noShares))
	}
	if missingStockFields > 0 {
		warnings = append(warnings, fmt.Sprintf("盘后包 %d 只股票缺名称或成交额", missingStockFields))
	}
	q.Warning = strings.Join(warnings, "；")
	byCode := make(map[string]TDXDailyRow, len(indices))
	for _, row := range indices {
		if row.Date == day {
			byCode[row.Market+row.Code] = row
		}
	}
	var missing, missingAmounts []string
	for _, def := range msIndexDefs {
		row, ok := byCode[def.code]
		if !ok || row.Close <= 0 || row.PrevClose <= 0 {
			missing = append(missing, def.code)
			continue
		}
		pct, change := (row.Close/row.PrevClose-1)*100, row.Close-row.PrevClose
		amount := row.TradeAmount()
		if amount == nil {
			missingAmounts = append(missingAmounts, def.code)
		}
		q.Indices = append(q.Indices, MarketIndexQuote{Provider: "通达信盘后包", AsOf: q.AsOf, Code: def.code, Name: msIndexNames[def.code],
			Price: &row.Close, ChangePct: &pct, ChangeAmt: &change, Amount: amount})
	}
	var indexErrors []string
	if len(missing) > 0 {
		indexErrors = append(indexErrors, "盘后包缺指数："+strings.Join(missing, "、"))
	}
	if len(missingAmounts) > 0 {
		indexErrors = append(indexErrors, "盘后包指数缺成交额："+strings.Join(missingAmounts, "、"))
	}
	q.IndexError = strings.Join(indexErrors, "；")
	return q
}

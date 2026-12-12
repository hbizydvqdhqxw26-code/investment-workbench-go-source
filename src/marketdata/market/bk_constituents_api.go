package market

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
)

// @Author spark
// @Date 2026/9/5
// @Desc 东方财富板块/概念成分股查询 API
//
// 翻页抓取的结果按 C10 给全：源报总数、已取得行、失败页与完成依据（BKConstituentsFetch.State）。
// 消费者按 State 渲染，不从行数反推取数状态。

// BKConstituentsApi 板块成分股 API（板块与概念共用东财 BK 代码体系，同一接口）
type BKConstituentsApi struct{}

func NewBKConstituentsApi() *BKConstituentsApi {
	return &BKConstituentsApi{}
}

// 成分股抓取状态（C06 五值里本卡用到的四个；stale 要上一份缓存，本卡不做缓存）。
const (
	BKConstituentsOK          = "ok"
	BKConstituentsEmpty       = "empty"
	BKConstituentsPartial     = "partial"
	BKConstituentsUnavailable = "unavailable"
)

// bkConstituentsRow 东财 push2 clist 接口返回的一行（字段值为 any：停牌等场景会返回 "-"）
type bkConstituentsRow struct {
	F12  string `json:"f12"`  // 代码
	F13  int    `json:"f13"`  // 市场
	F14  string `json:"f14"`  // 名称
	F2   any    `json:"f2"`   // 最新价
	F18  any    `json:"f18"`  // 昨收（算涨停价用）
	F3   any    `json:"f3"`   // 涨跌幅
	F4   any    `json:"f4"`   // 涨跌额
	F5   any    `json:"f5"`   // 成交量（手）
	F6   any    `json:"f6"`   // 成交额（元）
	F8   any    `json:"f8"`   // 换手率
	F9   any    `json:"f9"`   // 动态市盈率
	F10  any    `json:"f10"`  // 量比
	F20  any    `json:"f20"`  // 总市值
	F21  any    `json:"f21"`  // 流通市值
	F23  any    `json:"f23"`  // 市净率
	F62  any    `json:"f62"`  // 主力净流入（元）
	F184 any    `json:"f184"` // 主力净流入占比
	F124 any    `json:"f124"` // 行情时间戳
	F152 any    `json:"f152"` // getbkzj 价格小数位数
}

var bkConstituentFields = "f12,f13,f14,f2,f3,f4,f5,f6,f8,f18," + EastmoneyMetricFields + ",f10,f20,f21,f62,f184,f124"

// bkConstituentsResponse 东财 push2 clist 接口返回结构
type bkConstituentsResponse struct {
	Data struct {
		Total int                 `json:"total"`
		Diff  []bkConstituentsRow `json:"diff"`
	} `json:"data"`
}

// bkConstituentsFetchPage 抓取一页成分股；用例替换它注入假传输层。
var bkConstituentsFetchPage = fetchBKConstituentsPageCtx
var bkConstituentsFallback = fetchBKConstituentQuotes

func fetchBKConstituentsPageCtx(ctx context.Context, bkCode string, page, pageSize int) (*bkConstituentsResponse, error) {
	var sourceErrors []string
	for _, host := range eastmoneyQuoteHosts {
		endpoint := fmt.Sprintf("%s/api/qt/clist/get?pn=%d&pz=%d&po=1&np=1&fltt=2&invt=2&fid=f62&fs=%s&fields=%s&_=%d",
			host, page, pageSize, url.QueryEscape("b:"+bkCode), bkConstituentFields, time.Now().UnixMilli())
		attemptCtx, cancel := context.WithTimeout(ctx, eastmoneyClistAttempt)
		body, err := marketJSONGet(attemptCtx, endpoint, "https://quote.eastmoney.com/center/boardlist.html")
		cancel()
		if err != nil {
			sourceErrors = append(sourceErrors, err.Error())
			continue
		}
		var result bkConstituentsResponse
		if err := decodeEastmoneyClist(body, &result); err != nil {
			sourceErrors = append(sourceErrors, fmt.Sprintf("%s: %v", host, err))
			continue
		}
		return &result, nil
	}
	return nil, fmt.Errorf("%s", strings.Join(sourceErrors, "；"))
}

// BKConstituentsFetch 一次翻页抓取的完整结果（C10）。
// 完成依据：State 表示整次抓取的结论，FailedPages 点名失败页，Total 是源报总数。
type BKConstituentsFetch struct {
	Code          string
	Total         int
	Rows          []BKConstituentStock
	FailedPages   []int
	State         string
	Errors        map[string]string
	Provider      string
	AsOf          string
	OldestAsOf    string `json:"-"`
	FetchedAt     string
	UnknownFields map[string][]string
}

// FetchBKConstituents 翻转全部页取一个板块/概念的全部成分股实时行情。
// bkCode 为东财板块代码（如 BK0475），板块（行业）与概念代码通用；默认按主力净流入降序。
//
// 状态按 C06：首请求失败 → unavailable；源报 total=0 → empty；
// 后续页失败 → partial（保留已取行，errors 点名失败页）；全部页成功 → ok。
func (b *BKConstituentsApi) FetchBKConstituents(bkCode string) BKConstituentsFetch {
	return b.FetchBKConstituentsContext(context.Background(), bkCode)
}

// FetchBKConstituentsContext reads the full getbkzj snapshot before trying clist pagination.
func (b *BKConstituentsApi) FetchBKConstituentsContext(ctx context.Context, bkCode string) BKConstituentsFetch {
	code := strings.TrimSpace(bkCode)
	if code == "" {
		return b.fetchLocalBKConstituents(ctx, code)
	}
	primaryCtx, cancel := context.WithTimeout(ctx, eastmoneyBoardBudget)
	fetch, err := fetchBKConstituentsFromGetbkzj(primaryCtx, code)
	cancel()
	if err != nil {
		fetch = b.fetchLocalBKConstituents(ctx, code)
		if fetch.State == BKConstituentsUnavailable {
			fetch.Errors["getbkzj"] = err.Error()
		}
	}
	if len(fetch.UnknownFields) > 0 && bkConstituentQuoteSupplement != nil {
		ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
		bkConstituentQuoteSupplement(ctx, &fetch)
		cancel()
	}
	if fetch.State != BKConstituentsUnavailable {
		fetch.FetchedAt = time.Now().In(TradingLocation).Format(time.DateTime)
	}
	return fetch
}

func fetchBKConstituentsFromGetbkzj(ctx context.Context, code string) (BKConstituentsFetch, error) {
	const fields = "f2,f3,f4,f5,f6,f8,f9,f10,f18,f20,f21,f23,f62,f124,f152,f184"
	var response bkConstituentsResponse
	if err := readEastmoneyGetbkzj(ctx, marketJSONGet, "b:"+code, fields, &response); err != nil {
		return BKConstituentsFetch{}, err
	}
	out := BKConstituentsFetch{
		Code: code, Total: response.Data.Total, Provider: "东财板块成分(getbkzj)",
		Rows: make([]BKConstituentStock, 0, len(response.Data.Diff)), Errors: map[string]string{},
	}
	rows := response.Data.Diff
	if len(rows) != out.Total {
		return BKConstituentsFetch{}, fmt.Errorf("东财 getbkzj 成分源报 %d 行，实际返回 %d 行", out.Total, len(rows))
	}
	seen := make(map[string]bool, len(rows))
	for i, row := range rows {
		if row.F12 == "" || row.F14 == "" || seen[row.F12] {
			return BKConstituentsFetch{}, fmt.Errorf("东财 getbkzj 成分含重复代码或无效身份：%q", row.F12)
		}
		seen[row.F12] = true
		rows[i] = normalizeGetbkzjConstituent(row)
	}
	sort.SliceStable(rows, func(i, j int) bool {
		return boardQuoteLess(boardFptr(rows[i].F62), boardFptr(rows[j].F62), rows[i].F12, rows[j].F12, false)
	})
	for _, row := range rows {
		out.addQuote(row)
	}
	out.State = BKConstituentsOK
	if out.Total == 0 {
		out.State = BKConstituentsEmpty
	}
	return out, nil
}

func normalizeGetbkzjConstituent(row bkConstituentsRow) bkConstituentsRow {
	priceDivisor := getbkzjPriceDivisor(row.F152)
	for _, group := range []struct {
		divisor float64
		fields  []*any
	}{
		{priceDivisor, []*any{&row.F2, &row.F4, &row.F18}},
		{100, []*any{&row.F3, &row.F8, &row.F9, &row.F10, &row.F23, &row.F184}},
	} {
		for _, field := range group.fields {
			if n := boardScaledNumber(*field, group.divisor); n != nil {
				*field = *n
			} else {
				*field = nil
			}
		}
	}
	return row
}

func (b *BKConstituentsApi) fetchLocalBKConstituents(ctx context.Context, bkCode string) BKConstituentsFetch {
	out := BKConstituentsFetch{
		Code:     strings.TrimSpace(bkCode),
		Rows:     []BKConstituentStock{},
		Errors:   map[string]string{},
		Provider: "东财 push2 clist",
	}
	if out.Code == "" {
		out.State = BKConstituentsEmpty
		out.Errors["code"] = "板块代码为空"
		return out
	}

	const pageSize = 100
	ctx, cancel := context.WithTimeout(ctx, eastmoneyBoardBudget)
	defer cancel()
	seen := map[string]bool{}
	for page := 1; ; page++ {
		result, err := bkConstituentsFetchPage(ctx, out.Code, page, pageSize)
		if err != nil {
			if page == 1 && ctx.Err() == nil && bkConstituentsFallback != nil {
				return bkConstituentsFallback(ctx, out.Code, err)
			}
			out.FailedPages = append(out.FailedPages, page)
			out.Errors[fmt.Sprintf("page_%d", page)] = err.Error()
			log.Printf("FetchBKConstituents %s 第 %d 页失败: %v", out.Code, page, err)
			break
		}
		if page == 1 {
			out.Total = result.Data.Total
		}
		if len(result.Data.Diff) == 0 {
			if page == 1 && out.Total > 0 && ctx.Err() == nil && bkConstituentsFallback != nil {
				return bkConstituentsFallback(ctx, out.Code, fmt.Errorf("clist 源报 %d 行，首页返回 0 行", out.Total))
			}
			if len(out.Rows) > 0 && len(out.Rows) < out.Total {
				out.FailedPages = append(out.FailedPages, page)
				out.Errors[fmt.Sprintf("page_%d", page)] = fmt.Sprintf("源报 %d 行，累计只取得 %d 行", out.Total, len(out.Rows))
			}
			break
		}
		start := len(out.Rows)
		for _, item := range result.Data.Diff {
			if item.F12 == "" || seen[item.F12] {
				continue
			}
			seen[item.F12] = true
			out.addQuote(item)
		}
		// 已取完全部成分股
		if len(out.Rows) >= out.Total {
			break
		}
		if len(out.Rows) == start {
			out.FailedPages = append(out.FailedPages, page)
			out.Errors[fmt.Sprintf("page_%d", page)] = fmt.Sprintf("源报 %d 行，累计只取得 %d 行", out.Total, len(out.Rows))
			break
		}
	}

	switch {
	case len(out.FailedPages) > 0 && len(out.Rows) == 0:
		out.State = BKConstituentsUnavailable
	case len(out.FailedPages) > 0:
		out.State = BKConstituentsPartial
	case len(out.Rows) == 0 && out.Total == 0:
		out.State = BKConstituentsEmpty
	case len(out.Rows) == 0:
		// 源报了总数却一行没给：数据没取到，按不可用处理并写明依据。
		out.State = BKConstituentsUnavailable
		out.Errors["rows"] = fmt.Sprintf("源报 total=%d，首页返回 0 行", out.Total)
	default:
		out.State = BKConstituentsOK
	}

	return out
}

func fetchBKConstituentQuotes(ctx context.Context, code string, primaryErr error) BKConstituentsFetch {
	out := BKConstituentsFetch{Code: code, Provider: EastmoneyBoardQuoteSource, Errors: map[string]string{}}
	members, total, rosterErr := eastmoneyBoardRoster(ctx, "b:"+code, "f62")
	out.Total = total
	if rosterErr != nil {
		out.Errors["roster"] = rosterErr.Error()
	}
	rows, quoteErr := eastmoneyBoardQuotes(ctx, members, bkConstituentFields)
	if quoteErr != nil {
		out.Errors["quotes"] = quoteErr.Error()
	}
	quotes := make([]bkConstituentsRow, 0, len(rows))
	seen := make(map[string]bool, len(rows))
	timed := 0
	for _, row := range rows {
		var quote bkConstituentsRow
		if err := json.Unmarshal(row, &quote); err != nil || quote.F14 == "" {
			out.Errors["rows"] = "备用成分行情缺少有效行"
			continue
		}
		quotes = append(quotes, quote)
		seen[fmt.Sprintf("%d.%s", quote.F13, quote.F12)] = true
		if boardAsOf(quote.F124) != "" {
			timed++
		}
	}
	if len(quotes) == 0 && len(members) > 0 {
		out.Provider = eastmoneyBoardRosterSource
	}
	for _, member := range members {
		if !seen[member.secid()] && member.Name != "" {
			quotes = append(quotes, bkConstituentsRow{F12: member.Code, F13: *member.Market, F14: member.Name, F62: member.MainNet})
		}
	}
	sort.SliceStable(quotes, func(i, j int) bool {
		return boardQuoteLess(boardFptr(quotes[i].F62), boardFptr(quotes[j].F62), quotes[i].F12, quotes[j].F12, false)
	})
	for _, quote := range quotes {
		out.addQuote(quote)
	}
	if timed < len(out.Rows) {
		out.Errors["as_of"] = "部分成分股只有东财名单所附主力净额，缺少实时行情和行情时间"
	}
	switch {
	case len(out.Errors) == 0 && total == 0:
		out.State = BKConstituentsEmpty
	case len(out.Errors) == 0 && len(out.Rows) == total:
		out.State = BKConstituentsOK
	case len(out.Rows) == 0:
		out.State = BKConstituentsUnavailable
	default:
		out.State = BKConstituentsPartial
	}
	if out.State == BKConstituentsPartial || out.State == BKConstituentsUnavailable {
		out.Errors["clist"] = primaryErr.Error()
	}
	log.Printf("FetchBKConstituents %s 东财名单及实时行情: %d/%d (%s), clist: %v", code, len(out.Rows), total, out.State, primaryErr)
	return out
}

func (out *BKConstituentsFetch) addQuote(item bkConstituentsRow) {
	at := boardAsOf(item.F124)
	out.Rows = append(out.Rows, bkConstituentStockOf(item, at))
	out.recordQuoteTime(at)
	for name, raw := range map[string]any{
		"price": item.F2, "pre_close": item.F18, "change_pct": item.F3, "change": item.F4, "volume": item.F5,
		"amount": item.F6, "turnover_rate": item.F8, "volume_ratio": item.F10,
		"total_mv": item.F20, "float_mv": item.F21, "pe": item.F9, "pb": item.F23,
		"main_net": item.F62, "main_net_pct": item.F184,
	} {
		if value := boardFptr(raw); value == nil || (name == "pre_close" && *value <= 0) {
			if out.UnknownFields == nil {
				out.UnknownFields = make(map[string][]string)
			}
			out.UnknownFields[item.F12] = append(out.UnknownFields[item.F12], name)
		}
	}
	if at == "" {
		if out.UnknownFields == nil {
			out.UnknownFields = make(map[string][]string)
		}
		out.UnknownFields[item.F12] = append(out.UnknownFields[item.F12], "as_of")
	}
}

func (out *BKConstituentsFetch) recordQuoteTime(at string) {
	if at == "" {
		return
	}
	if at > out.AsOf {
		out.AsOf = at
	}
	if out.OldestAsOf == "" || at < out.OldestAsOf {
		out.OldestAsOf = at
	}
}

// GetBKConstituentStocks 获取板块/概念的全部成分股实时行情（只要行，不要分页状态）。
// 旧签名给现役消费者（前端快照、资金流排序工具）用；C06 那条路走 FetchBKConstituents。
func (b *BKConstituentsApi) GetBKConstituentStocks(bkCode string) []BKConstituentStock {
	return b.FetchBKConstituents(bkCode).Rows
}

var (
	bkSessionDateMu    sync.RWMutex
	bkSessionDateAt    time.Time
	bkSessionDateValue string
)

func cachedBKSessionDate() string {
	now := time.Now()
	bkSessionDateMu.RLock()
	if !bkSessionDateAt.IsZero() && now.Sub(bkSessionDateAt) < 30*time.Second {
		v := bkSessionDateValue
		bkSessionDateMu.RUnlock()
		return v
	}
	bkSessionDateMu.RUnlock()
	session, _, _ := SessionDate(now)
	date := ""
	if !session.IsZero() {
		date = session.Format(time.DateOnly)
	}
	bkSessionDateMu.Lock()
	bkSessionDateAt = now
	bkSessionDateValue = date
	bkSessionDateMu.Unlock()
	return date
}

// bkConstituentStockOf 把东财一行转成模型；估值字段按共享映射取值（f9 → PE，f23 → PB）。
func bkConstituentStockOf(item bkConstituentsRow, asOf string) BKConstituentStock {
	pe, pb := EastmoneyMetricPair(func(field string) float64 {
		return toFloatOrZero(bkConstituentsRawField(item, field))
	})
	preClose := toFloatOrZero(item.F18)
	price := toFloatOrZero(item.F2)
	// 备用行情（ulist）不带昨收时用「现价 − 涨跌额」还原；两者都没有就按未知处理，不拿现价顶替。
	if preClose <= 0 && price > 0 {
		if change := toFloatOrZero(item.F4); change != 0 {
			preClose = price - change
		}
	}
	// 涨停一律比涨跌停价（R-WB-357）：ST 的 5%/10%、北交所取整与上市初期无限制都由 LimitPriceFor 处理，
	// 不按涨幅阈值反推。业务日取当前基准交易日，切换日前后口径不同。
	limitPrice := 0.0
	if preClose > 0 {
		date := SnapshotTradeDate(asOf)
		if date == "" {
			date = cachedBKSessionDate()
		}
		limitPrice = LimitPriceFor(preClose, item.F12, item.F14, date)
	}
	limitUp := preClose > 0 && price > 0 && limitPrice > 0 && price >= limitPrice-0.005
	return BKConstituentStock{
		Code:             item.F12,
		Name:             item.F14,
		Price:            toFloatOrZero(item.F2),
		ChangePercent:    toFloatOrZero(item.F3),
		Change:           toFloatOrZero(item.F4),
		Volume:           toFloatOrZero(item.F5),
		DealAmount:       toFloatOrZero(item.F6),
		TurnoverRate:     toFloatOrZero(item.F8),
		VolumeRatio:      toFloatOrZero(item.F10),
		TotalMarketCap:   toFloatOrZero(item.F20),
		FlowMarketCap:    toFloatOrZero(item.F21),
		PERatio:          pe,
		PBRatio:          pb,
		MainNetInflow:    toFloatOrZero(item.F62),
		MainNetInflowPct: toFloatOrZero(item.F184),
		LimitPrice:       limitPrice,
		LimitUp:          limitUp,
	}
}

// bkConstituentsRawField 按东财字段号取一行的原始值。
// 字段号与指标含义的对应只在 EastmoneyMetricPair 一处，这里只按号转交。
func bkConstituentsRawField(item bkConstituentsRow, field string) any {
	switch field {
	case EastmoneyFieldPE:
		return item.F9
	case EastmoneyFieldPB:
		return item.F23
	}
	return nil
}

// toFloatOrZero 安全转换东财字段值（停牌时为 "-" 等非法数字）
func toFloatOrZero(v any) float64 {
	f, _ := contract.Num(v)
	return f
}

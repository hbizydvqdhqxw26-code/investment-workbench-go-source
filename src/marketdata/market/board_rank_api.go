package market

// 板块排行/资金：东财 getbkzj 与备用 clist 共用行业及概念字段。
// 口径与 a-stock-data skill 的 industry_comparison / board_fund_flow 一致：
// f3 涨幅、f62 主力净额、f184 主力净占比、f104/f105 涨跌家数、
// f128/f140/f136 领涨股名称/代码/涨幅、f66/f72/f78/f84 超大/大/中/小单净额。
// clist 单页最多 100 条：按当前排序取一页就够看盘，total 单独回给前端标注「前 N / 共 M」。

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"

	"github.com/tidwall/gjson"
)

// BoardRankRow 一个行业/概念板块的实时快照。
type BoardRankRow struct {
	Rank          int      `json:"rank,omitempty"` // 在全量排序里的 1-based 名次（仅筛选视图填充）
	AsOf          string   `json:"as_of,omitempty"`
	Code          string   `json:"code"`
	Name          string   `json:"name"`
	Price         *float64 `json:"price,omitempty"`           // 板块指数点位
	ChangePct     *float64 `json:"change_pct,omitempty"`      // 涨幅 %
	MainNet       *float64 `json:"main_net,omitempty"`        // 主力净额（元）
	MainPct       *float64 `json:"main_pct,omitempty"`        // 主力净占比 %
	UpCount       *int     `json:"up_count,omitempty"`        // 上涨家数
	DownCount     *int     `json:"down_count,omitempty"`      // 下跌家数
	Leader        string   `json:"leader,omitempty"`          // 领涨股名称
	LeaderCode    string   `json:"leader_code,omitempty"`     // 领涨股代码
	LeaderPct     *float64 `json:"leader_pct,omitempty"`      // 领涨股涨幅 %
	SuperLargeNet *float64 `json:"super_large_net,omitempty"` // 超大单净额（元）
	LargeNet      *float64 `json:"large_net,omitempty"`       // 大单净额（元）
	MediumNet     *float64 `json:"medium_net,omitempty"`      // 中单净额（元）
	SmallNet      *float64 `json:"small_net,omitempty"`       // 小单净额（元）
}

// BoardRankResult 板块排行结果。
type BoardRankResult struct {
	FetchedAt string         `json:"fetched_at,omitempty"`
	Type      string         `json:"type"`  // industry / concept
	Sort      string         `json:"sort"`  // change / main
	Asc       bool           `json:"asc"`   // false=降序
	Limit     int            `json:"limit"` // 本页条数上限
	Total     int            `json:"total"` // 接口声明的板块总数
	Rows      []BoardRankRow `json:"rows"`
	AsOf      string         `json:"as_of"` // 行情时点（东财 f124），无来源时留空
	// AsOfFromRows 表示 AsOf 来自行内行情时间（f124）。
	AsOfFromRows bool               `json:"as_of_from_rows"`
	Provider     string             `json:"provider,omitempty"`
	Error        string             `json:"error,omitempty"`
	Status       string             `json:"status,omitempty"`
	Layer        string             `json:"layer,omitempty"`
	Issues       []contract.Issue   `json:"issues,omitempty"`
	Tried        []contract.Attempt `json:"tried,omitempty"`
}

type boardRankResponse struct {
	Data struct {
		Total int               `json:"total"`
		Diff  []boardRankRawRow `json:"diff"`
	} `json:"data"`
}

type boardRankRawRow struct {
	F2   any    `json:"f2"`
	F3   any    `json:"f3"`
	F12  string `json:"f12"`
	F14  string `json:"f14"`
	F62  any    `json:"f62"`
	F66  any    `json:"f66"`
	F72  any    `json:"f72"`
	F78  any    `json:"f78"`
	F84  any    `json:"f84"`
	F104 any    `json:"f104"`
	F105 any    `json:"f105"`
	F124 any    `json:"f124"`
	F128 any    `json:"f128"`
	F136 any    `json:"f136"`
	F140 any    `json:"f140"`
	F152 any    `json:"f152"`
	F184 any    `json:"f184"`
}

// 板块排行和成分股共享东财 clist 主机。
var eastmoneyQuoteHosts = []string{"https://push2.eastmoney.com", "https://push2delay.eastmoney.com"}

func decodeEastmoneyClist(body []byte, dst any) error {
	if rc := gjson.GetBytes(body, "rc"); rc.Exists() && (rc.Type != gjson.Number || rc.Int() != 0) {
		return fmt.Errorf("接口返回 rc=%s", rc.Raw)
	}
	if total := gjson.GetBytes(body, "data.total"); total.Type != gjson.Number || total.Int() < 0 {
		return fmt.Errorf("返回缺少有效的 data.total")
	}
	return json.Unmarshal(body, dst)
}

const (
	BoardRankPageSize     = 100 // clist 单页上限
	eastmoneyBoardBudget  = 14 * time.Second
	eastmoneyClistAttempt = 6 * time.Second
	boardRankFields       = "f2,f3,f12,f13,f14,f62,f66,f72,f78,f84,f104,f105,f124,f128,f136,f140,f184"
)

// BoardKindFilter is the Eastmoney classification shared by the two board feeds.
func BoardKindFilter(kind string) string {
	if kind == "concept" {
		return "m:90+t:3"
	}
	return "m:90+t:2"
}

// FetchBoardRankPage reads one clist page. The resolver owns source selection and retries.
func FetchBoardRankPage(ctx context.Context, get JSONGetter, kind, order string, asc bool, limit int) (BoardRankResult, error) {
	out := BoardRankResult{Type: kind, Sort: order, Asc: asc, Limit: limit, Rows: []BoardRankRow{}}
	fid, po := "f3", "1"
	if order == "main" {
		fid = "f62"
	}
	if asc {
		po = "0"
	}
	query := url.Values{
		"pn": {"1"}, "pz": {strconv.Itoa(limit)}, "po": {po},
		"np": {"1"}, "fltt": {"2"}, "invt": {"2"}, "fid": {fid}, "fs": {BoardKindFilter(kind)}, "fields": {boardRankFields},
	}
	body, err := get(ctx, eastmoneyQuoteHosts[0]+"/api/qt/clist/get?"+query.Encode(), omRef)
	if err != nil {
		return out, err
	}
	if !gjson.GetBytes(body, "data.diff").IsArray() {
		return out, fmt.Errorf("东财板块排行缺失 data.diff")
	}
	var resp boardRankResponse
	if err := decodeEastmoneyClist(body, &resp); err != nil {
		return out, err
	}
	out.Total = resp.Data.Total
	fillBoardRank(&out, resp.Data.Diff)
	return out, nil
}

// BoardFundRow is an unsorted board observation in the same units as the rank.
type BoardFundRow BoardRankRow

type BoardFundPage struct {
	Rows  []BoardFundRow `json:"rows"`
	Total int            `json:"total"`
}

// FetchBoardFundPage reads the whole catalog and its funds from the same response.
func FetchBoardFundPage(ctx context.Context, get JSONGetter, kind string) (BoardFundPage, error) {
	const fields = "f2,f3,f62,f66,f72,f78,f84,f104,f105,f124,f128,f136,f140,f152,f184"
	var resp boardRankResponse
	if err := readEastmoneyGetbkzj(ctx, get, BoardKindFilter(kind), fields, &resp); err != nil {
		return BoardFundPage{}, err
	}
	page := BoardFundPage{Total: resp.Data.Total, Rows: make([]BoardFundRow, 0, len(resp.Data.Diff))}
	seen := make(map[string]bool, len(resp.Data.Diff))
	for _, raw := range resp.Data.Diff {
		if !strings.HasPrefix(raw.F12, "BK") || raw.F14 == "" || seen[raw.F12] {
			continue
		}
		seen[raw.F12] = true
		row := boardRankRowOf(raw, getbkzjPriceDivisor(raw.F152), 100)
		if row.MainNet != nil && math.Abs(*row.MainNet) >= float64(math.MaxInt64) {
			row.MainNet = nil // The legacy fund ledger stores the amount as int64.
		}
		page.Rows = append(page.Rows, BoardFundRow(row))
	}
	return page, nil
}

func boardQuoteLess(a, b *float64, codeA, codeB string, asc bool) bool {
	switch {
	case a == nil && b == nil:
		return codeA < codeB
	case a == nil:
		return false
	case b == nil:
		return true
	case *a == *b:
		return codeA < codeB
	case asc:
		return *a < *b
	default:
		return *a > *b
	}
}

// SortBoardRankRows orders a catalog projection with missing values at the end.
func SortBoardRankRows(rows []BoardRankRow, byMain, asc bool) {
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		left, right := a.ChangePct, b.ChangePct
		if byMain {
			left, right = a.MainNet, b.MainNet
		}
		return boardQuoteLess(left, right, a.Code, b.Code, asc)
	})
}

func fillBoardRank(out *BoardRankResult, rows []boardRankRawRow) {
	for _, it := range rows {
		if it.F12 == "" || it.F14 == "" {
			continue
		}
		row := boardRankRowOf(it, 1, 1) // clist requests fltt=2 (already scaled).
		out.Rows = append(out.Rows, row)
		if row.AsOf > out.AsOf {
			out.AsOf = row.AsOf
			out.AsOfFromRows = true
		}
	}
	if len(out.Rows) > out.Limit {
		out.Rows = out.Rows[:out.Limit]
	}
}

func boardRankRowOf(it boardRankRawRow, priceDivisor, ratioDivisor float64) BoardRankRow {
	return BoardRankRow{
		AsOf:          boardAsOf(it.F124),
		Code:          it.F12,
		Name:          it.F14,
		Price:         boardScaledNumber(it.F2, priceDivisor),
		ChangePct:     boardScaledNumber(it.F3, ratioDivisor),
		MainNet:       boardFptr(it.F62),
		MainPct:       boardScaledNumber(it.F184, ratioDivisor),
		UpCount:       boardIptr(it.F104),
		DownCount:     boardIptr(it.F105),
		Leader:        boardLeaderText(it.F128),
		LeaderCode:    boardLeaderText(it.F140),
		LeaderPct:     boardScaledNumber(it.F136, ratioDivisor),
		SuperLargeNet: boardFptr(it.F66),
		LargeNet:      boardFptr(it.F72),
		MediumNet:     boardFptr(it.F78),
		SmallNet:      boardFptr(it.F84),
	}
}

func boardLeaderText(raw any) string {
	s, _ := raw.(string)
	if text := strings.TrimSpace(s); text != "-" {
		return text
	}
	return ""
}

// boardFptr 东财字段转指针：缺字段、"-"、空串一律 nil，未知不写成 0。
func boardFptr(v any) *float64 {
	if n, ok := contract.Num(v); ok {
		return &n
	}
	return nil
}

func boardIptr(v any) *int {
	f := boardFptr(v)
	if f == nil || *f < 0 || *f >= float64(math.MaxInt) || *f != math.Trunc(*f) {
		return nil
	}
	n := int(*f)
	return &n
}

// boardAsOf 东财 f124 是行情时点的 Unix 秒；少数接口直接给 "YYYY-MM-DD HH:MM:SS"。
func boardAsOf(v any) string {
	switch x := v.(type) {
	case float64:
		if x > 1e9 && x < float64(math.MaxInt64) && x == math.Trunc(x) {
			return time.Unix(int64(x), 0).In(msCST).Format("2006-01-02 15:04:05")
		}
	case string:
		s := strings.TrimSpace(x)
		if s == "" || s == "-" {
			return ""
		}
		if n, err := strconv.ParseInt(s, 10, 64); err == nil && n > 1e9 {
			return time.Unix(n, 0).In(msCST).Format("2006-01-02 15:04:05")
		}
		at, _ := contract.NormalizeAsOf(s, "", "")
		return at
	}
	return ""
}

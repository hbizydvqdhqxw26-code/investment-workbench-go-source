package market

import (
	"fmt"
	"sort"
	"strings"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"

	"github.com/tidwall/gjson"
)

// PoolStock 池子里的一只股票。指针字段保留 nil：取不到就是取不到，不能写成 0。
type PoolStock struct {
	Code       string   `json:"code"`
	Name       string   `json:"name"`
	Price      *float64 `json:"price,omitempty"`
	ChangePct  *float64 `json:"change_pct,omitempty"`
	Amount     *float64 `json:"amount,omitempty"`      // 成交额（元）
	FloatMV    *float64 `json:"float_mv,omitempty"`    // 流通市值（元）
	Turnover   *float64 `json:"turnover,omitempty"`    // 换手率（%）
	BoardCount *int     `json:"board_count,omitempty"` // 当日连板数（涨停池 lbc）
	PrevBoard  *int     `json:"prev_board,omitempty"`  // 昨日连板数（昨涨停池 ylbc）
	Days       *int     `json:"days,omitempty"`        // 几天几板：几天
	Boards     *int     `json:"boards,omitempty"`      // 几天几板：几板
	FirstSeal  string   `json:"first_seal,omitempty"`  // 首封时间 HH:MM:SS
	LastSeal   string   `json:"last_seal,omitempty"`
	SealFund   *float64 `json:"seal_fund,omitempty"`   // 封单金额（元）
	SealBreaks *int     `json:"seal_breaks,omitempty"` // 炸板次数
	LimitPrice *float64 `json:"limit_price,omitempty"` // 昨涨停池：今日涨停价
	Promoted   *bool    `json:"promoted,omitempty"`    // 昨涨停池：可由当日完整涨停名单确认
	Amplitude  *float64 `json:"amplitude,omitempty"`   // 振幅（%）
	Industry   string   `json:"industry,omitempty"`    // 东财行业（hybk）
	Reason     string   `json:"reason,omitempty"`      // 同花顺涨停原因
	BoardType  string   `json:"board_type,omitempty"`  // 同花顺板型
	SucRate    *float64 `json:"suc_rate,omitempty"`    // 同花顺封板成功率（%）
	Again      *bool    `json:"again,omitempty"`       // 同花顺 is_again_limit
}

// LadderStep 连板天梯的一级：1 板（首板）、2 板……
type LadderStep struct {
	Boards int      `json:"boards"`
	Count  int      `json:"count"`
	Names  []string `json:"names,omitempty"`
	Codes  []string `json:"codes,omitempty"` // 与 Names 一一对齐，供天梯点股联动
}

// PromotionRow 昨日 N 连板股今天的晋级情况。
type PromotionRow struct {
	PrevBoard int     `json:"prev_board"`
	Total     int     `json:"total"`
	Promoted  int     `json:"promoted"`
	Rate      float64 `json:"rate"`       // 晋级率（%）
	AvgChange float64 `json:"avg_change"` // 今日平均涨幅（%）
	RedRate   float64 `json:"red_rate"`   // 红盘率（%）
}

// PoolCounts 情绪面板顶部要的几个数。
type PoolCounts struct {
	ZT          int      `json:"zt"`
	ZB          int      `json:"zb"`
	DT          int      `json:"dt"`
	YZT         int      `json:"yzt"`
	FirstBoard  int      `json:"first_board"`  // 首板家数（=1 板）
	LianBan     int      `json:"lian_ban"`     // 连板家数（≥2 板）
	YztPromoted int      `json:"yzt_promoted"` // 昨涨停今日晋级家数
	YztBroken   int      `json:"yzt_broken"`   // 昨涨停今日断板家数
	SealRate    float64  `json:"seal_rate"`    // 封板率 = 涨停/(涨停+炸板)，%
	BreakRate   float64  `json:"break_rate"`   // 炸板率，%
	MaxBoard    int      `json:"max_board"`
	MaxNames    []string `json:"max_names,omitempty"`
	// 昨日涨停股今天：晋级率、平均涨幅、红盘率
	YRate      float64 `json:"y_rate"`
	YAvgChange float64 `json:"y_avg_change"`
	YRedRate   float64 `json:"y_red_rate"`
}

// PoolSnapshot 一份池子快照。Errors 里按池名记「没取到」，空数组与取不到是两回事。
type PoolSnapshot struct {
	RequestedDate string            `json:"requested_date"`
	Layer         string            `json:"layer,omitempty"`
	Provider      string            `json:"provider,omitempty"`
	Note          string            `json:"note,omitempty"`
	Date          string            `json:"date"`
	FetchedAt     string            `json:"fetched_at"`
	Counts        PoolCounts        `json:"counts"`
	Ladder        []LadderStep      `json:"ladder"`
	Promotion     []PromotionRow    `json:"promotion"`
	Derived       *PoolDerived      `json:"derived,omitempty"`
	ZT            []PoolStock       `json:"zt"`
	ZB            []PoolStock       `json:"zb"`
	DT            []PoolStock       `json:"dt"`
	YZT           []PoolStock       `json:"yzt"`
	Errors        map[string]string `json:"errors,omitempty"`
	// 解析器信封（resolve）：五态、结构化问题与口径。旧字段 Layer/Provider/Note/Errors 保持兼容。
	Status          string           `json:"status,omitempty"`
	Issues          []contract.Issue `json:"issues,omitempty"`
	Basis           string           `json:"basis,omitempty"`
	SettledFallback bool             `json:"-"` // 仅本轮在线回退标记（不落库），阻止收盘回退来源定稿覆盖旧定稿
}

// PoolNameCN 池名中文（报错与回执用）。
func PoolNameCN(pool string) string {
	switch pool {
	case "ZT":
		return "涨停池"
	case "ZB":
		return "炸板池"
	case "DT":
		return "跌停池"
	case "YZT":
		return "昨涨停池"
	}
	return pool
}

func poolFptr(v gjson.Result) *float64 { return QuoteNumber(v) }

// poolPrice 东财池里的价格是「分×10」，7020 → 7.02。
func poolPrice(v gjson.Result) *float64 {
	raw := QuoteNumber(v)
	if raw == nil {
		return nil
	}
	p := *raw / 1000
	return &p
}

func poolInt(v gjson.Result) *int {
	raw := QuoteNumber(v)
	if raw == nil {
		return nil
	}
	n := int(*raw)
	if float64(n) != *raw {
		return nil
	}
	return &n
}

// poolSealTime 92500 → 09:25:00；字段不存在返回空串。
func poolSealTime(v gjson.Result) string {
	if !v.Exists() || v.Int() <= 0 {
		return ""
	}
	return EastmoneySealTime(v)
}

// parsePoolStock 四池共用的字段；各池独有的字段在调用处补。
func parsePoolStock(r gjson.Result) PoolStock {
	zttj := r.Get("zttj")
	return PoolStock{
		Code:       r.Get("c").String(),
		Name:       strings.TrimSpace(r.Get("n").String()),
		Price:      poolPrice(r.Get("p")),
		ChangePct:  poolFptr(r.Get("zdp")),
		Amount:     poolFptr(r.Get("amount")),
		FloatMV:    poolFptr(r.Get("ltsz")),
		Turnover:   poolFptr(r.Get("hs")),
		Days:       poolInt(zttj.Get("days")),
		Boards:     poolInt(zttj.Get("ct")),
		Amplitude:  poolFptr(r.Get("zf")),
		Industry:   strings.TrimSpace(r.Get("hybk").String()),
		SealBreaks: poolInt(r.Get("zbc")),
	}
}

func parsePool(kind string, rows []gjson.Result) []PoolStock {
	out := make([]PoolStock, 0, len(rows))
	for _, r := range rows {
		s := parsePoolStock(r)
		switch kind {
		case "ZT":
			s.BoardCount = poolInt(r.Get("lbc"))
			s.FirstSeal = poolSealTime(r.Get("fbt"))
			s.LastSeal = poolSealTime(r.Get("lbt"))
			s.SealFund = poolFptr(r.Get("fund"))
		case "ZB":
			s.FirstSeal = poolSealTime(r.Get("fbt"))
			s.LimitPrice = poolPrice(r.Get("ztp"))
		case "DT":
			if s.SealBreaks == nil {
				s.SealBreaks = poolInt(r.Get("oc"))
			}
			s.BoardCount = poolInt(r.Get("days"))
			s.LastSeal = poolSealTime(r.Get("lbt"))
			s.SealFund = poolFptr(r.Get("fund"))
			s.Days = poolInt(r.Get("days"))
		case "YZT":
			s.PrevBoard = poolInt(r.Get("ylbc"))
			s.LimitPrice = poolPrice(r.Get("ztp"))
			s.FirstSeal = poolSealTime(r.Get("yfbt"))
			s.Boards = nil // 昨涨停池的 zttj 是昨日形态，别和今日混用
			s.Days = nil
		}
		out = append(out, s)
	}
	return out
}

// applyTHS 同花顺涨停揭秘：原因、板型、封板成功率，按代码并进涨停池。
func applyTHS(zt []PoolStock, ths []gjson.Result) {
	if len(ths) == 0 {
		return
	}
	byCode := make(map[string]*PoolStock, len(zt))
	for i := range zt {
		byCode[zt[i].Code] = &zt[i]
	}
	for _, r := range ths {
		s := byCode[r.Get("code").String()]
		if s == nil {
			continue
		}
		s.Reason = strings.TrimSpace(r.Get("reason_type").String())
		s.BoardType = strings.TrimSpace(r.Get("limit_up_type").String())
		if v := QuoteNumber(r.Get("limit_up_suc_rate")); v != nil {
			p := *v * 100
			s.SucRate = &p
		}
		if v := poolInt(r.Get("is_again_limit")); v != nil && (*v == 0 || *v == 1) {
			b := *v == 1
			s.Again = &b
		}
	}
}

// PoolLadder 涨停池按连板数分组：1 板在底，最高板在顶（返回按 boards 升序）。
// 名称与代码一一对齐；池已按连板降序 + 首封时间排好，同板内就是首封先后。
func PoolLadder(zt []PoolStock) []LadderStep {
	type row struct{ name, code string }
	counts := map[int][]row{}
	for _, s := range zt {
		if s.BoardCount == nil || *s.BoardCount <= 0 {
			continue
		}
		counts[*s.BoardCount] = append(counts[*s.BoardCount], row{s.Name, s.Code})
	}
	if len(counts) == 0 {
		return nil
	}
	boards := make([]int, 0, len(counts))
	for b := range counts {
		boards = append(boards, b)
	}
	sort.Ints(boards)
	out := make([]LadderStep, 0, len(boards))
	for _, b := range boards {
		rows := counts[b]
		step := LadderStep{Boards: b, Count: len(rows)}
		for _, r := range rows {
			step.Names = append(step.Names, r.name)
			step.Codes = append(step.Codes, r.code)
		}
		out = append(out, step)
	}
	return out
}

// poolPromotion 昨日 N 连板股今天的晋级率。只统计拿得到今日涨幅的行。
// PoolStockPromotion reports whether a yesterday limit-up member reached
// today's limit. Older stored rows and Eastmoney use the quoted limit price.
func PoolStockPromotion(s PoolStock) (promoted, known bool) {
	if s.Promoted != nil {
		return *s.Promoted, true
	}
	if s.Price == nil || s.LimitPrice == nil {
		return false, false
	}
	return *s.Price >= *s.LimitPrice-limitPriceTolerance, true
}

func poolPromotion(yzt []PoolStock) []PromotionRow {
	type agg struct {
		total, promoted, red int
		sum                  float64
		n                    int
	}
	by := map[int]*agg{}
	for _, s := range yzt {
		if s.PrevBoard == nil || s.ChangePct == nil {
			continue
		}
		a := by[*s.PrevBoard]
		if a == nil {
			a = &agg{}
			by[*s.PrevBoard] = a
		}
		a.total++
		if promoted, _ := PoolStockPromotion(s); promoted {
			a.promoted++
		}
		if *s.ChangePct > 0 {
			a.red++
		}
		a.sum += *s.ChangePct
		a.n++
	}
	boards := make([]int, 0, len(by))
	for b := range by {
		boards = append(boards, b)
	}
	sort.Ints(boards)
	out := make([]PromotionRow, 0, len(boards))
	for _, b := range boards {
		a := by[b]
		row := PromotionRow{PrevBoard: b, Total: a.total, Promoted: a.promoted}
		if a.total > 0 {
			row.Rate = float64(a.promoted) / float64(a.total) * 100
		}
		if a.n > 0 {
			row.AvgChange = a.sum / float64(a.n)
			row.RedRate = float64(a.red) / float64(a.n) * 100
		}
		out = append(out, row)
	}
	return out
}

// poolCounts 汇总顶部数字；某池没取到就不改那一项（保持 0 会误导，调用方用 Errors 判断）。
func poolCounts(zt, zb, dt, yzt []PoolStock) PoolCounts {
	c := PoolCounts{ZT: len(zt), ZB: len(zb), DT: len(dt), YZT: len(yzt)}
	if c.ZT+c.ZB > 0 {
		c.SealRate = float64(c.ZT) / float64(c.ZT+c.ZB) * 100
		c.BreakRate = float64(c.ZB) / float64(c.ZT+c.ZB) * 100
	}
	for _, s := range zt {
		if s.BoardCount == nil {
			continue
		}
		if *s.BoardCount == 1 {
			c.FirstBoard++
		} else if *s.BoardCount >= 2 {
			c.LianBan++
		}
		if *s.BoardCount > c.MaxBoard {
			c.MaxBoard = *s.BoardCount
		}
	}
	if c.MaxBoard > 0 {
		for _, s := range zt {
			if s.BoardCount != nil && *s.BoardCount == c.MaxBoard {
				c.MaxNames = append(c.MaxNames, s.Name)
			}
		}
	}
	// 昨日涨停股今天：总量按有今日涨幅的行算，晋级按可确认结果汇总。
	total, promoted, red, sum, n := 0, 0, 0, 0.0, 0
	for _, s := range yzt {
		if hit, known := PoolStockPromotion(s); known {
			if hit {
				c.YztPromoted++
			} else {
				c.YztBroken++
			}
		}
		if s.ChangePct == nil {
			continue
		}
		total++
		if hit, _ := PoolStockPromotion(s); hit {
			promoted++
		}
		if *s.ChangePct > 0 {
			red++
		}
		sum += *s.ChangePct
		n++
	}
	if total > 0 {
		c.YRate = float64(promoted) / float64(total) * 100
	}
	if n > 0 {
		c.YAvgChange = sum / float64(n)
		c.YRedRate = float64(red) / float64(n) * 100
	}
	return c
}

func FillPoolSnapshot(snap *PoolSnapshot, byKind map[string][]gjson.Result, ths []gjson.Result) {
	for i, dst := range []*[]PoolStock{&snap.ZT, &snap.ZB, &snap.DT, &snap.YZT} {
		kind := PoolKinds[i]
		if rows, ok := byKind[kind]; ok {
			*dst = parsePool(kind, rows)
		}
	}
	applyTHS(snap.ZT, ths)
	have := make(map[string]bool, len(byKind))
	for kind := range byKind {
		have[kind] = true
	}
	FinishPoolSnapshot(snap, have)
}

// FinishPoolSnapshot 由已解析好的四池股票补齐排序、晋级标记、计数、天梯、晋级与全部后端衍生读数；have 标出哪些池真的取到了。
// 东财行（FillPoolSnapshot）与同花顺数据中心行（datasets/pools）共用同一套汇总口径。
func FinishPoolSnapshot(snap *PoolSnapshot, have map[string]bool) {
	sortPoolLadderStocks(snap.ZT)
	if have["YZT"] {
		populateYZTPromotion(snap.YZT, snap.ZT, have["ZT"])
	}
	snap.Counts = poolCounts(snap.ZT, snap.ZB, snap.DT, snap.YZT)
	if have["ZT"] {
		snap.Ladder = PoolLadder(snap.ZT)
	}
	if have["YZT"] {
		snap.Promotion = poolPromotion(snap.YZT)
	}
	snap.Derived = DerivePoolSnapshot(snap, have)
	if len(snap.Errors) == 0 {
		snap.Errors = nil
	}
}

func populateYZTPromotion(yzt, zt []PoolStock, haveZT bool) {
	var ztSet map[string]bool
	if haveZT {
		ztSet = make(map[string]bool, len(zt))
		for _, s := range zt {
			ztSet[bareCode6(s.Code)] = true
		}
	}
	for i := range yzt {
		if yzt[i].Promoted != nil {
			continue
		}
		if haveZT && ztSet[bareCode6(yzt[i].Code)] {
			p := true
			yzt[i].Promoted = &p
			continue
		}
		if promoted, known := PoolStockPromotion(yzt[i]); known {
			p := promoted
			yzt[i].Promoted = &p
		}
	}
}

func sortPoolLadderStocks(stocks []PoolStock) {
	sort.SliceStable(stocks, func(i, j int) bool {
		a, b := stocks[i].BoardCount, stocks[j].BoardCount
		if a != nil && b != nil && *a != *b {
			return *a > *b
		}
		return stocks[i].FirstSeal < stocks[j].FirstSeal
	})
}

type LadderDay struct {
	Date      string       `json:"date"`
	Total     int          `json:"total"`
	MaxBoard  int          `json:"max_board"`
	LianBan   int          `json:"lian_ban"`
	Steps     []LadderStep `json:"steps"`
	Layer     string       `json:"layer,omitempty"`
	Provider  string       `json:"provider,omitempty"`
	FetchedAt string       `json:"fetched_at,omitempty"`
}

// EastmoneySealTime 92500 → 09:25:00
func EastmoneySealTime(v gjson.Result) string {
	if !v.Exists() {
		return ""
	}
	s := fmt.Sprintf("%06d", int64(v.Int()))
	if len(s) != 6 {
		return ""
	}
	return s[0:2] + ":" + s[2:4] + ":" + s[4:6]
}

// PoolKinds 四个核心池（涨停、炸板、跌停、昨涨停）。
var PoolKinds = [...]string{"ZT", "ZB", "DT", "YZT"}

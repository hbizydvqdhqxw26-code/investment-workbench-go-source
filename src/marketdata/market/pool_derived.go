package market

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

// PrimaryThemeSplitters 涨停原因首词分隔符唯一真源（含半角/全角加号、顿号、竖线、中英文分号）。
// 桌面四池、筛选预设与 capability MCP 共用这一份定义，不再各自维护多套分隔符。
var PrimaryThemeSplitters = []string{"+", "＋", "、", "|", "；", ";"}

const limitPriceTolerance = 0.005

// PrimaryThemeToken 从涨停原因提取首个主线题材；缺失或仅含分隔符时返回空串（绝不伪造「其他」）。
func PrimaryThemeToken(reason string) string {
	s := strings.TrimSpace(reason)
	if s == "" {
		return ""
	}
	cut := -1
	for _, sep := range PrimaryThemeSplitters {
		if idx := strings.Index(s, sep); idx >= 0 && (cut < 0 || idx < cut) {
			cut = idx
		}
	}
	if cut >= 0 {
		s = strings.TrimSpace(s[:cut])
	}
	return s
}

// PoolSealStructure 涨停封板结构（严格区分未知与真实 0；炸板池缺失时 Broken 为 nil）。
type PoolSealStructure struct {
	Unopened     int      `json:"unopened"`
	ReSealed     int      `json:"re_sealed"`
	Broken       *int     `json:"broken,omitempty"`
	Unknown      int      `json:"unknown"`
	Known        int      `json:"known"`
	OneWordCount int      `json:"one_word_count"`
	OneWordNames []string `json:"one_word_names,omitempty"`
}

// PoolFirstSealBuckets 涨停首封时段分桶（早盘前5分 / 上午盘前段 / 午盘前 / 午盘后；午盘分界取 TradingSessionBounds）。
type PoolFirstSealBuckets struct {
	Before0935     int `json:"before_0935"`
	From0935To1030 int `json:"0935_1030"`
	From1030To1300 int `json:"1030_1300"`
	After1300      int `json:"after_1300"`
	Unknown        int `json:"unknown"`
	Known          int `json:"known"`
}

// PoolYztOutcome 昨日涨停今日去向（连板严格走 PoolStockPromotion，跌停严格走跌停池+分板块跌停幅）。
type PoolYztOutcome struct {
	Total         int      `json:"total"`
	LimitUp       int      `json:"limit_up"`
	Red           int      `json:"red"`
	Green         int      `json:"green"`
	LimitDown     int      `json:"limit_down"`
	BigLoss       int      `json:"big_loss"`
	Drop5         *int     `json:"drop5,omitempty"`
	LimitOrDrop98 *int     `json:"limit_or_drop98,omitempty"`
	AvgPct        *float64 `json:"avg_pct,omitempty"`
	RedRate       *float64 `json:"red_rate,omitempty"`
}

// PoolStockBrief 封单王、高标与题材成员的精简视图。
type PoolStockBrief struct {
	Code            string   `json:"code"`
	Name            string   `json:"name"`
	Boards          int      `json:"boards"`
	BoardType       string   `json:"board_type,omitempty"`
	FirstSeal       string   `json:"first_seal,omitempty"`
	SealFund        *float64 `json:"seal_fund,omitempty"`
	SealFundWan     *float64 `json:"seal_fund_wan,omitempty"`
	AmountYi        *float64 `json:"amount_yi,omitempty"`
	SealMVRatioPct  *float64 `json:"seal_mv_ratio_pct,omitempty"`
	SealAmountRatio *float64 `json:"seal_amount_ratio,omitempty"`
	Reason          string   `json:"reason,omitempty"`
}

// PoolThemeGroup 真实主线题材归组（缺原因的股票被隔离在 ThemeMissingCount，绝不混入排榜与占比）。
type PoolThemeGroup struct {
	Name       string           `json:"name"`
	Count      int              `json:"count"`
	SharePct   float64          `json:"share_pct"`
	MaxBoard   *int             `json:"max_board,omitempty"`
	Amount     *float64         `json:"amount,omitempty"`
	LeaderCode string           `json:"leader_code"`
	LeaderName string           `json:"leader_name"`
	Codes      []string         `json:"codes,omitempty"`
	Members    []PoolStockBrief `json:"members,omitempty"`
}

// PoolIndustryGroup 真实涨停行业归组（缺行业的股票被隔离在 IndustryMissingCount）。
type PoolIndustryGroup struct {
	Name     string  `json:"name"`
	Count    int     `json:"count"`
	SharePct float64 `json:"share_pct"`
}

// PoolPromotionRung 合并后的连板晋级阶梯（高板在上、首板在下，已补齐中间断层板位）。
type PoolPromotionRung struct {
	Boards        int      `json:"boards"`
	Label         string   `json:"label"`
	TodayCount    int      `json:"today_count"`
	PrevBaseCount *int     `json:"prev_base_count,omitempty"`
	PromoRate     *float64 `json:"promo_rate,omitempty"`
	PrevAvgPct    *float64 `json:"prev_avg_pct,omitempty"`
	Names         []string `json:"names,omitempty"`
	Codes         []string `json:"codes,omitempty"`
}

// PoolLadderTheme 连板股（≥2 板）高频主线题材（供天梯顶部一键高亮）。
type PoolLadderTheme struct {
	Name     string   `json:"name"`
	Count    int      `json:"count"`
	MaxBoard int      `json:"max_board"`
	Codes    []string `json:"codes,omitempty"`
}

// PoolDerived 四池快照的后端单一衍生读数（桌面端、MCP 与 CLI 共用，前端零重算）。
type PoolDerived struct {
	SealStructure        *PoolSealStructure    `json:"seal_structure,omitempty"`
	FirstSealBuckets     *PoolFirstSealBuckets `json:"first_seal_buckets,omitempty"`
	YztOutcome           *PoolYztOutcome       `json:"yzt_outcome,omitempty"`
	Themes               []PoolThemeGroup      `json:"themes,omitempty"`
	Top3ThemeSharePct    *float64              `json:"top3_theme_share_pct,omitempty"`
	ThemeMissingCount    int                   `json:"theme_missing_count,omitempty"`
	ThemeUnavailable     bool                  `json:"theme_unavailable,omitempty"`
	Industries           []PoolIndustryGroup   `json:"industries,omitempty"`
	Top3IndustrySharePct *float64              `json:"top3_industry_share_pct,omitempty"`
	IndustryMissingCount int                   `json:"industry_missing_count,omitempty"`
	SealKing             *PoolStockBrief       `json:"seal_king,omitempty"`
	HighBoardStocks      []PoolStockBrief      `json:"high_board_stocks,omitempty"`
	PromotionRungs       []PoolPromotionRung   `json:"promotion_rungs,omitempty"`
	LadderThemes         []PoolLadderTheme     `json:"ladder_themes,omitempty"`
}

// LadderSummary 近 N 日连板天梯的后端单一周期摘要（桌面端与 capability 共用）。
type LadderSummary struct {
	LatestDate     string `json:"latest_date,omitempty"`
	LatestMaxBoard *int   `json:"latest_max_board,omitempty"`
	PrevMaxBoard   *int   `json:"prev_max_board,omitempty"`
	HeightDelta    *int   `json:"height_delta,omitempty"`
	PeriodMaxBoard int    `json:"period_max_board"`
	LatestTotal    *int   `json:"latest_total,omitempty"`
	PrevTotal      *int   `json:"prev_total,omitempty"`
	PhaseLabel     string `json:"phase_label,omitempty"`
	HeightSeries   []int  `json:"height_series,omitempty"`
	ZtSeries       []int  `json:"zt_series,omitempty"`
	LianBanSeries  []int  `json:"lian_ban_series,omitempty"`
}

// DerivePoolSnapshot 由四池原始快照一次性计算全部衍生读数（无副作用、可复算）。
func DerivePoolSnapshot(snap *PoolSnapshot, have map[string]bool) *PoolDerived {
	if snap == nil {
		return nil
	}
	if have == nil {
		have = InferHavePools(snap)
	}
	haveZT := have["ZT"] && snap.Errors["ZT"] == ""
	haveZB := have["ZB"] && snap.Errors["ZB"] == ""
	haveDT := have["DT"] && snap.Errors["DT"] == ""
	haveYZT := have["YZT"] && snap.Errors["YZT"] == ""
	thsErr := snap.Errors["THS"] != ""

	d := &PoolDerived{}
	if haveZT {
		d.SealStructure = deriveSealStructure(snap.ZT, snap.ZB, haveZB)
		d.FirstSealBuckets = deriveFirstSealBuckets(snap.ZT)
		d.SealKing = deriveSealKing(snap.ZT)
		d.HighBoardStocks = deriveHighBoardStocks(snap.ZT, snap.Counts.MaxBoard)
		d.Themes, d.Top3ThemeSharePct, d.ThemeMissingCount, d.ThemeUnavailable = derivePoolThemes(snap.ZT, thsErr)
		d.Industries, d.Top3IndustrySharePct, d.IndustryMissingCount = derivePoolIndustries(snap.ZT)
		d.LadderThemes = deriveLadderThemes(snap.ZT, 6)
		d.PromotionRungs = derivePromotionRungs(snap.Ladder, snap.Promotion)
	}
	if haveYZT {
		d.YztOutcome = deriveYztOutcome(snap.YZT, snap.DT, haveDT, snap.Date, snap.Counts)
	}
	return d
}

// EnsurePoolSnapshotDerived 保障旧定稿归档补全新增计数与衍生读数，且在行业表二次补齐后刷新行业分布；
// 全部在切片与指针副本上操作，绝不修改共享缓存里的原始对象。
func EnsurePoolSnapshotDerived(snap *PoolSnapshot, ztIndustryChanged bool) {
	if snap == nil {
		return
	}
	if snap.Derived == nil {
		have := InferHavePools(snap)
		if have["YZT"] && len(snap.YZT) > 0 {
			snap.YZT = append([]PoolStock(nil), snap.YZT...)
			populateYZTPromotion(snap.YZT, snap.ZT, have["ZT"])
		}
		if have["ZT"] || have["ZB"] || have["DT"] || have["YZT"] {
			snap.Counts = poolCounts(snap.ZT, snap.ZB, snap.DT, snap.YZT)
		}
		snap.Derived = DerivePoolSnapshot(snap, have)
		return
	}
	if ztIndustryChanged && snap.Errors["ZT"] == "" {
		cp := *snap.Derived
		cp.Industries, cp.Top3IndustrySharePct, cp.IndustryMissingCount = derivePoolIndustries(snap.ZT)
		snap.Derived = &cp
	}
}

// InferHavePools 从已有快照字段反推哪些核心池已取到（兼容旧定稿 JSON 无 have map 的场景）。
func InferHavePools(snap *PoolSnapshot) map[string]bool {
	if snap == nil {
		return map[string]bool{}
	}
	return map[string]bool{
		"ZT":  snap.ZT != nil && snap.Errors["ZT"] == "",
		"ZB":  snap.ZB != nil && snap.Errors["ZB"] == "",
		"DT":  snap.DT != nil && snap.Errors["DT"] == "",
		"YZT": snap.YZT != nil && snap.Errors["YZT"] == "",
	}
}

func bareCode6(code string) string {
	s := strings.TrimSpace(code)
	if len(s) >= 6 {
		return s[len(s)-6:]
	}
	return s
}

// IsOneWordPoolStock 判断涨停池个股是否一字板（供封板结构与跨日承接共用，不重复手写）。
func IsOneWordPoolStock(r PoolStock) bool {
	if strings.Contains(r.BoardType, "一字") {
		return true
	}
	return r.Amplitude != nil && *r.Amplitude <= 0.01 && (r.SealBreaks == nil || *r.SealBreaks == 0)
}

func deriveSealStructure(zt, zb []PoolStock, haveZB bool) *PoolSealStructure {
	if len(zt) == 0 && !haveZB {
		return nil
	}
	out := &PoolSealStructure{}
	for _, r := range zt {
		if r.SealBreaks == nil {
			out.Unknown++
		} else {
			out.Known++
			if *r.SealBreaks == 0 {
				out.Unopened++
			} else {
				out.ReSealed++
			}
		}
		if IsOneWordPoolStock(r) {
			out.OneWordCount++
			if len(out.OneWordNames) < 15 {
				out.OneWordNames = append(out.OneWordNames, r.Name)
			}
		}
	}
	if haveZB {
		broken := len(zb)
		out.Broken = &broken
	}
	return out
}

func deriveFirstSealBuckets(zt []PoolStock) *PoolFirstSealBuckets {
	if len(zt) == 0 {
		return nil
	}
	out := &PoolFirstSealBuckets{}
	b := TradingSessionBounds()
	afternoonStart := fmt.Sprintf("%02d:%02d", b.AfternoonOpen/60, b.AfternoonOpen%60)
	for _, r := range zt {
		s := strings.TrimSpace(r.FirstSeal)
		if len(s) < 5 {
			out.Unknown++
			continue
		}
		out.Known++
		hm := s[:5]
		switch {
		case hm <= "09:35":
			out.Before0935++
		case hm <= "10:30":
			out.From0935To1030++
		case hm <= afternoonStart:
			out.From1030To1300++
		default:
			out.After1300++
		}
	}
	if out.Known == 0 {
		return nil
	}
	return out
}

// PoolStockSealRatios 从池内原始字段计算封单(万)、成交额(亿)、封流比(%)与封成比(倍)；任一原始值缺失或分母非正时留 nil。
func PoolStockSealRatios(r PoolStock) (sealFundWan, amountYi, sealMVRatioPct, sealAmountRatio *float64) {
	validPos := func(p *float64) (float64, bool) {
		if p == nil || math.IsNaN(*p) || math.IsInf(*p, 0) || *p <= 0 {
			return 0, false
		}
		return *p, true
	}
	if amt, ok := validPos(r.Amount); ok {
		v := math.Round(amt/1e8*100) / 100
		amountYi = &v
	}
	if r.SealFund != nil && !math.IsNaN(*r.SealFund) && !math.IsInf(*r.SealFund, 0) {
		sf := *r.SealFund
		wan := math.Round(sf/1e4*10) / 10
		sealFundWan = &wan
		if sf > 0 {
			if mv, ok := validPos(r.FloatMV); ok {
				v := math.Round(sf/mv*100*100) / 100
				sealMVRatioPct = &v
			}
			if amt, ok := validPos(r.Amount); ok {
				v := math.Round(sf/amt*100) / 100
				sealAmountRatio = &v
			}
		}
	}
	return sealFundWan, amountYi, sealMVRatioPct, sealAmountRatio
}

func stockBrief(r PoolStock) PoolStockBrief {
	boards := 0
	if r.BoardCount != nil && *r.BoardCount > 0 {
		boards = *r.BoardCount
	}
	var sf *float64
	if r.SealFund != nil && !math.IsNaN(*r.SealFund) && !math.IsInf(*r.SealFund, 0) {
		v := *r.SealFund
		sf = &v
	}
	sfWan, amtYi, sealMVRatio, sealAmtRatio := PoolStockSealRatios(r)
	return PoolStockBrief{
		Code:            r.Code,
		Name:            r.Name,
		Boards:          boards,
		BoardType:       r.BoardType,
		FirstSeal:       r.FirstSeal,
		SealFund:        sf,
		SealFundWan:     sfWan,
		AmountYi:        amtYi,
		SealMVRatioPct:  sealMVRatio,
		SealAmountRatio: sealAmtRatio,
		Reason:          r.Reason,
	}
}

func deriveSealKing(zt []PoolStock) *PoolStockBrief {
	var best *PoolStock
	for i := range zt {
		sf := zt[i].SealFund
		if sf == nil || math.IsNaN(*sf) || math.IsInf(*sf, 0) || *sf <= 0 {
			continue
		}
		if best == nil || *sf > *best.SealFund {
			best = &zt[i]
		}
	}
	if best == nil {
		return nil
	}
	b := stockBrief(*best)
	return &b
}

func deriveHighBoardStocks(zt []PoolStock, maxBoard int) []PoolStockBrief {
	if maxBoard <= 0 {
		for _, r := range zt {
			if r.BoardCount != nil && *r.BoardCount > maxBoard {
				maxBoard = *r.BoardCount
			}
		}
	}
	if maxBoard <= 0 {
		return nil
	}
	var out []PoolStockBrief
	for _, r := range zt {
		if r.BoardCount != nil && *r.BoardCount == maxBoard {
			out = append(out, stockBrief(r))
		}
	}
	return out
}

func derivePoolThemes(zt []PoolStock, thsErr bool) (groups []PoolThemeGroup, top3Share *float64, missing int, unavailable bool) {
	if len(zt) == 0 {
		return nil, nil, 0, thsErr
	}
	byName := map[string][]PoolStock{}
	for _, r := range zt {
		tok := PrimaryThemeToken(r.Reason)
		if tok == "" {
			missing++
			continue
		}
		byName[tok] = append(byName[tok], r)
	}
	if len(byName) == 0 {
		return nil, nil, missing, true
	}
	total := float64(len(zt))
	groups = make([]PoolThemeGroup, 0, len(byName))
	for name, list := range byName {
		sort.SliceStable(list, func(i, j int) bool {
			ai, aj := list[i].BoardCount, list[j].BoardCount
			if ai != nil && aj != nil && *ai != *aj {
				return *ai > *aj
			}
			if (ai != nil) != (aj != nil) {
				return ai != nil
			}
			fi, fj := list[i].FirstSeal, list[j].FirstSeal
			if fi == "" {
				fi = "99:99:99"
			}
			if fj == "" {
				fj = "99:99:99"
			}
			if fi != fj {
				return fi < fj
			}
			sfi, sfj := 0.0, 0.0
			if list[i].SealFund != nil {
				sfi = *list[i].SealFund
			}
			if list[j].SealFund != nil {
				sfj = *list[j].SealFund
			}
			if sfi != sfj {
				return sfi > sfj
			}
			return list[i].Code < list[j].Code
		})
		var maxB *int
		var sumAmt float64
		hasAmt := false
		codes := make([]string, 0, len(list))
		members := make([]PoolStockBrief, 0, min(len(list), 20))
		for idx, r := range list {
			codes = append(codes, r.Code)
			if r.BoardCount != nil && (maxB == nil || *r.BoardCount > *maxB) {
				v := *r.BoardCount
				maxB = &v
			}
			if r.Amount != nil && !math.IsNaN(*r.Amount) && !math.IsInf(*r.Amount, 0) {
				sumAmt += *r.Amount
				hasAmt = true
			}
			if idx < 20 {
				members = append(members, stockBrief(r))
			}
		}
		var amountPtr *float64
		if hasAmt {
			v := sumAmt
			amountPtr = &v
		}
		groups = append(groups, PoolThemeGroup{
			Name:       name,
			Count:      len(list),
			SharePct:   math.Round(float64(len(list))*1000/total) / 10,
			MaxBoard:   maxB,
			Amount:     amountPtr,
			LeaderCode: list[0].Code,
			LeaderName: list[0].Name,
			Codes:      codes,
			Members:    members,
		})
	}
	sort.SliceStable(groups, func(i, j int) bool {
		if groups[i].Count != groups[j].Count {
			return groups[i].Count > groups[j].Count
		}
		mi, mj := 0, 0
		if groups[i].MaxBoard != nil {
			mi = *groups[i].MaxBoard
		}
		if groups[j].MaxBoard != nil {
			mj = *groups[j].MaxBoard
		}
		if mi != mj {
			return mi > mj
		}
		return groups[i].Name < groups[j].Name
	})
	topCount := 0
	for i := 0; i < len(groups) && i < 3; i++ {
		topCount += groups[i].Count
	}
	share := math.Round(float64(topCount)*1000/total) / 10
	return groups, &share, missing, thsErr
}

func derivePoolIndustries(zt []PoolStock) (groups []PoolIndustryGroup, top3Share *float64, missing int) {
	if len(zt) == 0 {
		return nil, nil, 0
	}
	counts := map[string]int{}
	for _, r := range zt {
		ind := strings.TrimSpace(r.Industry)
		if ind == "" {
			missing++
			continue
		}
		counts[ind]++
	}
	if len(counts) == 0 {
		return nil, nil, missing
	}
	total := float64(len(zt))
	groups = make([]PoolIndustryGroup, 0, len(counts))
	for name, cnt := range counts {
		groups = append(groups, PoolIndustryGroup{
			Name:     name,
			Count:    cnt,
			SharePct: math.Round(float64(cnt)*1000/total) / 10,
		})
	}
	sort.SliceStable(groups, func(i, j int) bool {
		if groups[i].Count != groups[j].Count {
			return groups[i].Count > groups[j].Count
		}
		return groups[i].Name < groups[j].Name
	})
	topCount := 0
	for i := 0; i < len(groups) && i < 3; i++ {
		topCount += groups[i].Count
	}
	share := math.Round(float64(topCount)*1000/total) / 10
	return groups, &share, missing
}

func deriveLadderThemes(zt []PoolStock, limit int) []PoolLadderTheme {
	if len(zt) == 0 {
		return nil
	}
	type acc struct {
		maxBoard int
		codes    []string
	}
	byName := map[string]*acc{}
	for _, r := range zt {
		if r.BoardCount == nil || *r.BoardCount < 2 {
			continue
		}
		tok := PrimaryThemeToken(r.Reason)
		if tok == "" {
			continue
		}
		a := byName[tok]
		if a == nil {
			a = &acc{}
			byName[tok] = a
		}
		if *r.BoardCount > a.maxBoard {
			a.maxBoard = *r.BoardCount
		}
		a.codes = append(a.codes, bareCode6(r.Code))
	}
	if len(byName) == 0 {
		return nil
	}
	out := make([]PoolLadderTheme, 0, len(byName))
	for name, a := range byName {
		out = append(out, PoolLadderTheme{
			Name:     name,
			Count:    len(a.codes),
			MaxBoard: a.maxBoard,
			Codes:    a.codes,
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].MaxBoard != out[j].MaxBoard {
			return out[i].MaxBoard > out[j].MaxBoard
		}
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Name < out[j].Name
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

func derivePromotionRungs(ladder []LadderStep, promo []PromotionRow) []PoolPromotionRung {
	if len(ladder) == 0 && len(promo) == 0 {
		return nil
	}
	byBoard := make(map[int]LadderStep, len(ladder))
	maxB := 1
	for _, s := range ladder {
		byBoard[s.Boards] = s
		if s.Boards > maxB {
			maxB = s.Boards
		}
	}
	promoByTarget := make(map[int]PromotionRow, len(promo))
	for _, p := range promo {
		target := p.PrevBoard + 1
		promoByTarget[target] = p
		if target > maxB && p.Promoted > 0 {
			maxB = target
		}
	}
	rungs := make([]PoolPromotionRung, 0, maxB)
	for b := maxB; b >= 1; b-- {
		step := byBoard[b]
		label := fmt.Sprintf("%d板", b)
		if b == 1 {
			label = "首板"
		}
		rung := PoolPromotionRung{
			Boards:     b,
			Label:      label,
			TodayCount: step.Count,
			Names:      step.Names,
			Codes:      step.Codes,
		}
		if p, ok := promoByTarget[b]; ok {
			base := p.Total
			rung.PrevBaseCount = &base
			if b > 1 {
				rate := p.Rate
				avg := p.AvgChange
				rung.PromoRate = &rate
				rung.PrevAvgPct = &avg
			}
		}
		rungs = append(rungs, rung)
	}
	return rungs
}

// isPoolStockLimitDown 判定昨涨停成员今日是否跌停：优先认当日跌停池，其次按分板块涨跌幅限制判定，绝不把 20cm/30cm 跌 10% 误判为跌停。
func isPoolStockLimitDown(r PoolStock, dtSet map[string]bool, date string) bool {
	if dtSet[bareCode6(r.Code)] {
		return true
	}
	if r.ChangePct == nil || IsIPOWithoutPriceLimit(r.Code, r.Name, date) {
		return false
	}
	limitPct := LimitPctFor(r.Code, r.Name, date)
	if limitPct <= 0 {
		return false
	}
	return *r.ChangePct <= -(float64(limitPct) - 0.2)
}

func deriveYztOutcome(yzt, dt []PoolStock, haveDT bool, date string, counts PoolCounts) *PoolYztOutcome {
	if len(yzt) == 0 {
		return nil
	}
	dtSet := make(map[string]bool, len(dt))
	if haveDT {
		for _, r := range dt {
			dtSet[bareCode6(r.Code)] = true
		}
	}
	out := &PoolYztOutcome{}
	sumPct := 0.0
	validPct := 0
	drop5 := 0
	limitOrDrop98 := 0
	pctComplete := true
	normDate := date
	if len(normDate) == 8 {
		normDate = normDate[0:4] + "-" + normDate[4:6] + "-" + normDate[6:8]
	}

	for _, r := range yzt {
		if r.ChangePct == nil || math.IsNaN(*r.ChangePct) || math.IsInf(*r.ChangePct, 0) {
			pctComplete = false
			continue
		}
		pct := *r.ChangePct
		validPct++
		sumPct += pct
		if pct <= -5.0 {
			drop5++
			out.BigLoss++
		}
		if dtSet[bareCode6(r.Code)] || pct <= -9.8 {
			limitOrDrop98++
		}
		if promoted, known := PoolStockPromotion(r); known && promoted {
			out.LimitUp++
		} else if isPoolStockLimitDown(r, dtSet, normDate) {
			out.LimitDown++
		} else if pct > 0 {
			out.Red++
		} else {
			out.Green++
		}
	}
	out.Total = out.LimitUp + out.Red + out.Green + out.LimitDown
	if out.Total == 0 {
		return nil
	}
	if pctComplete {
		d5 := drop5
		out.Drop5 = &d5
		if haveDT {
			l98 := limitOrDrop98
			out.LimitOrDrop98 = &l98
		}
	}
	avg := sumPct / float64(validPct)
	if counts.YZT > 0 && validPct == counts.YZT {
		avg = counts.YAvgChange
	}
	out.AvgPct = &avg
	redRate := float64(out.LimitUp+out.Red) / float64(out.Total) * 100
	if counts.YZT > 0 && validPct == counts.YZT {
		redRate = counts.YRedRate
	}
	out.RedRate = &redRate
	return out
}

// SummarizeLadderDays 从最新在前的连板天梯日序列计算周期摘要（桌面端与 capability 共用）。
func SummarizeLadderDays(days []LadderDay) *LadderSummary {
	if len(days) == 0 {
		return nil
	}
	out := &LadderSummary{
		HeightSeries:  make([]int, 0, len(days)),
		ZtSeries:      make([]int, 0, len(days)),
		LianBanSeries: make([]int, 0, len(days)),
	}
	// HeightSeries / ZtSeries / LianBanSeries 按时间从旧到新排列。
	for i := len(days) - 1; i >= 0; i-- {
		mb, lb := LadderDayMetrics(days[i])
		if mb > out.PeriodMaxBoard {
			out.PeriodMaxBoard = mb
		}
		out.HeightSeries = append(out.HeightSeries, mb)
		out.ZtSeries = append(out.ZtSeries, days[i].Total)
		out.LianBanSeries = append(out.LianBanSeries, lb)
	}
	latestMB, _ := LadderDayMetrics(days[0])
	latestTotal := days[0].Total
	out.LatestDate = days[0].Date
	out.LatestMaxBoard = &latestMB
	out.LatestTotal = &latestTotal
	if len(days) >= 2 {
		prevMB, _ := LadderDayMetrics(days[1])
		prevTotal := days[1].Total
		delta := latestMB - prevMB
		out.PrevMaxBoard = &prevMB
		out.PrevTotal = &prevTotal
		out.HeightDelta = &delta
		switch {
		case delta > 0:
			out.PhaseLabel = "高度拓展"
		case delta < 0:
			out.PhaseLabel = "高度压缩"
		default:
			out.PhaseLabel = "高位震荡"
		}
	}
	return out
}

// LadderDayMetrics 计算单日连板天梯的最高连板高度与连板家数（≥2 板）。
func LadderDayMetrics(d LadderDay) (maxBoard, lianBan int) {
	for _, s := range d.Steps {
		if s.Count > 0 && s.Boards > maxBoard {
			maxBoard = s.Boards
		}
		if s.Boards >= 2 {
			lianBan += s.Count
		}
	}
	return maxBoard, lianBan
}

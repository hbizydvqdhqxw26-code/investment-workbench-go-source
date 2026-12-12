package capability

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/pools"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/quotes"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/screener"
)

type poolThemeBucket struct {
	Name       string          `json:"name"`
	Count      int             `json:"count"`
	SharePct   float64         `json:"share_pct"`
	MaxBoard   int             `json:"max_board"`
	LeaderCode string          `json:"leader_code,omitempty"`
	LeaderName string          `json:"leader_name,omitempty"`
	Members    []poolBriefItem `json:"members,omitempty"`
}

type poolBriefItem struct {
	Code            string   `json:"code"`
	Name            string   `json:"name"`
	Boards          int      `json:"boards"`
	BoardType       string   `json:"board_type,omitempty"`
	FirstSeal       string   `json:"first_seal,omitempty"`
	SealFundWan     *float64 `json:"seal_fund_wan,omitempty"`
	AmountYi        *float64 `json:"amount_yi,omitempty"`
	SealMVRatioPct  *float64 `json:"seal_mv_ratio_pct,omitempty"`
	SealAmountRatio *float64 `json:"seal_amount_ratio,omitempty"`
	Reason          string   `json:"reason,omitempty"`
}

type poolIndustryBucket struct {
	Name     string  `json:"name"`
	Count    int     `json:"count"`
	SharePct float64 `json:"share_pct"`
}

type poolCrossDayTransitions struct {
	PrevZBTotal          int      `json:"prev_zb_total"`
	PrevZBToZT           int      `json:"prev_zb_to_zt"`
	PrevZBToZTNames      []string `json:"prev_zb_to_zt_names,omitempty"`
	PrevZBToDT           int      `json:"prev_zb_to_dt"`
	PrevZBEvaluated      int      `json:"prev_zb_evaluated"`
	PrevZBRedRate        *float64 `json:"prev_zb_red_rate"`
	PrevZBAvgChange      *float64 `json:"prev_zb_avg_change"`
	PrevDTToDT           int      `json:"prev_dt_to_dt"`
	PrevDTToDTNames      []string `json:"prev_dt_to_dt_names,omitempty"`
	PrevDTEvaluated      int      `json:"prev_dt_evaluated"`
	PrevDTRedRate        *float64 `json:"prev_dt_red_rate"`
	PrevDTAvgChange      *float64 `json:"prev_dt_avg_change"`
	PrevOneWordEvaluated int      `json:"prev_oneword_evaluated"`
	PrevOneWordRedRate   *float64 `json:"prev_oneword_red_rate"`
	PrevOneWordAvgChange *float64 `json:"prev_oneword_avg_change"`
	PrevDate             string   `json:"prev_date"`
	PrevDTTotal          int      `json:"prev_dt_total"`
	PrevDTToZT           int      `json:"prev_dt_to_zt"`
	PrevDTToZTRate       *float64 `json:"prev_dt_to_zt_rate,omitempty"`
	PrevDTToZTNames      []string `json:"prev_dt_to_zt_names,omitempty"`
	PrevOneWordTotal     int      `json:"prev_oneword_total"`
	PrevOneWordToZT      int      `json:"prev_oneword_to_zt"`
	PrevOneWordToZB      int      `json:"prev_oneword_to_zb"`
	PrevOneWordToDT      int      `json:"prev_oneword_to_dt"`
	PrevOneWordDTList    []string `json:"prev_oneword_dt_names,omitempty"`
}

func derivedOf(snap market.PoolSnapshot) *market.PoolDerived {
	if snap.Derived != nil {
		return snap.Derived
	}
	return market.DerivePoolSnapshot(&snap, nil)
}

func toPoolBrief(b market.PoolStockBrief) poolBriefItem {
	return poolBriefItem{
		Code:            b.Code,
		Name:            b.Name,
		Boards:          b.Boards,
		BoardType:       b.BoardType,
		FirstSeal:       b.FirstSeal,
		SealFundWan:     b.SealFundWan,
		AmountYi:        b.AmountYi,
		SealMVRatioPct:  b.SealMVRatioPct,
		SealAmountRatio: b.SealAmountRatio,
		Reason:          b.Reason,
	}
}

func toPoolThemeBuckets(groups []market.PoolThemeGroup, memberLimit int) []poolThemeBucket {
	out := make([]poolThemeBucket, 0, len(groups))
	for _, g := range groups {
		mb := 0
		if g.MaxBoard != nil {
			mb = *g.MaxBoard
		}
		n := len(g.Members)
		if memberLimit > 0 && n > memberLimit {
			n = memberLimit
		}
		members := make([]poolBriefItem, 0, n)
		for i := 0; i < n; i++ {
			members = append(members, toPoolBrief(g.Members[i]))
		}
		out = append(out, poolThemeBucket{
			Name:       g.Name,
			Count:      g.Count,
			SharePct:   g.SharePct,
			MaxBoard:   mb,
			LeaderCode: g.LeaderCode,
			LeaderName: g.LeaderName,
			Members:    members,
		})
	}
	return out
}

func toPoolIndustryBuckets(groups []market.PoolIndustryGroup, limit int) []poolIndustryBucket {
	n := len(groups)
	if limit > 0 && n > limit {
		n = limit
	}
	out := make([]poolIndustryBucket, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, poolIndustryBucket{
			Name:     groups[i].Name,
			Count:    groups[i].Count,
			SharePct: groups[i].SharePct,
		})
	}
	return out
}

type poolYztBreakdownBucket struct {
	Bucket           string   `json:"bucket"`
	Label            string   `json:"label"`
	Total            int      `json:"total"`
	Evaluated        int      `json:"evaluated"`
	Promoted         int      `json:"promoted"`
	PromoRatePct     *float64 `json:"promo_rate_pct"`
	Red              int      `json:"red"`
	RedRatePct       *float64 `json:"red_rate_pct"`
	LimitDown        int      `json:"limit_down"`
	AvgChangePct     *float64 `json:"avg_change_pct"`
	MedianChangePct  *float64 `json:"median_change_pct"`
	MedianAmtRatio1d *float64 `json:"median_amt_ratio_1d,omitempty"`
}

type poolYztBreakdown struct {
	Total         int                      `json:"total"`
	PrevZTMatched int                      `json:"prev_zt_matched"`
	ByFirstSeal   []poolYztBreakdownBucket `json:"by_first_seal"`
	ByFloatMV     []poolYztBreakdownBucket `json:"by_float_mv"`
	ByBoardType   []poolYztBreakdownBucket `json:"by_board_type"`
	ByPrevBoard   []poolYztBreakdownBucket `json:"by_prev_board"`
}

type yztBucketSpec struct {
	key, label string
	optional   bool
}

type yztBucketAcc struct {
	spec      yztBucketSpec
	total     int
	promoted  int
	red       int
	limitDown int
	changes   []float64
	amtRatios []float64
}

func (a *yztBucketAcc) finish() poolYztBreakdownBucket {
	out := poolYztBreakdownBucket{
		Bucket:    a.spec.key,
		Label:     a.spec.label,
		Total:     a.total,
		Evaluated: len(a.changes),
		Promoted:  a.promoted,
		Red:       a.red,
		LimitDown: a.limitDown,
	}
	if a.total > 0 {
		pr := roundTo(float64(a.promoted)*100/float64(a.total), 1)
		out.PromoRatePct = &pr
	}
	if n := len(a.changes); n > 0 {
		rr := roundTo(float64(a.red)*100/float64(n), 1)
		out.RedRatePct = &rr
		sum := 0.0
		for _, c := range a.changes {
			sum += c
		}
		avg := roundTo(sum/float64(n), 2)
		out.AvgChangePct = &avg
		sort.Float64s(a.changes)
		var med float64
		if n%2 == 1 {
			med = a.changes[n/2]
		} else {
			med = (a.changes[n/2-1] + a.changes[n/2]) / 2
		}
		m := roundTo(med, 2)
		out.MedianChangePct = &m
	}
	if m := len(a.amtRatios); m > 0 {
		sort.Float64s(a.amtRatios)
		var med float64
		if m%2 == 1 {
			med = a.amtRatios[m/2]
		} else {
			med = (a.amtRatios[m/2-1] + a.amtRatios[m/2]) / 2
		}
		r := roundTo(med, 2)
		out.MedianAmtRatio1d = &r
	}
	return out
}

func computeYztBreakdown(snap, prevSnap market.PoolSnapshot) *poolYztBreakdown {
	if len(snap.YZT) == 0 {
		return nil
	}
	todayZT := make(map[string]bool, len(snap.ZT))
	for _, r := range snap.ZT {
		todayZT[contract.BareCode(r.Code)] = true
	}
	todayDT := make(map[string]bool, len(snap.DT))
	for _, r := range snap.DT {
		todayDT[contract.BareCode(r.Code)] = true
	}
	prevZT := make(map[string]market.PoolStock, len(prevSnap.ZT))
	for _, r := range prevSnap.ZT {
		prevZT[contract.BareCode(r.Code)] = r
	}

	b := market.TradingSessionBounds()
	afternoonStart := fmt.Sprintf("%02d:%02d", b.AfternoonOpen/60, b.AfternoonOpen%60)

	makeGroup := func(specs []yztBucketSpec) ([]*yztBucketAcc, map[string]*yztBucketAcc) {
		list := make([]*yztBucketAcc, 0, len(specs))
		byKey := make(map[string]*yztBucketAcc, len(specs))
		for _, sp := range specs {
			acc := &yztBucketAcc{spec: sp}
			list = append(list, acc)
			byKey[sp.key] = acc
		}
		return list, byKey
	}
	sealList, sealMap := makeGroup([]yztBucketSpec{
		{key: "before_0935", label: "09:35前"},
		{key: "0935_1030", label: "09:35-10:30"},
		{key: "1030_1300", label: "10:30-" + afternoonStart},
		{key: "after_1300", label: afternoonStart + "后"},
		{key: "unknown", label: "未知", optional: true},
	})
	mvList, mvMap := makeGroup([]yztBucketSpec{
		{key: "lt_50yi", label: "<50亿"},
		{key: "50_200yi", label: "50-200亿"},
		{key: "ge_200yi", label: ">=200亿"},
		{key: "unknown", label: "未知", optional: true},
	})
	typeList, typeMap := makeGroup([]yztBucketSpec{
		{key: "one_word", label: "一字板"},
		{key: "t_board", label: "T字板"},
		{key: "turnover", label: "换手板"},
		{key: "unknown", label: "未知", optional: true},
	})
	boardList, boardMap := makeGroup([]yztBucketSpec{
		{key: "board_1", label: "昨首板"},
		{key: "board_2", label: "昨2板"},
		{key: "board_3_plus", label: "昨3板+"},
		{key: "unknown", label: "未知", optional: true},
	})

	record := func(acc *yztBucketAcc, promoted, isDT bool, pct, amtRatio *float64) {
		acc.total++
		if promoted {
			acc.promoted++
		}
		if isDT {
			acc.limitDown++
		}
		if pct != nil && !math.IsNaN(*pct) && !math.IsInf(*pct, 0) {
			acc.changes = append(acc.changes, *pct)
			if *pct > 0 {
				acc.red++
			}
		}
		if amtRatio != nil && !math.IsNaN(*amtRatio) && !math.IsInf(*amtRatio, 0) && *amtRatio > 0 {
			acc.amtRatios = append(acc.amtRatios, *amtRatio)
		}
	}

	matched := 0
	for _, r := range snap.YZT {
		code := contract.BareCode(r.Code)
		prev, okPrev := prevZT[code]
		if okPrev {
			matched++
		}
		promoted := todayZT[code]
		isDT := todayDT[code]

		var amtRatio *float64
		if okPrev && r.Amount != nil && *r.Amount > 0 && prev.Amount != nil && *prev.Amount > 0 {
			ratio := *r.Amount / *prev.Amount
			amtRatio = &ratio
		}

		// 1. 昨首封时段
		seal := strings.TrimSpace(r.FirstSeal)
		if len(seal) < 5 && okPrev {
			seal = strings.TrimSpace(prev.FirstSeal)
		}
		sealKey := "unknown"
		if len(seal) >= 5 {
			hm := seal[:5]
			switch {
			case hm <= "09:35":
				sealKey = "before_0935"
			case hm <= "10:30":
				sealKey = "0935_1030"
			case hm <= afternoonStart:
				sealKey = "1030_1300"
			default:
				sealKey = "after_1300"
			}
		}
		record(sealMap[sealKey], promoted, isDT, r.ChangePct, amtRatio)

		// 2. 昨流通市值（严格取昨涨停池属性，不混用今日市值；未命中归未知）
		var mv *float64
		if okPrev {
			mv = prev.FloatMV
		}
		mvKey := "unknown"
		if mv != nil && *mv > 0 && !math.IsNaN(*mv) && !math.IsInf(*mv, 0) {
			mvYi := *mv / 1e8
			switch {
			case mvYi < 50:
				mvKey = "lt_50yi"
			case mvYi < 200:
				mvKey = "50_200yi"
			default:
				mvKey = "ge_200yi"
			}
		}
		record(mvMap[mvKey], promoted, isDT, r.ChangePct, amtRatio)

		// 3. 昨板型（严格取昨涨停池属性，不混用今日振幅/开板次数；未命中归未知）
		typeKey := "unknown"
		if okPrev {
			bt := strings.TrimSpace(prev.BoardType)
			switch {
			case market.IsOneWordPoolStock(prev):
				typeKey = "one_word"
			case strings.Contains(bt, "T") || strings.Contains(bt, "t"):
				typeKey = "t_board"
			case bt != "":
				typeKey = "turnover"
			}
		}
		record(typeMap[typeKey], promoted, isDT, r.ChangePct, amtRatio)

		// 4. 昨板数
		pb := 0
		if r.PrevBoard != nil && *r.PrevBoard > 0 {
			pb = *r.PrevBoard
		} else if okPrev && prev.BoardCount != nil && *prev.BoardCount > 0 {
			pb = *prev.BoardCount
		}
		boardKey := "unknown"
		switch {
		case pb == 1:
			boardKey = "board_1"
		case pb == 2:
			boardKey = "board_2"
		case pb >= 3:
			boardKey = "board_3_plus"
		}
		record(boardMap[boardKey], promoted, isDT, r.ChangePct, amtRatio)
	}

	collect := func(list []*yztBucketAcc) []poolYztBreakdownBucket {
		out := make([]poolYztBreakdownBucket, 0, len(list))
		for _, acc := range list {
			if acc.spec.optional && acc.total == 0 {
				continue
			}
			out = append(out, acc.finish())
		}
		return out
	}

	return &poolYztBreakdown{
		Total:         len(snap.YZT),
		PrevZTMatched: matched,
		ByFirstSeal:   collect(sealList),
		ByFloatMV:     collect(mvList),
		ByBoardType:   collect(typeList),
		ByPrevBoard:   collect(boardList),
	}
}

func poolTransitionChanges(ctx context.Context, snap, prev market.PoolSnapshot) map[string]float64 {
	day := normYMD10(snap.Date)
	wanted := map[string]bool{}
	for _, rows := range [][]market.PoolStock{prev.ZB, prev.DT} {
		for _, row := range rows {
			wanted[contract.BareCode(row.Code)] = true
		}
	}
	for _, row := range prev.ZT {
		if market.IsOneWordPoolStock(row) {
			wanted[contract.BareCode(row.Code)] = true
		}
	}
	changes := map[string]float64{}
	if len(wanted) == 0 {
		return changes
	}
	add := func(code string, pct float64) {
		key := contract.BareCode(code)
		if _, exists := changes[key]; wanted[key] && !exists && !math.IsNaN(pct) && !math.IsInf(pct, 0) {
			changes[key] = pct
		}
	}
	clock := resolve.SystemClock().ForContext(ctx)
	if settled, known := clock.SettlementOf(day, market.TDXDailyFinalizeAfter); !known || settled == resolve.Settled {
		rows, _ := sources.TDXDay(ctx, day, true)
		for _, row := range rows {
			_, kind, ok := contract.ClassifyCode(row.Market + row.Code)
			if row.PrevClose > 0 && row.Close > 0 && normYMD10(row.Date) == day && ok && kind == contract.KindStock {
				add(row.Code, (row.Close/row.PrevClose-1)*100)
			}
		}
	}
	for _, rows := range [][]market.PoolStock{snap.ZT, snap.ZB, snap.DT, snap.YZT} {
		for _, row := range rows {
			if row.ChangePct != nil {
				add(row.Code, *row.ChangePct)
			}
		}
	}
	if len(changes) < len(wanted) && !resolve.Offline(ctx) && day == clock.SessionDay(quotes.Spec().FinalizeAfter) {
		codes := make([]string, 0, len(wanted)-len(changes))
		for code := range wanted {
			if _, exists := changes[code]; !exists {
				if normalized, ok := contract.NormalizeQuoteCode(code); ok {
					codes = append(codes, normalized)
				}
			}
		}
		sort.Strings(codes)
		batch := market.ReadSecurityQuotes(ctx, nil, codes)
		for _, row := range batch.Rows {
			if normYMD10(row.Fields["日期"]) != day {
				continue
			}
			price, priceOK := contract.Num(row.Fields["当前价格"])
			prev, prevOK := contract.Num(row.Fields["昨日收盘价"])
			if !priceOK || !prevOK {
				continue
			}
			derived, ok := contract.DeriveQuoteRow(row.Code, false, &price, nil, &prev, nil, nil, nil)
			if ok && derived.ChangePct != nil {
				add(row.Code, *derived.ChangePct)
			}
		}
	}
	return changes
}

func poolCohortChanges(rows []market.PoolStock, changes map[string]float64) (int, *float64, *float64) {
	var evaluated, red int
	var total float64
	for _, row := range rows {
		if pct, ok := changes[contract.BareCode(row.Code)]; ok {
			evaluated++
			total += pct
			if pct > 0 {
				red++
			}
		}
	}
	if evaluated == 0 {
		return 0, nil, nil
	}
	rate, avg := float64(red)*100/float64(evaluated), total/float64(evaluated)
	return evaluated, &rate, &avg
}

func summarizePoolTransitions(snap, prevSnap market.PoolSnapshot, prevDate string, changes map[string]float64) *poolCrossDayTransitions {
	todayZT := make(map[string]string, len(snap.ZT))
	for _, r := range snap.ZT {
		todayZT[contract.BareCode(r.Code)] = r.Name
	}
	todayZB := make(map[string]string, len(snap.ZB))
	for _, r := range snap.ZB {
		todayZB[contract.BareCode(r.Code)] = r.Name
	}
	todayDT := make(map[string]string, len(snap.DT))
	for _, r := range snap.DT {
		todayDT[contract.BareCode(r.Code)] = r.Name
	}

	tr := &poolCrossDayTransitions{
		PrevDate:    prevDate,
		PrevDTTotal: len(prevSnap.DT),
		PrevZBTotal: len(prevSnap.ZB),
	}
	for _, r := range prevSnap.ZB {
		key := contract.BareCode(r.Code)
		if name, ok := todayZT[key]; ok {
			tr.PrevZBToZT++
			tr.PrevZBToZTNames = append(tr.PrevZBToZTNames, name)
		}
		if _, ok := todayDT[key]; ok {
			tr.PrevZBToDT++
		}
	}
	tr.PrevZBEvaluated, tr.PrevZBRedRate, tr.PrevZBAvgChange = poolCohortChanges(prevSnap.ZB, changes)
	tr.PrevDTEvaluated, tr.PrevDTRedRate, tr.PrevDTAvgChange = poolCohortChanges(prevSnap.DT, changes)
	for _, r := range prevSnap.DT {
		k := contract.BareCode(r.Code)
		if name, ok := todayZT[k]; ok {
			tr.PrevDTToZT++
			tr.PrevDTToZTNames = append(tr.PrevDTToZTNames, name)
		}
		if name, ok := todayDT[k]; ok {
			tr.PrevDTToDT++
			tr.PrevDTToDTNames = append(tr.PrevDTToDTNames, name)
		}
	}
	if tr.PrevDTTotal > 0 {
		rate := math.Round(float64(tr.PrevDTToZT)*1000/float64(tr.PrevDTTotal)) / 10
		tr.PrevDTToZTRate = &rate
	}
	var oneWord []market.PoolStock
	for _, r := range prevSnap.ZT {
		if !market.IsOneWordPoolStock(r) {
			continue
		}
		tr.PrevOneWordTotal++
		oneWord = append(oneWord, r)
		k := contract.BareCode(r.Code)
		if _, ok := todayZT[k]; ok {
			tr.PrevOneWordToZT++
		} else if _, ok := todayZB[k]; ok {
			tr.PrevOneWordToZB++
		} else if name, ok := todayDT[k]; ok {
			tr.PrevOneWordToDT++
			tr.PrevOneWordDTList = append(tr.PrevOneWordDTList, name)
		}
	}
	tr.PrevOneWordEvaluated, tr.PrevOneWordRedRate, tr.PrevOneWordAvgChange = poolCohortChanges(oneWord, changes)
	return tr
}

func normYMD10(raw string) string {
	s := strings.TrimSpace(raw)
	if len(s) == 8 && !strings.Contains(s, "-") {
		return s[:4] + "-" + s[4:6] + "-" + s[6:8]
	}
	if len(s) >= 10 && s[4] == '-' && s[7] == '-' {
		return s[:10]
	}
	return s
}

func findPrevSettledPool(ctx context.Context, curDate string) (market.PoolSnapshot, string) {
	normCur := normYMD10(curDate)
	prevDay := ""
	if p, err := resolve.SystemClock().ForContext(ctx).PrevTradingDay(normCur); err == nil && p != "" {
		prevDay = normYMD10(p)
	}
	if prevDay != "" {
		if snap, ok := pools.SettledOn(ctx, prevDay); ok {
			return snap, prevDay
		}
		if !resolve.Offline(ctx) {
			snap := poolSnapshotFn(ctx, prevDay)
			if normYMD10(snap.Date) == prevDay && snap.Status != contract.StatusUnavailable && (snap.ZT != nil || snap.DT != nil || snap.ZB != nil) {
				return snap, prevDay
			}
		}
		return market.PoolSnapshot{}, ""
	}
	// Fallback when calendar is unavailable: check locally stored TDX dates before normCur.
	dates, err := sources.TDXStoredDates(ctx, normCur, 5)
	if err == nil && len(dates) > 0 {
		sort.Strings(dates)
		for i := len(dates) - 1; i >= 0; i-- {
			d := normYMD10(dates[i])
			if d < normCur {
				if snap, ok := pools.SettledOn(ctx, d); ok {
					return snap, d
				}
			}
		}
	}
	return market.PoolSnapshot{}, ""
}

func poolStructureResult(ctx context.Context, snap market.PoolSnapshot, current poolCurrent, evidence map[string]any, gaps []string) *Result {
	d := derivedOf(snap)
	if d == nil {
		d = &market.PoolDerived{}
	}

	var sealMap map[string]any
	if ss := d.SealStructure; ss != nil {
		var broken any
		if ss.Broken != nil {
			broken = *ss.Broken
		}
		oneWordNames := ss.OneWordNames
		if oneWordNames == nil {
			oneWordNames = []string{}
		}
		sealMap = map[string]any{
			"unopened":       ss.Unopened,
			"re_sealed":      ss.ReSealed,
			"broken":         broken,
			"unknown":        ss.Unknown,
			"known":          ss.Known,
			"one_word_count": ss.OneWordCount,
			"one_word_names": oneWordNames,
		}
	}
	var buckets any
	if fs := d.FirstSealBuckets; fs != nil {
		buckets = map[string]int{
			"before_0935": fs.Before0935,
			"0935_1030":   fs.From0935To1030,
			"1030_1300":   fs.From1030To1300,
			"after_1300":  fs.After1300,
			"unknown":     fs.Unknown,
			"known":       fs.Known,
		}
	}
	var yztMap any
	if y := d.YztOutcome; y != nil {
		yztMap = map[string]any{
			"total":           y.Total,
			"limit_up":        y.LimitUp,
			"red":             y.Red,
			"green":           y.Green,
			"limit_down":      y.LimitDown,
			"big_loss":        y.BigLoss,
			"drop5":           y.Drop5,
			"limit_or_drop98": y.LimitOrDrop98,
			"avg_pct":         y.AvgPct,
			"red_rate":        y.RedRate,
		}
	}
	var sealKing *poolBriefItem
	if d.SealKing != nil {
		b := toPoolBrief(*d.SealKing)
		sealKing = &b
	}
	highStocks := make([]poolBriefItem, 0, len(d.HighBoardStocks))
	for _, s := range d.HighBoardStocks {
		highStocks = append(highStocks, toPoolBrief(s))
	}
	topThemes := toPoolThemeBuckets(d.Themes, 10)
	if len(topThemes) > 10 {
		topThemes = topThemes[:10]
	}

	var transitions *poolCrossDayTransitions
	var prevSnap market.PoolSnapshot
	if snap.Date != "" {
		var prevDate string
		prevSnap, prevDate = findPrevSettledPool(ctx, snap.Date)
		if prevDate != "" {
			transitions = summarizePoolTransitions(snap, prevSnap, prevDate, poolTransitionChanges(ctx, snap, prevSnap))
		}
	}
	yztBreakdown := computeYztBreakdown(snap, prevSnap)
	if transitions != nil && (transitions.PrevZBEvaluated < transitions.PrevZBTotal ||
		transitions.PrevDTEvaluated < transitions.PrevDTTotal ||
		transitions.PrevOneWordEvaluated < transitions.PrevOneWordTotal) {
		gaps = append(gaps, "昨炸板、昨跌停或昨一字板的当日涨幅覆盖不完整，均值及红盘率以 evaluated 为分母")
	}
	if d.ThemeUnavailable {
		gaps = append(gaps, "同花顺涨停原因未取到，主线题材与前3占比暂不可用")
	}
	return &Result{
		CurrentState: map[string]any{
			"date":                   current.Date,
			"counts":                 current.Counts,
			"ladder":                 current.Ladder,
			"promotion":              current.Promotion,
			"seal_structure":         sealMap,
			"first_seal_buckets":     buckets,
			"yzt_outcome":            yztMap,
			"yzt_breakdown":          yztBreakdown,
			"cross_day_transitions":  transitions,
			"top3_theme_share_pct":   d.Top3ThemeSharePct,
			"theme_missing_count":    d.ThemeMissingCount,
			"theme_unavailable":      d.ThemeUnavailable,
			"top_themes":             topThemes,
			"top_industries":         toPoolIndustryBuckets(d.Industries, 10),
			"industry_missing_count": d.IndustryMissingCount,
			"seal_king":              sealKing,
			"high_board_stocks":      highStocks,
		},
		Evidence: evidence,
		Gaps:     gaps,
	}
}

func poolByThemeResult(snap market.PoolSnapshot, current poolCurrent, evidence map[string]any, gaps []string) *Result {
	d := derivedOf(snap)
	if d == nil {
		d = &market.PoolDerived{}
	}
	themes := toPoolThemeBuckets(d.Themes, 20)
	if d.ThemeUnavailable {
		gaps = append(gaps, "同花顺涨停原因未取到，题材归组与前3占比暂不可用")
	}
	return &Result{
		CurrentState: map[string]any{
			"date":                   current.Date,
			"zt_total":               len(snap.ZT),
			"theme_count":            len(themes),
			"top3_theme_share_pct":   d.Top3ThemeSharePct,
			"theme_missing_count":    d.ThemeMissingCount,
			"theme_unavailable":      d.ThemeUnavailable,
			"themes":                 themes,
			"industries":             toPoolIndustryBuckets(d.Industries, 15),
			"industry_missing_count": d.IndustryMissingCount,
		},
		Evidence: evidence,
		Gaps:     gaps,
	}
}

func poolLadderPacket(ctx context.Context, endDay string, days int) Packet {
	if days <= 0 {
		days = 10
	}
	if days > 15 {
		days = 15
	}
	ladderDays, ladderErrs := pools.LadderDaysEndingAt(ctx, endDay, days)
	sum := market.SummarizeLadderDays(ladderDays)
	periodMax := 0
	heightSeries, ztSeries, lbSeries := []int{}, []int{}, []int{}
	var latestDate, phaseLabel string
	var latestMaxBoard, prevMaxBoard, heightDelta *int
	if sum != nil {
		periodMax = sum.PeriodMaxBoard
		heightSeries = sum.HeightSeries
		ztSeries = sum.ZtSeries
		lbSeries = sum.LianBanSeries
		latestDate = sum.LatestDate
		latestMaxBoard = sum.LatestMaxBoard
		prevMaxBoard = sum.PrevMaxBoard
		heightDelta = sum.HeightDelta
		phaseLabel = sum.PhaseLabel
	}
	status := contract.StatusOK
	if len(ladderDays) == 0 {
		status = contract.StatusEmpty
	} else if len(ladderErrs) > 0 {
		status = contract.StatusPartial
	}
	errs := ladderErrs
	if errs == nil {
		errs = map[string]string{}
	}
	params := map[string]any{"view": "ladder", "days": days}
	if endDay != "" {
		params["date"] = endDay
	}
	return Packet{
		Layer:      "frozen",
		Provider:   text("桌面同源 LadderHistory"),
		Projection: "pool_snapshot",
		Params:     params,
		AsOf:       normalizedTime(latestDate, ""),
		Status:     status,
		Errors:     errs,
		Units:      map[string]string{"ladder[].boards": "连续涨停板数（板）"},
		Note:       text("与桌面端「连板天梯」同源的近 N 日连板梯队矩阵与高度序列（height_series / zt_series / lian_ban_series 按时间从旧到新排列）。"),
		Data: &Result{
			CurrentState: map[string]any{
				"period_max_board": periodMax,
				"height_series":    heightSeries,
				"zt_series":        ztSeries,
				"lian_ban_series":  lbSeries,
				"latest_max_board": latestMaxBoard,
				"prev_max_board":   prevMaxBoard,
				"height_delta":     heightDelta,
				"phase_label":      phaseLabel,
			},
			Process: ladderDays,
			Gaps:    []string{},
		},
	}
}

func poolScreenPacket(preset string) Packet {
	preset = strings.TrimSpace(preset)
	asOfStr, payload, errMsg := poolScreenView(preset)
	if preset == "" {
		return Packet{
			Layer:      "frozen",
			Provider:   text("桌面同源 PoolScreenPresets"),
			Projection: "pool_snapshot",
			Params:     map[string]any{"view": "screen"},
			Status:     "ok",
			Errors:     map[string]string{},
			Note:       text("未指定 preset，返回桌面「涨停池-跨日复盘」可用专题清单；传入 preset 即可执行筛选。"),
			Data:       &Result{CurrentState: payload, Gaps: []string{}},
		}
	}
	status := "ok"
	errs := map[string]string{}
	if errMsg != "" {
		status = "unavailable"
		errs["screen"] = errMsg
	}
	return Packet{
		Layer:      "frozen",
		Provider:   text("桌面同源 ScreenPool"),
		Projection: "pool_snapshot",
		Params:     map[string]any{"view": "screen", "preset": preset},
		AsOf:       normalizedTime(asOfStr, ""),
		Status:     status,
		Errors:     errs,
		Note:       text("与桌面「涨停池-跨日复盘」完全同源的专题筛选结果。"),
		Data:       &Result{CurrentState: payload, Gaps: []string{}},
	}
}

type poolStockPathRow struct {
	Code               string   `json:"code"`
	Name               string   `json:"name"`
	Boards             int      `json:"boards,omitempty"`
	BoardType          string   `json:"board_type,omitempty"`
	Reason             string   `json:"reason,omitempty"`
	AmountYi           *float64 `json:"amount_yi,omitempty"`
	Turnover           *float64 `json:"turnover,omitempty"`
	SealFundWan        *float64 `json:"seal_fund_wan,omitempty"`
	SealMVRatioPct     *float64 `json:"seal_mv_ratio_pct,omitempty"`
	SealAmountRatio    *float64 `json:"seal_amount_ratio,omitempty"`
	AmtRatio1d         *float64 `json:"amt_ratio_1d,omitempty"`
	CYS13Pct           *float64 `json:"cys13_pct,omitempty"`
	Ret5dPct           *float64 `json:"ret_5d_pct,omitempty"`
	Ret10dPct          *float64 `json:"ret_10d_pct,omitempty"`
	Ret20dPct          *float64 `json:"ret_20d_pct,omitempty"`
	Ret60dPct          *float64 `json:"ret_60d_pct,omitempty"`
	DrawdownFrom20dHi  *float64 `json:"drawdown_from_20d_high_pct,omitempty"`
	GainFrom20dLo      *float64 `json:"gain_from_20d_low_pct,omitempty"`
	PreSurgeDrop20dPct *float64 `json:"pre_surge_drop_20d_pct,omitempty"`
	VolRatio20d        *float64 `json:"vol_ratio_20d,omitempty"`
	Recent5d           []string `json:"recent_5d,omitempty"`
	Is60dHigh          bool     `json:"is_60d_high"`
}

// poolPathsResult 批量计算池内个股的前复权客观前序路径（涨跌/回撤/量能倍数/近5日板型序列），不含任何主观标签。
func buildIntradayDaySliceFromPool(date string, snap market.PoolSnapshot) screener.DaySlice {
	seen := map[string]bool{}
	var rows []market.TDXDailyRow
	addList := func(list []market.PoolStock) {
		for _, r := range list {
			code, ok := contract.NormalizeCode(r.Code)
			if !ok || len(code) != 8 || seen[code] || r.Price == nil || *r.Price <= 0 {
				continue
			}
			seen[code] = true
			mkt, c6 := code[:2], code[2:]
			price := *r.Price
			prevClose := price
			if r.ChangePct != nil && *r.ChangePct > -99 {
				prevClose = price / (1 + *r.ChangePct/100)
			}
			hi, lo, op := price, price, price
			if !market.IsOneWordPoolStock(r) && prevClose > 0 {
				op = prevClose
				if prevClose < lo {
					lo = prevClose
				}
				if prevClose > hi {
					hi = prevClose
				}
			}
			amt := 0.0
			if r.Amount != nil && *r.Amount > 0 {
				amt = *r.Amount
			}
			rows = append(rows, market.TDXDailyRow{
				Market:     mkt,
				Code:       c6,
				Name:       r.Name,
				Date:       date,
				Open:       op,
				High:       hi,
				Low:        lo,
				Close:      price,
				PrevClose:  prevClose,
				AmountYuan: amt,
			})
		}
	}
	addList(snap.ZT)
	addList(snap.ZB)
	addList(snap.DT)
	addList(snap.YZT)
	return screener.DaySlice{Date: date, Rows: rows}
}

func pathIs60dHigh(close, high []float64, last int) bool {
	if last < 0 || !(close[last] > 0) || math.IsInf(close[last], 0) {
		return false
	}
	latest, highest := close[last], close[last]
	if !math.IsInf(high[last], 0) && high[last] > latest {
		latest = high[last]
	}
	count := 1
	for i := last - 1; i >= 0 && count < 60; i-- {
		if close[i] > 0 && !math.IsInf(close[i], 0) {
			highest = max(highest, close[i])
			count++
		}
	}
	return count == 60 && latest >= highest
}

func poolPathsResult(ctx context.Context, snap market.PoolSnapshot, pool string, limit int, evidence map[string]any, gaps []string) *Result {
	if pool == "" {
		pool = "zt"
	}
	if limit <= 0 {
		limit = 30
	}
	if limit > 80 {
		limit = 80
	}
	var sourceRows []market.PoolStock
	switch pool {
	case "zb":
		sourceRows = snap.ZB
	case "dt":
		sourceRows = snap.DT
	case "yzt":
		sourceRows = snap.YZT
	default:
		sourceRows = snap.ZT
	}
	ordered := make([]market.PoolStock, len(sourceRows))
	copy(ordered, sourceRows)
	sort.SliceStable(ordered, func(i, j int) bool {
		bi, bj := 0, 0
		if ordered[i].BoardCount != nil {
			bi = *ordered[i].BoardCount
		} else if ordered[i].PrevBoard != nil {
			bi = *ordered[i].PrevBoard
		}
		if ordered[j].BoardCount != nil {
			bj = *ordered[j].BoardCount
		} else if ordered[j].PrevBoard != nil {
			bj = *ordered[j].PrevBoard
		}
		if bi != bj {
			return bi > bj
		}
		ai, aj := 0.0, 0.0
		if ordered[i].Amount != nil {
			ai = *ordered[i].Amount
		}
		if ordered[j].Amount != nil {
			aj = *ordered[j].Amount
		}
		return ai > aj
	})

	normSnapDate := normYMD10(snap.Date)
	if !resolve.Offline(ctx) {
		ensureLatestOnlineTDXDays(ctx, normSnapDate, 65)
	}
	dates, err := sources.TDXStoredDates(ctx, normSnapDate, 90)
	var qfqPanel *screener.Panel
	if err == nil && len(dates) > 0 {
		sort.Strings(dates)
		slices := make([]screener.DaySlice, 0, len(dates))
		for _, d := range dates {
			rows, derr := sources.TDXDay(ctx, d, true)
			if derr == nil && len(rows) > 0 {
				slices = append(slices, screener.DaySlice{Date: d, Rows: rows})
			}
		}
		// 盘中实时兜底：若当前池日期尚未定稿写入 raw.tdx.day，则用池内实时行情合成最新一日柱，保证盘中 5/20/60 日路径不滞后一天。
		if normSnapDate != "" && (len(slices) == 0 || normYMD10(slices[len(slices)-1].Date) < normSnapDate) {
			if liveSlice := buildIntradayDaySliceFromPool(normSnapDate, snap); len(liveSlice.Rows) > 0 {
				slices = append(slices, liveSlice)
			}
		}
		if len(slices) > 0 {
			qfqPanel = screener.BuildPanel(slices, screener.AdjustQFQ)
		}
	} else {
		gaps = append(gaps, "本地盘后日线不足，无法计算前复权前序路径")
	}

	byBare := map[string]*screener.Series{}
	if qfqPanel != nil {
		for code, s := range qfqPanel.ByCode {
			if s != nil {
				byBare[contract.BareCode(code)] = s
			}
		}
	}

	deepReboundCnt, trend60Cnt, highTurnoverCnt, new60dHighCnt := 0, 0, 0, 0
	outRows := make([]poolStockPathRow, 0, min(len(ordered), limit))

	for idx, r := range ordered {
		bc := 0
		if r.BoardCount != nil {
			bc = *r.BoardCount
		} else if r.PrevBoard != nil {
			bc = *r.PrevBoard
		}
		sfWan, amtYi, sealMVRatio, sealAmtRatio := market.PoolStockSealRatios(r)
		row := poolStockPathRow{
			Code:            r.Code,
			Name:            r.Name,
			Boards:          bc,
			BoardType:       r.BoardType,
			Reason:          r.Reason,
			AmountYi:        amtYi,
			Turnover:        r.Turnover,
			SealFundWan:     sfWan,
			SealMVRatioPct:  sealMVRatio,
			SealAmountRatio: sealAmtRatio,
		}
		if r.Turnover != nil && *r.Turnover >= 20 && r.SealBreaks != nil && *r.SealBreaks >= 1 {
			highTurnoverCnt++
		}
		if s := byBare[contract.BareCode(r.Code)]; s != nil && len(s.Dates) > 0 {
			n := len(s.Dates)
			lastIdx := n - 1
			for k := n - 1; k >= 0; k-- {
				if normYMD10(s.Dates[k]) <= normSnapDate {
					lastIdx = k
					break
				}
			}
			curClose := s.Close[lastIdx]
			if normYMD10(s.Dates[lastIdx]) == normSnapDate && curClose > 0 && !math.IsNaN(curClose) {
				row.Is60dHigh = pathIs60dHigh(s.Close, s.High, lastIdx)
				if row.Is60dHigh {
					new60dHighCnt++
				}
				retK := func(k int) *float64 {
					if lastIdx-k < 0 {
						return nil
					}
					base := s.Close[lastIdx-k]
					if base <= 0 || math.IsNaN(base) {
						return nil
					}
					v := math.Round((curClose/base-1)*1000) / 10
					return &v
				}
				row.Ret5dPct = retK(5)
				row.Ret10dPct = retK(10)
				row.Ret20dPct = retK(20)
				row.Ret60dPct = retK(min(60, lastIdx))
				if row.Ret60dPct != nil && *row.Ret60dPct >= 50 {
					trend60Cnt++
				}

				// 20d high/low & pre-surge peak-to-trough drop
				winStart := max(0, lastIdx-20)
				maxHi, minLo := 0.0, math.MaxFloat64
				runningPeak, maxDrop := 0.0, 0.0
				amtSum, amtCnt := 0.0, 0
				for k := winStart; k <= lastIdx; k++ {
					h, l, c := s.High[k], s.Low[k], s.Close[k]
					if h > maxHi && !math.IsNaN(h) {
						maxHi = h
					}
					if l > 0 && l < minLo && !math.IsNaN(l) {
						minLo = l
					}
					if c > runningPeak && !math.IsNaN(c) {
						runningPeak = c
					} else if runningPeak > 0 && l > 0 && !math.IsNaN(l) {
						drop := (l/runningPeak - 1) * 100
						if drop < maxDrop {
							maxDrop = drop
						}
					}
					if k < lastIdx && s.Amount[k] > 0 && !math.IsNaN(s.Amount[k]) {
						amtSum += s.Amount[k]
						amtCnt++
					}
				}
				if maxHi > 0 {
					dd := math.Round((curClose/maxHi-1)*1000) / 10
					row.DrawdownFrom20dHi = &dd
				}
				if minLo < math.MaxFloat64 && minLo > 0 {
					gn := math.Round((curClose/minLo-1)*1000) / 10
					row.GainFrom20dLo = &gn
				}
				if maxDrop < 0 {
					md := math.Round(maxDrop*10) / 10
					row.PreSurgeDrop20dPct = &md
					if md <= -25 {
						deepReboundCnt++
					}
				}
				if amtCnt > 0 && s.Amount[lastIdx] > 0 {
					avg := amtSum / float64(amtCnt)
					if avg > 0 {
						vr := math.Round((s.Amount[lastIdx]/avg)*100) / 100
						row.VolRatio20d = &vr
					}
				}
				if s.Amount[lastIdx] > 0 && !math.IsNaN(s.Amount[lastIdx]) {
					for prev := lastIdx - 1; prev >= 0; prev-- {
						if !math.IsNaN(s.Amount[prev]) && s.Amount[prev] > 0 {
							ar := math.Round((s.Amount[lastIdx]/s.Amount[prev])*100) / 100
							row.AmtRatio1d = &ar
							break
						}
					}
				}
				if idx < limit {
					if ind := s.SourceIndicators(); ind != nil {
						if vals := ind["fish_cys13"]; lastIdx < len(vals) && !math.IsNaN(vals[lastIdx]) && !math.IsInf(vals[lastIdx], 0) {
							cys := vals[lastIdx]
							row.CYS13Pct = &cys
						}
					}
				}

				// Compact last 5 trading days objective bar sequence: MM-DD:+10.0%(一字,0.4亿) or MM-DD:停牌
				seqStart := max(0, lastIdx-4)
				seq := make([]string, 0, lastIdx-seqStart+1)
				for k := seqStart; k <= lastIdx; k++ {
					dShort := normYMD10(s.Dates[k])
					if len(dShort) >= 10 {
						dShort = dShort[5:10]
					}
					if math.IsNaN(s.Close[k]) || s.Close[k] <= 0 {
						seq = append(seq, dShort+":停牌")
						continue
					}
					pct := 0.0
					for prev := k - 1; prev >= 0; prev-- {
						if !math.IsNaN(s.Close[prev]) && s.Close[prev] > 0 {
							pct = (s.Close[k]/s.Close[prev] - 1) * 100
							break
						}
					}
					oneW := !math.IsNaN(s.High[k]) && !math.IsNaN(s.Low[k]) && s.High[k] > 0 && math.Abs(s.High[k]-s.Low[k]) <= 0.0001
					amtYi := 0.0
					if !math.IsNaN(s.Amount[k]) && s.Amount[k] > 0 {
						amtYi = s.Amount[k] / 1e8
					}
					tag := ""
					if oneW {
						tag = "一字,"
					}
					seq = append(seq, fmt.Sprintf("%s:%+.1f%%(%s%.1f亿)", dShort, pct, tag, amtYi))
				}
				row.Recent5d = seq
			}
		}
		if idx < limit {
			outRows = append(outRows, row)
		}
	}

	return &Result{
		CurrentState: map[string]any{
			"date":          snap.Date,
			"pool":          pool,
			"total_in_pool": len(ordered),
			"returned_rows": len(outRows),
			"qfq_adjusted":  qfqPanel != nil,
			"whole_pool_summary": map[string]any{
				"deep_rebound_pre20d_drop_ge25pct": deepReboundCnt,
				"trend_60d_gain_ge50pct":           trend60Cnt,
				"high_turnover_with_breaks":        highTurnoverCnt,
				"new_60d_high_count":               new60dHighCnt,
			},
			"rows": outRows,
		},
		Evidence: evidence,
		Gaps:     gaps,
	}
}

var (
	tdxBackfillScheduledMu   sync.Mutex
	tdxBackfillScheduledDays = map[string]bool{}
)

// ensureLatestOnlineTDXDays 在非离线模式下自动拉取最近缺失的已收盘通达信盘后包（写穿底座缓存），
// 并触发历史缺口后台低频补数，避免底座停留在本地旧日期。
func ensureLatestOnlineTDXDays(ctx context.Context, targetDate string, wantDays int) {
	if resolve.Offline(ctx) {
		return
	}
	clk := resolve.SystemClock()
	anchor := normYMD10(targetDate)
	if anchor == "" {
		latest, err := clk.LatestDay()
		if err != nil || latest == "" {
			return
		}
		anchor = latest
	}
	settledEnd := anchor
	if st, known := clk.SettlementOf(anchor, market.TDXDailyFinalizeAfter); known && st != resolve.Settled {
		prev, err := clk.PrevTradingDay(anchor)
		if err != nil || prev == "" {
			return
		}
		settledEnd = prev
	}

	stored, _ := sources.TDXStoredDates(resolve.WithOffline(ctx), settledEnd, max(wantDays, 10))
	storedSet := make(map[string]bool, len(stored))
	for _, d := range stored {
		storedSet[normYMD10(d)] = true
	}

	recentDays, err := clk.TradingDaysBack(settledEnd, 5)
	if err == nil {
		for _, d := range recentDays {
			d = normYMD10(d)
			if d == "" || storedSet[d] {
				continue
			}
			if st, known := clk.SettlementOf(d, market.TDXDailyFinalizeAfter); known && st != resolve.Settled {
				continue
			}
			_, _ = sources.TDXDay(ctx, d, true)
		}
	}

	if len(stored) < wantDays && sources.Writable() && settledEnd != "" {
		tdxBackfillScheduledMu.Lock()
		already := tdxBackfillScheduledDays[settledEnd]
		if !already {
			tdxBackfillScheduledDays[settledEnd] = true
		}
		tdxBackfillScheduledMu.Unlock()
		if !already {
			sources.ScheduleTDXWindowBackfill(settledEnd, wantDays)
		}
	}
}

// poolScreenView 未指定 preset 时给专题清单，否则执行一次命名筛选；unavailable 的原因作为错误。
func poolScreenView(preset string) (string, any, string) {
	if preset == "" {
		return "", PoolScreenPresetList(), ""
	}
	res := ScreenPool(ScreenQuery{Preset: preset})
	errMsg := ""
	if res.Status == "unavailable" {
		errMsg = res.Reason
	}
	asOf := res.AsOf
	if asOf == "" {
		asOf = res.Date
	}
	return asOf, res, errMsg
}

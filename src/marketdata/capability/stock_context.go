package capability

import (
	"context"
	"math"
	"sort"
	"strings"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/anomaly"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/concepts"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/exrights"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/models"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/screener"
)

func (s AnomalySource) stockContext(ctx context.Context, p Packet, code string) Packet {
	_, kind, valid := contract.ClassifyCode(code)
	if !valid || kind != contract.KindStock {
		p.Status, p.Errors["code"] = contract.StatusUnavailable, "context 仅支持沪深京 A 股个股"
		return p
	}
	state := map[string]any{"quote": nil, "pool": nil, "lhb": nil, "anomalies": nil, "path": nil}
	gaps := []string{}
	day := resolve.SystemClock().ForContext(ctx).SessionDay(0)
	if !resolve.Offline(ctx) {
		p = stockQuotePacket(p, code, market.ReadSecurityQuotes(ctx, nil, []string{code}))
		if p.Data != nil {
			gaps = append(gaps, p.Data.Gaps...)
			if q, ok := p.Data.CurrentState.(stockQuoteState); ok {
				state["quote"] = map[string]any{"code": q.Code, "name": q.Name, "price": q.Price, "pre_close": q.PreClose,
					"change_pct": q.ChangePct, "amount": q.Amount, "volume": q.Volume, "vwap": q.VWAP, "volume_ratio": q.VolumeRatio, "as_of": p.AsOf}
			}
		}
	}
	if state["quote"] == nil {
		gaps = append(gaps, "最新报价不可用")
	}
	if p.AsOf != nil {
		day = normYMD10(*p.AsOf)
	}
	if !validDay(day) {
		p.Status, p.Data = contract.StatusUnavailable, nil
		p.Errors["date"] = "无法确认跨源画像的交易日"
		return p
	}
	p.Params["date"] = day

	// Optional enrichments share one existing upstream-attempt budget. A legacy
	// hook without context support must not make the caller wait indefinitely.
	ctx, cancel := context.WithTimeout(ctx, market.DefaultJSONAttemptTimeout)
	defer cancel()
	type part struct {
		key, source, issue string
		value              map[string]any
	}
	results := make(chan part, 3)
	poolNamesReady := make(chan []string, 1)
	go func() {
		value, names, issue := stockContextPool(ctx, day, code)
		results <- part{key: "pool", value: value, issue: issue}
		poolNamesReady <- names
	}()
	go func() {
		value, issue := stockContextLHB(ctx, day, code)
		results <- part{key: "lhb", value: value, issue: issue}
	}()
	go func() {
		value, source := stockContextPath(ctx, day, code)
		results <- part{key: "path", value: value, source: source}
	}()
	var pool map[string]any
	var lhb map[string]any
	var path map[string]any
	var pathSource string
	events, historyErr := readStockChangeEvents(ctx, s.HistoryDB, code, day, false)
	// Live changes start immediately; anchors only depend on pool names. Both
	// finish independently of the legacy LHB/path hooks and own their slices.
	anomalies, anomalyGaps := stockContextAnomaliesFromPool(ctx, day, code, poolNamesReady, events, historyErr, nil)
	if m, ok := anomalies.(map[string]any); ok {
		if anchors, ok := m["sector_anchors"].([]DesktopSectorAnchor); ok {
			if err := enrichSectorAnchors(ctx, s.HistoryDB, anchors); err != nil {
				anomalyGaps = append(anomalyGaps, "财联社锚点摘要不完整："+err.Error())
			}
		}
	}
	pending := map[string]bool{"pool": true, "lhb": true, "path": true}
	accept := func(r part) {
		delete(pending, r.key)
		switch r.key {
		case "pool":
			pool = r.value
		case "lhb":
			lhb = r.value
		case "path":
			path, pathSource = r.value, r.source
		}
		if r.issue != "" {
			gaps = append(gaps, r.issue)
		}
	}
	for len(pending) > 0 {
		select {
		case r := <-results:
			accept(r)
		case <-ctx.Done():
			// Drain already completed results even when cancellation wins select.
			for len(results) > 0 {
				accept(<-results)
			}
			for _, key := range []string{"pool", "lhb", "path"} {
				if pending[key] {
					gaps = append(gaps, key+" 查询超时或取消："+ctx.Err().Error())
				}
			}
			clear(pending)
		}
	}

	if pool != nil {
		state["pool"] = pool
	}
	if lhb != nil {
		state["lhb"] = lhb
	}
	if path != nil {
		state["path"] = path
	}
	if path == nil {
		gaps = append(gaps, "前复权日线不可用")
	} else {
		if path["as_of"] != day {
			gaps = append(gaps, "前复权日线尚无画像当日数据")
		}
		if _, ok := path["ret_60d"]; !ok {
			gaps = append(gaps, "前复权路径不足 60 日收益窗口")
		}
	}
	gaps = append(gaps, anomalyGaps...)
	state["anomalies"] = anomalies
	if state["quote"] == nil && pool == nil && lhb == nil && path == nil && state["anomalies"] == nil {
		p.Status, p.Data = contract.StatusUnavailable, nil
		p.Errors["context"] = strings.Join(gaps, "；")
		return p
	}
	p.Status = contract.StatusOK
	if len(gaps) > 0 {
		p.Status = contract.StatusPartial
	}
	if p.AsOf == nil {
		p.AsOf = text(day)
	}
	p.Note = text("按报价交易日对齐四池、龙虎榜、异动和前复权路径。路径收益和回撤为百分数，量能倍数使用当前成交额与前 20 个有效交易日均额。")
	p.Data = &Result{CurrentState: state, Evidence: map[string]any{"date": day, "path_source": text(pathSource)}, Gaps: gaps}
	return p
}

func stockContextPool(ctx context.Context, day, code string) (map[string]any, []string, string) {
	snap := rotationSnapshot(ctx, day)
	if normYMD10(snap.Date) != day || snap.Status == contract.StatusUnavailable || snap.Status == contract.StatusEmpty {
		return nil, nil, "同日四池不可用"
	}
	state := map[string]any{}
	var names []string
	incomplete := snap.Status == contract.StatusPartial || snap.Status == contract.StatusStale
	for _, pool := range []struct {
		id   string
		rows []market.PoolStock
	}{{"zt", snap.ZT}, {"zb", snap.ZB}, {"dt", snap.DT}, {"yzt", snap.YZT}} {
		if pool.rows == nil {
			state[pool.id] = nil
			incomplete = true
			continue
		}
		state[pool.id] = false
		for _, row := range pool.rows {
			if contract.BareCode(row.Code) != code[2:] {
				continue
			}
			state[pool.id] = true
			for key, value := range map[string]any{
				"board_count": row.BoardCount, "board_type": text(row.BoardType),
				"first_seal": text(row.FirstSeal), "seal_breaks": row.SealBreaks,
				"seal_fund": row.SealFund, "reason": text(row.Reason), "industry": text(row.Industry),
			} {
				switch v := value.(type) {
				case *int:
					if v != nil && state[key] == nil {
						state[key] = v
					}
				case *float64:
					if v != nil && state[key] == nil {
						state[key] = v
					}
				case *string:
					if v != nil && state[key] == nil {
						state[key] = v
					}
				}
			}
			if row.Industry != "" {
				names = append(names, row.Industry)
			}
			if reason := market.PrimaryThemeToken(row.Reason); reason != "" {
				names = append(names, reason)
			}
			break
		}
	}
	for _, key := range []string{"board_count", "board_type", "first_seal", "seal_breaks", "seal_fund", "reason", "industry"} {
		if _, ok := state[key]; !ok {
			state[key] = nil
		}
	}
	if incomplete {
		return state, names, "同日四池覆盖不完整"
	}
	return state, names, ""
}

func stockContextLHB(ctx context.Context, day, code string) (map[string]any, string) {
	if resolve.Offline(ctx) {
		return nil, "龙虎榜日榜不可用"
	}
	ranks, err := lhbLiveRank(ctx, day)
	if err != nil {
		return nil, "未确认龙虎榜日榜，可能尚未发布或来源不可用"
	}
	var best *models.LongTigerRankData
	sameDay := len(ranks) == 0
	for i := range ranks {
		r := &ranks[i]
		if normYMD10(r.TRADEDATE) != day {
			continue
		}
		sameDay = true
		if contract.BareCode(firstText(r.SECUCODE, r.SECURITYCODE)) == code[2:] && (best == nil || r.BILLBOARDDEALAMT > best.BILLBOARDDEALAMT) {
			best = r
		}
	}
	if !sameDay {
		return nil, "龙虎榜日榜与画像日期不一致"
	}
	state := map[string]any{"on_lhb": best != nil}
	if best == nil {
		return state, ""
	}
	state["net_buy"] = best.BILLBOARDNETAMT
	detail, err := lhbLiveSeats(ctx, code, day)
	if err != nil || normYMD10(detail.TradeDate) != day || len(detail.BuySeats)+len(detail.SellSeats) == 0 {
		return state, "未取得该股同日龙虎榜席位"
	}
	state["seats"] = summarizeContextSeats(detail)
	return state, ""
}

type contextSeatTotals struct {
	Buy  float64 `json:"buy"`
	Sell float64 `json:"sell"`
	Net  float64 `json:"net"`
}

func summarizeContextSeats(detail *models.LhbSeatDetailData) map[string]contextSeatTotals {
	kinds := map[string]string{"机构": "institution", "游资": "hot_money", "北向资金": "northbound"}
	out := map[string]contextSeatTotals{}
	for side, list := range [][]models.LhbSeatItem{detail.BuySeats, detail.SellSeats} {
		for _, item := range list {
			kind := kinds[item.SeatType]
			if kind == "" {
				continue
			}
			total := out[kind]
			if side == 0 {
				total.Buy += item.Buy
			} else {
				total.Sell += item.Sell
			}
			total.Net = total.Buy - total.Sell
			out[kind] = total
		}
	}
	return out
}

func stockContextAnomalies(ctx context.Context, day, code string, names []string, events []anomalyEvent, historyErr error, gaps []string) (any, []string) {
	poolNames := make(chan []string, 1)
	poolNames <- names
	return stockContextAnomaliesFromPool(ctx, day, code, poolNames, events, historyErr, gaps)
}

func stockContextAnomaliesFromPool(ctx context.Context, day, code string, poolNames <-chan []string, events []anomalyEvent, historyErr error, gaps []string) (any, []string) {
	var names []string
	history := make([]map[string]any, 0, min(len(events), 15))
	for i := len(events) - 1; i >= max(0, len(events)-15); i-- {
		e := events[i]
		history = append(history, map[string]any{"time": e.At, "change_type": e.Type, "type_name": e.TypeName, "change_pct": e.ChangePct})
		if e.Industry != nil {
			names = append(names, *e.Industry)
		}
	}
	if historyErr != nil {
		gaps = append(gaps, "本地该股异动记录不可用："+historyErr.Error())
		history = nil
	}
	if err := ctx.Err(); err != nil {
		gaps = append(gaps, "异动与锚点查询超时或取消："+err.Error())
		if historyErr != nil {
			return nil, gaps
		}
		return map[string]any{"history": history, "live": nil, "sector_anchors": nil}, gaps
	}
	var live []DesktopStockChange
	var anchors []DesktopSectorAnchor
	online := !resolve.Offline(ctx)
	current := resolve.SystemClock().ForContext(ctx).Today() == day
	type observation struct {
		key     string
		live    []DesktopStockChange
		anchors []DesktopSectorAnchor
		issue   string
	}
	results := make(chan observation, 2)
	pending := map[string]bool{}
	if online && current && len(history) < 15 {
		pending["live"] = true
		go func() {
			env := anomaly.Changes(ctx, nil, 0, 200)
			r := observation{key: "live"}
			if !env.HasValue() {
				r.issue = "东财实时异动不可用"
				if err := ctx.Err(); err != nil {
					r.issue += "：" + err.Error()
				}
			} else {
				r.live = []DesktopStockChange{}
				if env.Status == contract.StatusStale {
					r.issue = "东财实时异动仅有过期缓存"
				}
				for _, row := range desktopChanges(env.Value.Rows) {
					if contract.BareCode(row.Code) == code[2:] {
						r.live = append(r.live, row)
						if len(r.live) == 15 {
							break
						}
					}
				}
			}
			results <- r
		}()
	}
	select {
	case found := <-poolNames:
		names = append(append([]string(nil), found...), names...)
	case <-ctx.Done():
	}
	names = append(names, market.LookupStockIndustry(code))
	if online {
		if snapshot, ok := concepts.LatestStored(ctx, day); ok {
			for _, row := range snapshot.Rows {
				if row.Code == code {
					names = append(names, row.Concepts...)
					break
				}
			}
		}
	}
	haveName := false
	for _, name := range names {
		haveName = haveName || strings.TrimSpace(name) != ""
	}
	if haveName && online {
		pending["sector_anchors"] = true
		fetchAnchors := sectorAnchorsFn // 在本协程读取：超时后该协程可能还在跑
		go func() {
			rows, err := fetchAnchors(ctx, day, names...)
			r := observation{key: "sector_anchors"}
			if err != nil {
				r.issue = "财联社锚点不可用：" + err.Error()
			} else {
				r.anchors = anchorsForDay(rows, day)
			}
			results <- r
		}()
	} else {
		gaps = append(gaps, "财联社锚点未查询：离线或匹配名称缺失")
	}
	accept := func(r observation) {
		delete(pending, r.key)
		if r.key == "live" {
			live = r.live
		} else {
			anchors = r.anchors
		}
		if r.issue != "" {
			gaps = append(gaps, r.issue)
		}
	}
	for len(pending) > 0 {
		select {
		case r := <-results:
			accept(r)
		case <-ctx.Done():
			for len(results) > 0 {
				accept(<-results)
			}
			for _, key := range []string{"live", "sector_anchors"} {
				if pending[key] {
					gaps = append(gaps, key+" 查询超时或取消："+ctx.Err().Error())
				}
			}
			clear(pending)
		}
	}
	if len(history)+len(live)+len(anchors) == 0 {
		gaps = append(gaps, "未观察到该股同日异动或匹配锚点")
		if historyErr != nil {
			return nil, gaps
		}
	}
	return map[string]any{"history": history, "live": live, "sector_anchors": anchors[:min(10, len(anchors))]}, gaps
}

type contextDailyBar struct {
	day                      string
	close, high, low, amount float64
}

type contextRecentDay struct {
	Date     string   `json:"date"`
	Close    float64  `json:"close"`
	AmountYi *float64 `json:"amount_yi,omitempty"`
	VWAP     *float64 `json:"vwap,omitempty"`
}

// forwardDailyBars 读公共层前复权日线（datasets/exrights：不复权日线 + 除权事件按等比算一次，需扶摇 Key）；测试替换。
var forwardDailyBars = exrights.ClosedForward

func stockContextPath(ctx context.Context, day, code string) (map[string]any, string) {
	dates, _ := sources.TDXStoredDates(ctx, day, 90)
	sort.Strings(dates)
	slices := make([]screener.DaySlice, 0, len(dates))
	recentRaw := make([]contextRecentDay, 0, 5)
	for _, d := range dates {
		if ctx.Err() != nil {
			break
		}
		rows, err := sources.TDXDay(resolve.WithOffline(ctx), d, true)
		if err != nil {
			continue
		}
		slice := screener.DaySlice{Date: d}
		for _, row := range rows {
			if row.Market+row.Code == code {
				slice.Rows = append(slice.Rows, row)
				if d <= day && row.Close > 0 && !math.IsInf(row.Close, 0) {
					amt := row.TradeAmount()
					var amtYi *float64
					if amt != nil && *amt > 0 {
						y := roundTo(*amt/1e8, 2)
						amtYi = &y
					}
					var volHands *float64
					if row.Volume > 0 {
						h := float64(row.Volume) / 100
						volHands = &h
					}
					vwap := dailyVWAP(amt, volHands, positiveDailyNumber(row.Low), positiveDailyNumber(row.High))
					recentRaw = append(recentRaw, contextRecentDay{Date: d, Close: roundTo(row.Close, 2), AmountYi: amtYi, VWAP: vwap})
				}
				break
			}
		}
		slices = append(slices, slice)
	}
	var bars []contextDailyBar
	if len(slices) > 0 {
		if series := screener.BuildPanel(slices, screener.AdjustQFQ).ByCode[code]; series != nil {
			for i, d := range series.Dates {
				if series.Close[i] > 0 && !math.IsInf(series.Close[i], 0) {
					bars = append(bars, contextDailyBar{d, series.Close[i], series.High[i], series.Low[i], series.Amount[i]})
				}
			}
		}
	}
	path, provider := summarizeStockPath(bars, day), "tdx.day"
	if (len(bars) <= 60 || path == nil || path["as_of"] != day) && !resolve.Offline(ctx) {
		// 前复权只算已收盘日线：今天还没收盘时截到上一交易日。
		clock, closed := resolve.SystemClock().ForContext(ctx), day
		if state, _ := clock.SettlementOf(day, 0); state != resolve.Settled {
			closed, _ = clock.PrevTradingDay(day)
		}
		env := forwardDailyBars(ctx, code, closed, 90)
		if !env.HasValue() || env.Value.Adjustment != "qfq" {
			env.Value.Bars = nil
		}
		online := make([]contextDailyBar, 0, len(env.Value.Bars))
		for _, row := range env.Value.Bars {
			if close, ok := contract.Num(row.Close); ok && close > 0 {
				hi, _ := contract.Num(row.High)
				lo, _ := contract.Num(row.Low)
				amt, _ := contract.Num(row.Amount)
				online = append(online, contextDailyBar{normYMD10(row.Day), close, hi, lo, amt})
			}
		}
		if candidate := summarizeStockPath(online, day); candidate != nil && (path == nil || candidate["as_of"].(string) > path["as_of"].(string) ||
			candidate["as_of"] == path["as_of"] && len(online) > len(bars)) {
			path, provider = candidate, env.Provider
		}
	}
	if path != nil && len(recentRaw) > 0 {
		if len(recentRaw) > 5 {
			recentRaw = recentRaw[len(recentRaw)-5:]
		}
		path["recent_days"] = recentRaw
	}
	return path, provider
}

func summarizeStockPath(bars []contextDailyBar, day string) map[string]any {
	last := len(bars) - 1
	for last >= 0 && normYMD10(bars[last].day) > day {
		last--
	}
	if last < 0 {
		return nil
	}
	path := map[string]any{"as_of": normYMD10(bars[last].day)}
	end := bars[last]
	for _, horizon := range []struct {
		key  string
		days int
	}{{"ret_5d", 5}, {"ret_10d", 10}, {"ret_20d", 20}, {"ret_60d", 60}} {
		if last >= horizon.days {
			path[horizon.key] = (end.close/bars[last-horizon.days].close - 1) * 100
		}
	}
	prices, highs := make([]float64, len(bars)), make([]float64, len(bars))
	for i, b := range bars {
		prices[i], highs[i] = b.close, b.high
	}
	if last >= 59 {
		path["is_60d_high"] = pathIs60dHigh(prices, highs, last)
	}
	if last >= 20 {
		peak, drawdown, amount, observed := 0.0, 0.0, 0.0, 0
		for _, bar := range bars[last-20 : last] {
			if peak > 0 && bar.low > 0 {
				drawdown = min(drawdown, (bar.low/peak-1)*100)
			}
			peak = max(peak, bar.close)
			if bar.amount > 0 {
				amount += bar.amount
				observed++
			}
		}
		path["pre20d_drawdown"] = drawdown
		if observed == 20 && end.amount > 0 {
			path["vol_ratio_20d"] = end.amount / (amount / float64(observed))
		}
	}
	return path
}

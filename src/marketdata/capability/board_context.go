package capability

// 板块上下文看板（《看板信息架构》第三节）：点开一个板块，一次取齐四区要用的数据。
//
//   - 头部带：板块此刻的涨幅、主力净额、涨跌家数、成交额，以及成交额对近 20 日均值的倍数；
//   - 走势区：板块指数分时（换算成对昨收的涨幅）、本机资金快照里的主力累计；近 15 日涨幅、成交额、主力净额；
//   - 归属与原因：财联社板块异动（按名称对上的条目）、成分股里涨停的票及同花顺涨停原因；
//   - 同组对照：全部成分股的行情（前端再按需取分时小图，见 GetMinuteSparks）。
//
// 各路并行取，互不等待；哪一路失败只在 Errors 里点名，对应字段留空，不拿 0 顶。

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/board"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/minute"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/pools"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/models"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"

	"gorm.io/gorm"
)

// boardIntradayTrend 板块指数当日一分钟走势（昨收 + 各分钟价）。
type boardIntradayTrend struct {
	Date     string
	PreClose float64
	Items    []boardIntradayPoint
}

type boardIntradayPoint struct {
	Time  string
	Price float64
}

// BoardContextQuote 头部带。
type BoardContextQuote struct {
	Price      *float64 `json:"price"`
	ChangePct  *float64 `json:"change_pct"`
	MainNet    *float64 `json:"main_net"`
	MainPct    *float64 `json:"main_pct"`
	UpCount    *int     `json:"up_count"`
	DownCount  *int     `json:"down_count"`
	Amount     *float64 `json:"amount"`
	Leader     string   `json:"leader,omitempty"`
	LeaderCode string   `json:"leader_code,omitempty"`
	LeaderPct  *float64 `json:"leader_pct"`
}

// BoardTrendPoint 板块分时一分钟：对昨收的涨幅。
type BoardTrendPoint struct {
	Time string   `json:"time"` // HH:MM
	Pct  *float64 `json:"pct"`
}

// BoardFlowPoint 本机资金快照里的一次主力累计净额。
type BoardFlowPoint struct {
	Time    string  `json:"time"` // HH:MM
	MainNet float64 `json:"main_net"`
}

// BoardDay 近 N 日的一天。MainNet 来自本机资金日度表，表里没有那天就是 null。
type BoardDay struct {
	Date      string   `json:"date"`
	ChangePct *float64 `json:"change_pct"`
	Amount    *float64 `json:"amount"`
	MainNet   *float64 `json:"main_net"`
}

// BoardMember 一只成分股。PreClose 由现价与涨跌额推出，给分时小图换算涨幅用。
type BoardMember struct {
	Code       string   `json:"code"` // 带交易所前缀，如 sh600519
	Name       string   `json:"name"`
	Price      *float64 `json:"price"`
	PreClose   *float64 `json:"pre_close"`
	ChangePct  *float64 `json:"change_pct"`
	Amount     *float64 `json:"amount"`
	Turnover   *float64 `json:"turnover"`
	MainNet    *float64 `json:"main_net"`
	LimitUp    bool     `json:"limit_up"`
	Broken     bool     `json:"broken"` // 今日炸板池里有它
	BoardCount *int     `json:"board_count"`
	Reason     string   `json:"reason,omitempty"` // 同花顺涨停原因
}

// BoardMemberSummary 同组统计。Follow 是涨幅 > 3% 的家数（跟风数）。
type BoardMemberSummary struct {
	Count   int `json:"count"`
	Up      int `json:"up"`
	Down    int `json:"down"`
	Flat    int `json:"flat"`
	Follow  int `json:"follow"`
	LimitUp int `json:"limit_up"`
	Broken  int `json:"broken"`
}

// BoardEvent 归属与原因区的一条：板块异动或成分股涨停。
type BoardEvent struct {
	Time string `json:"time"` // HH:MM，取不到时为空
	Kind string `json:"kind"` // anchor（财联社板块异动）/ limit_up（成分股涨停）
	Dir  string `json:"dir,omitempty"`
	Code string `json:"code,omitempty"`
	Name string `json:"name,omitempty"`
	Text string `json:"text"`
}

// BoardContext 一个板块的上下文看板数据。
type BoardContext struct {
	Code      string `json:"code"`
	Name      string `json:"name"`
	Kind      string `json:"kind"` // industry / concept；本机资金快照里找不到时为空
	TradeDate string `json:"trade_date"`
	Phase     string `json:"phase"`
	AsOf      string `json:"as_of"`
	FetchedAt string `json:"fetched_at"`
	Provider  string `json:"provider,omitempty"`

	Quote       *BoardContextQuote `json:"quote"`
	AmountAvg20 *float64           `json:"amount_avg20"`
	AmountRatio *float64           `json:"amount_ratio"`
	AmountNote  string             `json:"amount_note,omitempty"`

	TrendDate       string            `json:"trend_date,omitempty"`
	Trend           []BoardTrendPoint `json:"trend"`
	Flow            []BoardFlowPoint  `json:"flow"`
	Days            []BoardDay        `json:"days"`
	FundFlowHistory *Packet           `json:"fund_flow_history,omitempty"`

	Members      []BoardMember      `json:"members"`
	MemberTotal  int                `json:"member_total"`
	MemberStatus string             `json:"member_status"`
	Summary      BoardMemberSummary `json:"summary"`
	Events       []BoardEvent       `json:"events"`

	Errors map[string]string `json:"errors,omitempty"`
}

// BoardContextDays 近几日的格数；成交额均值另要前 20 日。
const (
	BoardContextDays  = 15
	boardAmountWindow = 20
	boardFollowPct    = 3.0
)

// BoardContextInputs 组装所需的来源；指针为 nil 表示这一路没取到，原因写在 Errors。
type BoardContextInputs struct {
	Code      string
	Name      string
	Now       time.Time
	TradeDate string // YYYY-MM-DD
	Phase     market.TradingPhase

	Quote           *market.BoardQuote
	Trend           *boardIntradayTrend
	Daily           []market.BoardDailyBar
	Flow            []BoardFlowPoint
	Kind            string
	FundFlowHistory *Packet
	Members         *market.BKConstituentsFetch
	Pool            *market.PoolSnapshot
	Anchors         []board.SectorAnchor
	Errors          map[string]string
}

// 取数深口：单测替换它们，不联网。
var (
	boardCtxQuote       = market.GetBoardQuote
	boardCtxCachedQuote = func(code string) (market.BoardQuote, string, bool) {
		offlineCtx := resolve.WithOffline(context.Background())
		for _, kind := range []string{FundFlowBoardConcept, FundFlowBoardIndustry} {
			env := board.Funds(offlineCtx, kind)
			for _, row := range env.Value.Rows {
				if strings.EqualFold(strings.TrimSpace(row.Code), code) {
					provider := env.Provider
					if provider == "" {
						provider = "东财板块资金缓存"
					}
					return market.BoardQuote{
						Row:      market.BoardRankRow(row),
						AsOf:     row.AsOf,
						Provider: provider + " (本地缓存兜底)",
					}, kind, true
				}
			}
		}
		return market.BoardQuote{}, "", false
	}
	boardCtxTrend = func(code string) (*boardIntradayTrend, error) {
		trend, err := minute.BoardTrend(context.Background(), code)
		if err != nil {
			return nil, err
		}
		result := &boardIntradayTrend{Date: trend.Date, PreClose: trend.PreClose}
		for _, point := range trend.Points {
			row := boardIntradayPoint{Time: point.Time}
			if point.Price != nil {
				row.Price = *point.Price
			}
			result.Items = append(result.Items, row)
		}
		return result, nil
	}
	boardCtxDaily   = market.GetBoardDaily
	boardCtxMembers = func(code string) market.BKConstituentsFetch { return board.Constituents(context.Background(), code) }
	boardCtxPool    = func() market.PoolSnapshot { return pools.Snapshot(context.Background(), "") }
	boardCtxAnchors = func(date string) ([]board.SectorAnchor, error) {
		return board.SectorAnchors(context.Background(), date)
	}
	boardCtxNow = func() time.Time { return resolve.SystemClock().Now() }
)

// GetBoardContextWithOptions omits the desktop-only trend for compact CLI/MCP views.
func GetBoardContextWithOptions(ctx context.Context, code, name, historyDB string, includeTrend bool) BoardContext {
	code = strings.ToUpper(strings.TrimSpace(code))
	now := boardCtxNow().In(market.TradingLocation)
	in := BoardContextInputs{Code: code, Name: strings.TrimSpace(name), Now: now, Phase: market.TradingPhaseAt(now), Errors: map[string]string{}}
	if !strings.HasPrefix(code, "BK") {
		in.Errors["code"] = fmt.Sprintf("板块代码应为 BK 开头：%q", code)
		return BuildBoardContext(in)
	}
	if day, verdict, err := market.SessionDate(now); err == nil && verdict.Known {
		in.TradeDate = day.Format(time.DateOnly)
	} else {
		in.TradeDate = now.Format(time.DateOnly)
		in.Errors["calendar"] = "交易日历不可用"
		if err != nil {
			in.Errors["calendar"] = err.Error()
		} else if verdict.Reason != "" {
			in.Errors["calendar"] = verdict.Reason
		}
	}

	var mu sync.Mutex
	fail := func(key, msg string) {
		mu.Lock()
		in.Errors[key] = msg
		mu.Unlock()
	}
	var wg sync.WaitGroup
	var cachedQuoteKind string
	wg.Go(func() {
		q, err := boardCtxQuote(code)
		if err != nil {
			if cached, cachedKind, ok := boardCtxCachedQuote(code); ok {
				in.Quote = &cached
				cachedQuoteKind = cachedKind
				fail("quote", "在线报价不可用，已回退本地板块资金缓存："+err.Error())
				return
			}
			fail("quote", err.Error())
			return
		}
		in.Quote = &q
	})
	if includeTrend {
		wg.Go(func() {
			if t, err := boardCtxTrend(code); err != nil {
				fail("trend", err.Error())
			} else if t != nil && t.Date != in.TradeDate {
				fail("trend", fmt.Sprintf("板块一分钟 K 日期 %s 与当前交易日 %s 不一致", t.Date, in.TradeDate))
			} else if t != nil && len(t.Items) > 0 {
				in.Trend = t
			} else {
				fail("trend", "板块分时未取到")
			}
		})
	}
	wg.Go(func() {
		rows, err := boardCtxDaily(code, BoardContextDays+boardAmountWindow+1)
		if err != nil {
			fail("days", err.Error())
			return
		}
		if len(rows) == 0 {
			fail("days", "板块日 K 未取到")
			return
		}
		in.Daily = rows
	})
	wg.Go(func() {
		flow, kind, err := readBoardFlowPoints(historyDB, code, in.TradeDate)
		if err != nil {
			fail("flow", err.Error())
		}
		in.Flow, in.Kind = flow, kind
		end, err := time.ParseInLocation(time.DateOnly, in.TradeDate, market.TradingLocation)
		if err != nil {
			fail("day_net", err.Error())
			return
		}
		source := AnomalySource{HistoryDB: historyDB}
		packet, err := source.BoardFundFlowHistory(ctx, FundFlowHistoryInput{
			Code: code, Kind: kind, StartDate: end.AddDate(0, 0, -29).Format(time.DateOnly), EndDate: in.TradeDate,
		})
		if err != nil {
			fail("day_net", err.Error())
			return
		}
		in.FundFlowHistory = &packet
		if in.Kind == "" {
			in.Kind, _ = packet.Params["kind"].(string)
		}
	})
	wg.Go(func() {
		m := boardCtxMembers(code)
		in.Members = &m
	})
	wg.Go(func() {
		p := boardCtxPool()
		in.Pool = &p
	})
	wg.Go(func() {
		a, err := boardCtxAnchors(in.TradeDate)
		if err != nil {
			fail("anchors", err.Error())
		}
		in.Anchors = a
	})
	wg.Wait()
	if in.Kind == "" && cachedQuoteKind != "" {
		in.Kind = cachedQuoteKind
	}
	return BuildBoardContext(in)
}

// BuildBoardContext 用给定来源组装。纯计算：不取数、不读时钟。
func BuildBoardContext(in BoardContextInputs) BoardContext {
	out := BoardContext{
		Code:      in.Code,
		Name:      in.Name,
		Kind:      in.Kind,
		TradeDate: in.TradeDate,
		Phase:     string(in.Phase),
		FetchedAt: in.Now.In(market.TradingLocation).Format(time.DateTime),
		Trend:     []BoardTrendPoint{},
		Flow:      []BoardFlowPoint{},
		Days:      []BoardDay{},
		Members:   []BoardMember{},
		Events:    []BoardEvent{},
		Errors:    map[string]string{},
	}
	for k, v := range in.Errors {
		out.Errors[k] = v
	}

	if q := in.Quote; q != nil {
		r := q.Row
		out.Quote = &BoardContextQuote{
			Price: r.Price, ChangePct: r.ChangePct, MainNet: r.MainNet, MainPct: r.MainPct,
			UpCount: r.UpCount, DownCount: r.DownCount, Amount: q.Amount,
			Leader: r.Leader, LeaderCode: r.LeaderCode, LeaderPct: r.LeaderPct,
		}
		if out.Name == "" {
			out.Name = r.Name
		}
		out.AsOf = q.AsOf
		out.Provider = q.Provider
	}

	if t := in.Trend; t != nil {
		out.TrendDate = t.Date
		for _, it := range t.Items {
			p := BoardTrendPoint{Time: clockOf(it.Time)}
			if t.PreClose > 0 && it.Price > 0 {
				p.Pct = floatPtr((it.Price/t.PreClose - 1) * 100)
			}
			out.Trend = append(out.Trend, p)
		}
	}
	if in.Flow != nil {
		out.Flow = in.Flow
	}

	out.FundFlowHistory = in.FundFlowHistory
	net := map[string]float64{}
	var flowDays []FundFlowHistoryDay
	if in.FundFlowHistory != nil && in.FundFlowHistory.Data != nil {
		flowDays, _ = in.FundFlowHistory.Data.Process.([]FundFlowHistoryDay)
		for _, day := range flowDays {
			net[day.Date] = float64(day.NetInflow)
			if out.Name == "" && strings.TrimSpace(day.Name) != "" {
				out.Name = strings.TrimSpace(day.Name)
			}
		}
	}
	out.Days, out.AmountAvg20 = boardDays(in.Daily, in.TradeDate, net)
	if len(out.Days) == 0 && len(flowDays) > 0 {
		fallback := make([]BoardDay, 0, len(flowDays))
		for _, day := range flowDays {
			v := float64(day.NetInflow)
			fallback = append(fallback, BoardDay{Date: day.Date, MainNet: &v})
		}
		sort.Slice(fallback, func(i, j int) bool { return fallback[i].Date < fallback[j].Date })
		if len(fallback) > BoardContextDays {
			fallback = fallback[len(fallback)-BoardContextDays:]
		}
		out.Days = fallback
	}
	if out.Quote != nil && out.Quote.Amount != nil && out.AmountAvg20 != nil && *out.AmountAvg20 > 0 {
		out.AmountRatio = floatPtr(*out.Quote.Amount / *out.AmountAvg20)
		if in.Phase != market.PhaseClosed {
			out.AmountNote = "盘中是今天到此刻的累计，对全天均值会偏低"
		}
	}

	members, total, status := boardMembers(in.Members, in.Pool, in.TradeDate, out.Errors)
	out.Members, out.MemberTotal, out.MemberStatus = members, total, status
	out.Summary = summarizeMembers(members)
	out.Events = boardEvents(out.Name, in.TradeDate, in.Anchors, members)
	return out
}

// boardDays 近 15 日与成交额前 20 日均值。今天若已有日 K（盘中东财给的是当天累计）不计入均值。
func boardDays(rows []market.BoardDailyBar, tradeDate string, net map[string]float64) ([]BoardDay, *float64) {
	days := make([]BoardDay, 0, len(rows))
	for _, k := range rows {
		d := BoardDay{Date: strings.TrimSpace(k.Date), ChangePct: parseNum(k.ChangePct), Amount: parseNum(k.Amount)}
		if len(d.Date) > 10 {
			d.Date = d.Date[:10]
		}
		if v, ok := net[d.Date]; ok {
			d.MainNet = floatPtr(v)
		}
		days = append(days, d)
	}
	prior := days
	if n := len(prior); n > 0 && prior[n-1].Date == tradeDate {
		prior = prior[:n-1]
	}
	if len(prior) > boardAmountWindow {
		prior = prior[len(prior)-boardAmountWindow:]
	}
	var avg *float64
	sum, n := 0.0, 0
	for _, d := range prior {
		if d.Amount != nil && *d.Amount > 0 {
			sum += *d.Amount
			n++
		}
	}
	// 少于一半样本就不给均值，免得两三天的数冒充「20 日均」
	if n >= boardAmountWindow/2 {
		avg = floatPtr(sum / float64(n))
	}
	if len(days) > BoardContextDays {
		days = days[len(days)-BoardContextDays:]
	}
	return days, avg
}

func boardMembers(fetch *market.BKConstituentsFetch, pool *market.PoolSnapshot, tradeDate string, errs map[string]string) ([]BoardMember, int, string) {
	out := []BoardMember{}
	if fetch == nil {
		errs["members"] = "成分股未取到"
		return out, 0, market.BKConstituentsUnavailable
	}
	for k, v := range fetch.Errors {
		errs["members."+k] = v
	}
	zt, zb := map[string]market.PoolStock{}, map[string]bool{}
	if pool != nil {
		if pool.Date == strings.ReplaceAll(tradeDate, "-", "") {
			for _, s := range pool.ZT {
				zt[s.Code] = s
			}
			for _, s := range pool.ZB {
				zb[s.Code] = true
			}
		} else {
			errs["pool"] = fmt.Sprintf("涨停池日期 %s 不是 %s，涨停标记与原因留空", normYMD10(pool.Date), tradeDate)
		}
	}
	for _, r := range fetch.Rows {
		unknown := map[string]bool{}
		for _, f := range fetch.UnknownFields[r.Code] {
			unknown[f] = true
		}
		val := func(field string, v float64) *float64 {
			if unknown[field] {
				return nil
			}
			return floatPtr(v)
		}
		code, ok := contract.NormalizeCode(r.Code)
		if !ok {
			errs["members."+r.Code] = "证券代码无法归一"
			continue
		}
		m := BoardMember{
			Code:      code,
			Name:      r.Name,
			Price:     val("price", r.Price),
			ChangePct: val("change_pct", r.ChangePercent),
			Amount:    val("amount", r.DealAmount),
			Turnover:  val("turnover_rate", r.TurnoverRate),
			MainNet:   val("main_net", r.MainNetInflow),
		}
		if m.Price != nil && *m.Price > 0 && !unknown["change"] {
			if pc := r.Price - r.Change; pc > 0 {
				m.PreClose = floatPtr(pc)
			}
		}
		if m.Price != nil && *m.Price <= 0 {
			// 停牌或未开盘：现价 0 不是涨跌 -100%
			m.Price, m.ChangePct = nil, nil
		}
		if s, ok := zt[r.Code]; ok {
			m.LimitUp, m.Reason, m.BoardCount = true, s.Reason, s.BoardCount
		}
		m.Broken = zb[r.Code]
		out = append(out, m)
	}
	sort.SliceStable(out, func(i, j int) bool { return pctKey(out[i]) > pctKey(out[j]) })
	return out, fetch.Total, fetch.State
}

func pctKey(m BoardMember) float64 {
	if m.ChangePct == nil {
		return -1e9
	}
	return *m.ChangePct
}

func summarizeMembers(members []BoardMember) BoardMemberSummary {
	s := BoardMemberSummary{Count: len(members)}
	for _, m := range members {
		if m.LimitUp {
			s.LimitUp++
		}
		if m.Broken {
			s.Broken++
		}
		if m.ChangePct == nil {
			continue
		}
		switch v := *m.ChangePct; {
		case v > 0:
			s.Up++
			if v > boardFollowPct {
				s.Follow++
			}
		case v < 0:
			s.Down++
		default:
			s.Flat++
		}
	}
	return s
}

// boardEvents 板块异动（名称对得上的）与成分股涨停（首封时刻 + 原因），按时间倒序。
func boardEvents(name, tradeDate string, anchors []board.SectorAnchor, members []BoardMember) []BoardEvent {
	out := []BoardEvent{}
	for _, a := range anchors {
		if !board.SameName(name, a.SymbolName) {
			continue
		}
		ct := strings.TrimSpace(a.CTime)
		// 财联社在当天没有异动时会回退到前几天；带日期的条目只收当天
		if len(ct) >= 10 && ct[4] == '-' && ct[:10] != tradeDate {
			continue
		}
		dir := "up"
		if a.Float == "down" {
			dir = "down"
		}
		text := a.SymbolName + "板块异动拉升"
		if dir == "down" {
			text = a.SymbolName + "板块异动下挫"
		}
		out = append(out, BoardEvent{Time: clockOf(ct), Kind: "anchor", Dir: dir, Text: text})
	}
	for _, m := range members {
		if !m.LimitUp {
			continue
		}
		text := "涨停"
		if m.BoardCount != nil && *m.BoardCount > 1 {
			text = fmt.Sprintf("%d 连板", *m.BoardCount)
		}
		if m.Reason != "" {
			text += "：" + m.Reason
		}
		out = append(out, BoardEvent{Kind: "limit_up", Dir: "up", Code: m.Code, Name: m.Name, Text: text})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Time > out[j].Time })
	return out
}

// clockOf 从时间串里取 HH:MM（"2026-11-13 10:23:00"、"10:23:00"、"10:23" 都认）。
func clockOf(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.LastIndex(s, " "); i >= 0 {
		s = s[i+1:]
	}
	if len(s) >= 5 && s[2] == ':' {
		return s[:5]
	}
	return ""
}

func parseNum(s string) *float64 {
	s = strings.TrimSpace(s)
	if s == "" || s == "-" {
		return nil
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return nil
	}
	return &v
}

// 连续竞价开始前的快照是上一交易日的累计值，不算进今天。
func readBoardFlowPoints(historyDB, code, tradeDate string) ([]BoardFlowPoint, string, error) {
	dao, closeDB, err := OpenHistoryReadOnly(historyDB)
	if err != nil {
		return nil, "", fmt.Errorf("本机资金快照库不可用：%w", err)
	}
	defer closeDB()
	return BoardFlowPoints(dao, code, tradeDate)
}

// BoardFlowPoints 从 dao 读今天本机资金快照里这个板块的主力累计（行业表找不到再找概念表），返回点列与板块类型。
func BoardFlowPoints(dao *gorm.DB, code, tradeDate string) ([]BoardFlowPoint, string, error) {
	if dao == nil {
		return []BoardFlowPoint{}, "", fmt.Errorf("资金数据库未打开")
	}
	for _, kind := range []string{FundFlowBoardIndustry, FundFlowBoardConcept} {
		table, _ := FundFlowSnapshotTable(kind)
		var rows []models.BKFundFlowPoint
		if err := dao.Table(table).Select("snap_time, net_inflow").
			Where("code = ? AND snap_time >= ? AND snap_time <= ?", code, tradeDate+" "+fundFlowDayOpen, tradeDate+" 23:59:59").
			Order("snap_time ASC").Find(&rows).Error; err != nil {
			return []BoardFlowPoint{}, "", fmt.Errorf("读取 %s：%w", table, err)
		}
		if len(rows) == 0 {
			continue
		}
		out := make([]BoardFlowPoint, 0, len(rows))
		for _, r := range rows {
			out = append(out, BoardFlowPoint{Time: clockOf(r.SnapTime), MainNet: float64(r.NetInflow)})
		}
		return out, kind, nil
	}
	return []BoardFlowPoint{}, "", nil
}

func compactBoardContext(board BoardContext) DesktopBoardView {
	view := DesktopBoardView{Provider: board.Provider, AsOf: board.AsOf, FetchedAt: board.FetchedAt, Errors: board.Errors}
	if board.Quote == nil && len(board.Days)+len(board.Flow)+len(board.Events)+len(board.Members) == 0 && len(board.Errors) > 0 {
		return view
	}
	members := append([]BoardMember{}, board.Members...)
	sort.SliceStable(members, func(i, j int) bool {
		if members[i].LimitUp != members[j].LimitUp {
			return members[i].LimitUp
		}
		return pctKey(members[i]) > pctKey(members[j])
	})
	s := board.Summary
	var upRatio *float64
	if priced := s.Up + s.Down + s.Flat; priced > 0 {
		ratio := float64(s.Up) * 100 / float64(priced)
		upRatio = &ratio
	}
	view.State = map[string]any{"code": board.Code, "name": board.Name, "kind": board.Kind, "date": board.TradeDate,
		"quote": board.Quote, "amount_avg20": board.AmountAvg20, "amount_ratio": board.AmountRatio,
		"amount_note": board.AmountNote, "flow": board.Flow, "days": board.Days, "events": board.Events,
		"summary": map[string]any{"count": s.Count, "up": s.Up, "down": s.Down, "flat": s.Flat, "follow": s.Follow,
			"limit_up": s.LimitUp, "broken": s.Broken, "up_ratio_pct": upRatio},
		"member_status": board.MemberStatus, "member_total": board.MemberTotal,
		"top_members": members[:min(len(members), 15)]}
	return view
}

func floatPtr(v float64) *float64 { return &v }

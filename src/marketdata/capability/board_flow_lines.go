package capability

// 板块资金线族 / 热力格的只读出口（ReadBoardFlowLines）。
//
// 数据来自盘中资金快照表（bk_fund_flow / concept_fund_flow，采集器每分钟左右写一次）。
// 这里按连续竞价的 5 分钟格对齐：每个板块一条主力累计净额曲线，
// 流入、流出各取前 top 名；同一天的「连续流入 / 流出天数」读 fund_flow_daily。
//
// 只读本机库，不取数、不写回。形状与前端 core/intradayWire.ts 的 BoardFlowLinesWire 一致：
//   - times 是连续竞价两段的 5 分钟格，每格以区间右端的钟点标记；
//   - values 与 times 等长，某一格没有快照就是 null（界面画斜纹），不拿上一格顶替；
//   - as_of 留空：东财资金接口只给数值，不提供行情时点，不能拿采集时刻冒充；
//     采集时刻在 fetched_at，日期在 date。

import (
	"fmt"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/models"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"

	"gorm.io/gorm"
)

// 盘中资金快照的板块类型与表名（桌面采集器 data/fund_flow_daily.go 按同一张表写入）。
const (
	FundFlowBoardIndustry = "industry"
	FundFlowBoardConcept  = "concept"
)

// FundFlowSnapshotTable 返回盘中快照表名；表名只来自这里的常量，不接外部输入。
func FundFlowSnapshotTable(boardType string) (string, error) {
	switch boardType {
	case FundFlowBoardIndustry:
		return "bk_fund_flow", nil
	case FundFlowBoardConcept:
		return "concept_fund_flow", nil
	}
	return "", fmt.Errorf("未知资金板块类型：%q", boardType)
}

// fundFlowDayOpen 连续竞价开始之前的快照是上一交易日的累计值，不能算进当天（HH:MM:SS，与 snap_time 按字符串比较）。
var fundFlowDayOpen = fmt.Sprintf("%02d:%02d:00", market.MinuteContinuousOpen/60, market.MinuteContinuousOpen%60)

func flowMinuteClock(m int) string { return fmt.Sprintf("%02d:%02d", m/60, m%60) }

// BoardFlowLine 一个板块的当日主力累计曲线。
type BoardFlowLine struct {
	Code   string     `json:"code"`
	Name   string     `json:"name"`
	Last   float64    `json:"last"`
	Values []*float64 `json:"values"`
	// Streak 连续流入（正）/ 流出（负）的交易日数，今天算一天；今天之外没有日度记录时为 0。
	Streak int `json:"streak"`
}

// BoardFlowLines 线族 / 热力格的线上包。
type BoardFlowLines struct {
	Kind      string          `json:"kind"`
	Date      string          `json:"date"`
	Times     []string        `json:"times"`
	AsOf      string          `json:"as_of"`
	Inflow    []BoardFlowLine `json:"inflow"`
	Outflow   []BoardFlowLine `json:"outflow"`
	Total     int             `json:"total"`
	Note      string          `json:"note,omitempty"`
	Error     string          `json:"error,omitempty"`
	FetchedAt string          `json:"fetched_at"`
}

const (
	// flowLineTopLimit 线族每边最多取几条：再多颜色也分不清，前端默认 8。
	flowLineTopLimit = 15
	// flowBucketSeconds 5 分钟格。
	flowBucketSeconds = 5 * 60
)

// flowLineClocks 48 个 5 分钟格，与前端 fiveMinuteClocks / sessionX 同口径。
func flowLineClocks() []string {
	out := make([]string, 0, 48)
	for _, span := range market.TradingSessionSpans() {
		for start := span[0]; start < span[1]; start += flowBucketSeconds {
			end := min(start+flowBucketSeconds, span[1])
			out = append(out, flowMinuteClock(end/60))
		}
	}
	return out
}

// FlowBucketOf 把快照时刻（YYYY-MM-DD HH:MM:SS）归到 5 分钟格的右端，开盘时刻归首格。
// 盘后补采归最后一格，午休和开盘前的快照丢弃。
func FlowBucketOf(snapTime string, index map[string]int) (int, bool) {
	at, err := time.ParseInLocation(time.DateTime, snapTime, market.TradingLocation)
	if err != nil {
		return 0, false
	}
	sec := at.Hour()*3600 + at.Minute()*60 + at.Second()
	if sec > market.MinuteAfternoonClose*60 {
		i, ok := index[flowMinuteClock(market.MinuteAfternoonClose)]
		return i, ok
	}
	for _, span := range market.TradingSessionSpans() {
		open, close := span[0], span[1]
		if sec < open || sec > close {
			continue
		}
		elapsed := sec - open
		bucket := max(1, (elapsed+flowBucketSeconds-1)/flowBucketSeconds)
		end := min(open+bucket*flowBucketSeconds, close)
		i, ok := index[flowMinuteClock(end/60)]
		return i, ok
	}
	return 0, false
}

// ReadBoardFlowLines 从 dao（桌面库或只读打开的 stock.db）读最近一个有竞价快照的交易日的资金线。
// kind 只接受 industry / concept；top 收敛到 1–15。
func ReadBoardFlowLines(dao *gorm.DB, kind string, top int) BoardFlowLines {
	kind = normalizedFlowKind(kind)
	out := BoardFlowLines{
		Kind:      kind,
		Times:     flowLineClocks(),
		Inflow:    []BoardFlowLine{},
		Outflow:   []BoardFlowLine{},
		FetchedAt: resolve.SystemClock().Now().In(market.TradingLocation).Format(time.DateTime),
	}
	if top <= 0 {
		top = 8
	}
	if top > flowLineTopLimit {
		top = flowLineTopLimit
	}
	table, err := FundFlowSnapshotTable(kind)
	if err != nil {
		out.Error = err.Error()
		return out
	}
	if dao == nil {
		out.Error = "资金数据库未打开"
		return out
	}

	date, err := latestFlowSnapshotDate(dao, table)
	if err != nil {
		out.Error = err.Error()
		return out
	}
	if date == "" {
		out.Note = "本机还没有连续竞价期间的板块资金快照（盘中每分钟左右采集一次）"
		return out
	}
	out.Date = date

	windowStart := date + " " + fundFlowDayOpen
	windowEnd := date + " 23:59:59"
	var latest string
	if err := dao.Raw(
		fmt.Sprintf("SELECT MAX(snap_time) FROM %s WHERE snap_time >= ? AND snap_time <= ?", table),
		windowStart, windowEnd,
	).Scan(&latest).Error; err != nil {
		out.Error = "读取资金快照时间：" + err.Error()
		return out
	}
	if latest == "" {
		out.Note = date + " 没有连续竞价期间的板块资金快照"
		return out
	}
	out.FetchedAt = latest

	// 收盘后采集器还会继续写同一份收盘值；对用户来说仍是这一天的快照。
	total, err := flowSnapshotTotal(dao, table, latest)
	if err != nil {
		out.Error = err.Error()
		return out
	}
	out.Total = total

	inflow, err := flowSnapshotSide(dao, table, latest, "net_inflow > 0", "net_inflow DESC", top)
	if err != nil {
		out.Error = err.Error()
		return out
	}
	outflow, err := flowSnapshotSide(dao, table, latest, "net_inflow < 0", "net_inflow ASC", top)
	if err != nil {
		out.Error = err.Error()
		return out
	}
	if len(inflow) == 0 && len(outflow) == 0 {
		out.Note = date + " 的资金快照没有可画的板块"
		return out
	}

	index := make(map[string]int, len(out.Times))
	for i, t := range out.Times {
		index[t] = i
	}
	// 流入、流出分开填：append 会复制结构体，合在一起填再拆回去时 Values 带不回来。
	if err := fillFlowSeries(dao, table, windowStart, windowEnd, index, inflow); err != nil {
		out.Error = err.Error()
		return out
	}
	if err := fillFlowSeries(dao, table, windowStart, windowEnd, index, outflow); err != nil {
		out.Error = err.Error()
		return out
	}
	attachFlowStreaks(dao, kind, date, inflow)
	attachFlowStreaks(dao, kind, date, outflow)

	out.Inflow = inflow
	out.Outflow = outflow
	return out
}

func normalizedFlowKind(kind string) string {
	if kind == FundFlowBoardConcept {
		return FundFlowBoardConcept
	}
	return FundFlowBoardIndustry
}

// latestFlowSnapshotDate 最近一个「连续竞价窗口内有过快照」的交易日。
// 周末启动时采到的快照是上一交易日的累计值，要跳过；日历不可用时按交易日处理（宁可多取一次）。
func latestFlowSnapshotDate(dao *gorm.DB, table string) (string, error) {
	var dates []string
	if err := dao.Raw(fmt.Sprintf(
		"SELECT DISTINCT substr(snap_time, 1, 10) AS d FROM %s "+
			"WHERE substr(snap_time, 12, 8) >= ? AND substr(snap_time, 12, 8) <= ? "+
			"ORDER BY d DESC LIMIT 10", table,
	), fundFlowDayOpen, "15:59:59").Scan(&dates).Error; err != nil {
		return "", fmt.Errorf("读取资金快照日期：%w", err)
	}
	for _, d := range dates {
		at, err := time.ParseInLocation(time.DateOnly, d, market.TradingLocation)
		if err != nil {
			continue
		}
		if trading, _, _, err := market.IsTradingDayInfo(at); err == nil && !trading {
			continue
		}
		return d, nil
	}
	return "", nil
}

func flowSnapshotTotal(dao *gorm.DB, table, at string) (int, error) {
	var n int64
	if err := dao.Table(table).Where("snap_time = ?", at).Count(&n).Error; err != nil {
		return 0, fmt.Errorf("统计资金快照：%w", err)
	}
	return int(n), nil
}

type flowSnapshotRow struct {
	Code      string
	Name      string
	NetInflow int64
	SnapTime  string
}

func flowSnapshotSide(dao *gorm.DB, table, at, where, order string, top int) ([]BoardFlowLine, error) {
	var rows []flowSnapshotRow
	if err := dao.Table(table).
		Select("code, name, net_inflow, snap_time").
		Where("snap_time = ? AND "+where, at).
		Order(order).
		Limit(top).
		Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("读取资金快照排行：%w", err)
	}
	out := make([]BoardFlowLine, 0, len(rows))
	for _, r := range rows {
		out = append(out, BoardFlowLine{Code: r.Code, Name: r.Name, Last: float64(r.NetInflow)})
	}
	return out, nil
}

// fillFlowSeries 给每条线填 values（与 times 等长，缺格为 nil）。
// 同一格有多条快照时用最后一条（累计值，越晚越完整）。
func fillFlowSeries(dao *gorm.DB, table, from, to string, index map[string]int, lines []BoardFlowLine) error {
	if len(lines) == 0 {
		return nil
	}
	codes := make([]string, 0, len(lines))
	for _, l := range lines {
		codes = append(codes, l.Code)
	}
	var rows []flowSnapshotRow
	if err := dao.Table(table).
		Select("code, snap_time, net_inflow").
		Where("code IN ? AND snap_time >= ? AND snap_time <= ?", codes, from, to).
		Order("snap_time ASC").
		Scan(&rows).Error; err != nil {
		return fmt.Errorf("读取板块资金序列：%w", err)
	}
	byCode := make(map[string][]*float64, len(lines))
	for i := range lines {
		lines[i].Values = make([]*float64, len(index))
		byCode[lines[i].Code] = lines[i].Values
	}
	for _, r := range rows {
		values := byCode[r.Code]
		if values == nil {
			continue
		}
		i, ok := FlowBucketOf(r.SnapTime, index)
		if !ok {
			continue
		}
		v := float64(r.NetInflow)
		values[i] = &v
	}
	for i := range lines {
		// last 取最后一个有值的格；全是 null 时保留快照里的收盘值。
		for j := len(lines[i].Values) - 1; j >= 0; j-- {
			if lines[i].Values[j] != nil {
				lines[i].Last = *lines[i].Values[j]
				break
			}
		}
	}
	return nil
}

// attachFlowStreaks 从 fund_flow_daily 数连续流入 / 流出天数：今天算一天，
// 日度表还没有今天时先按今天的收盘值起头，再往前接。
func attachFlowStreaks(dao *gorm.DB, kind, date string, lines []BoardFlowLine) {
	if len(lines) == 0 || dao == nil {
		return
	}
	codes := make([]string, 0, len(lines))
	for _, l := range lines {
		codes = append(codes, l.Code)
	}
	var rows []models.FundFlowDaily
	if err := dao.
		Where("board_type = ? AND code IN ? AND trade_date <= ?", kind, codes, date).
		Order("trade_date DESC").
		Find(&rows).Error; err != nil {
		return
	}
	byCode := make(map[string][]models.FundFlowDaily, len(codes))
	for _, r := range rows {
		byCode[r.Code] = append(byCode[r.Code], r)
	}
	signOf := func(v int64) int {
		switch {
		case v > 0:
			return 1
		case v < 0:
			return -1
		}
		return 0
	}
	for i := range lines {
		sign := signOf(int64(lines[i].Last))
		if sign == 0 {
			continue
		}
		history := byCode[lines[i].Code]
		n, next := 1, 0 // 今天算一天
		if len(history) > 0 && history[0].TradeDate == date {
			if signOf(history[0].NetInflow) != sign {
				continue
			}
			n, next = 0, 0
		}
		for ; next < len(history); next++ {
			if signOf(history[next].NetInflow) != sign {
				break
			}
			n++
		}
		lines[i].Streak = sign * n
	}
}

// readFlowLinesView 只读打开本机 stock.db 读资金线，并整理成板块视图（流入、流出各带名次）。
func readFlowLinesView(historyDB, kind string, limit int) DesktopBoardView {
	dao, closeDB, err := OpenHistoryReadOnly(historyDB)
	if err != nil {
		return DesktopBoardView{Provider: "东财板块资金快照", Errors: map[string]string{"flow_lines": "本机资金快照库不可用：" + err.Error()}}
	}
	defer closeDB()
	return flowLinesView(ReadBoardFlowLines(dao, kind, limit))
}

func flowLinesView(lines BoardFlowLines) DesktopBoardView {
	view := DesktopBoardView{Provider: "东财板块资金快照", AsOf: lines.AsOf, FetchedAt: lines.FetchedAt}
	if lines.Error != "" {
		view.Errors = map[string]string{"flow_lines": lines.Error}
		return view
	}
	type rankedLine struct {
		BoardFlowLine
		Rank int `json:"rank"`
	}
	rank := func(rows []BoardFlowLine) []rankedLine {
		out := make([]rankedLine, 0, len(rows))
		for i, row := range rows {
			out = append(out, rankedLine{BoardFlowLine: row, Rank: i + 1})
		}
		return out
	}
	view.Empty = len(lines.Inflow)+len(lines.Outflow) == 0
	view.State = map[string]any{"kind": lines.Kind, "date": lines.Date, "times": lines.Times,
		"inflow": rank(lines.Inflow), "outflow": rank(lines.Outflow), "total": lines.Total,
		"note": lines.Note}
	return view
}

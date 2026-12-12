package capability

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"

	_ "modernc.org/sqlite"
)

type AnomalyInput struct {
	Code  string `json:"code,omitempty" jsonschema:"A-share code required for stock view, for example sz000530"`
	View  string `json:"view,omitempty" jsonschema:"stock (default) or board_resonance (industry clusters and CLS anchors)"`
	Limit int    `json:"limit,omitempty" jsonschema:"Maximum board clusters and anchors per list; default 20, maximum 50"`
	Date  string `json:"date,omitempty" jsonschema:"Trading day YYYY-MM-DD; defaults to the latest day with observations for the stock"`
}

type AnomalySource struct {
	HistoryDB  string
	BoardsFile string
	ArchiveDB  *sql.DB
	Standalone bool
}

const (
	anomalyEventTypes = "change_type IN (4,16)"
	sealed            = "sealed_limit_up"
	opened            = "opened_limit_up"
	unknown           = "unknown"
)

type anomalyEvent struct {
	id            int64
	Date          string   `json:"date"`
	At            *string  `json:"as_of"`
	Code          string   `json:"code"`
	Name          *string  `json:"name"`
	Type          int      `json:"change_type"`
	TypeName      *string  `json:"type_name"`
	Volume        *int64   `json:"volume_shares"`
	Price         *float64 `json:"price"`
	ChangePct     *float64 `json:"change_pct"`
	Amount        *float64 `json:"amount"`
	Industry      *string  `json:"industry"`
	Concept       *string  `json:"concept"`
	EvidenceID    string   `json:"evidence_id"`
	PreviousState string   `json:"previous_state"`
	State         string   `json:"state"`
	IsChange      bool     `json:"is_change"`
}
type anomalyProcess struct {
	Code   string         `json:"code"`
	Date   *string        `json:"date"`
	Seals  *int           `json:"seal_observations"`
	Opens  *int           `json:"open_observations"`
	Events []anomalyEvent `json:"events"`
}
type anomalyState struct {
	State      string  `json:"state"`
	AsOf       *string `json:"as_of"`
	Basis      *string `json:"basis"`
	EvidenceID *string `json:"evidence_id"`
	CloseState string  `json:"close_state"`
}
type poolEvidence struct {
	Provider   string          `json:"provider"`
	Date       string          `json:"date"`
	Fetched    string          `json:"fetched_at"`
	Status     string          `json:"status"`
	Kind       string          `json:"kind"`
	EvidenceID string          `json:"evidence_id"`
	Found      *bool           `json:"found"`
	QDate      *string         `json:"source_qdate"`
	Row        json.RawMessage `json:"raw_source_row"`
}

func (s AnomalySource) Read(ctx context.Context, in AnomalyInput) Packet {
	view := strings.ToLower(strings.TrimSpace(in.View))
	if view == "board_resonance" {
		return s.boardResonancePacket(ctx, in)
	}
	code, valid := contract.NormalizeCode(in.Code)
	day := normYMD10(in.Date)
	p := Packet{
		Layer: "live", Provider: text("stock_change_history"),
		Projection: "anomaly_process", Params: map[string]any{"code": code, "date": text(day)},
		Status: "unavailable", Errors: map[string]string{},
		Units: map[string]string{"price": contract.UnitYuan, "change_pct": contract.UnitPercent, "amount": contract.UnitYuan,
			"volume_shares": contract.UnitShare, "seal_observations": contract.UnitCall, "open_observations": contract.UnitCall, "observations": contract.UnitCall},
	}
	if view != "" && view != "stock" {
		p.Errors["view"] = "view 须为 stock 或 board_resonance"
		return p
	}
	if !valid || (day != "" && !validDay(day)) {
		p.Errors["params"] = "需要有效证券代码，交易日须为 YYYY-MM-DD"
		return p
	}
	events, historyErr := readAnomalyHistory(ctx, s.HistoryDB, code, day)
	if historyErr != nil {
		p.Errors["history"] = historyErr.Error()
	}
	if day == "" && len(events) != 0 {
		day = events[0].Date
		p.Params["date"] = day
	}
	gaps := []string{}
	current := anomalyState{State: unknown, CloseState: unknown}
	process := anomalyProcess{Code: code, Date: text(day), Events: []anomalyEvent{}}
	historyStatus := "empty"
	if historyErr != nil {
		historyStatus = "unavailable"
		gaps = append(gaps, "无法读取异动过程")
	} else {
		process.Events = events
		seals, opens := 0, 0
		for i := range process.Events {
			event := &process.Events[i]
			event.PreviousState = current.State
			if event.Type == 4 {
				event.State = sealed
				seals++
			} else {
				event.State = opened
				opens++
			}
			event.IsChange = event.State != current.State
			current.State, current.AsOf = event.State, event.At
			current.Basis, current.EvidenceID = text("last_event"), text(event.EvidenceID)
		}
		process.Seals, process.Opens = &seals, &opens
		if len(events) > 0 {
			historyStatus = "ok"
		} else {
			gaps = append(gaps, "没有采集到封开板事件，实际过程未知")
		}
	}
	p.AsOf = current.AsOf
	history := map[string]any{"provider": "stock_change_history", "status": historyStatus, "as_of": current.AsOf, "date": text(day)}
	if historyErr == nil {
		history["observations"] = len(events)
	}
	pools := []poolEvidence{}
	var poolComplete, poolConfirmed bool
	if day != "" {
		pools, poolComplete, poolConfirmed = s.readAnomalyPool(ctx, &p, day, code, &current)
	} else {
		gaps = append(gaps, "没有可定位的交易日，未读取四池")
	}
	if !poolConfirmed {
		gaps = append(gaps, "缺少可确认收盘状态的同日池证据")
	}
	switch {
	case historyStatus == "ok" && poolConfirmed:
		p.Status = "ok"
	case historyStatus == "empty" && ((poolComplete && !poolConfirmed && len(p.Errors) == 0) || day == ""):
		p.Status = "empty"
	case historyErr == nil || poolConfirmed || hasPoolEvidence(pools):
		p.Status = "partial"
	}
	if p.Status != "unavailable" {
		p.Data = &Result{CurrentState: current, Process: process, Evidence: map[string]any{"history": history, "pools": pools}, Gaps: gaps}
	}
	p.Note = text("计数来自本地已采集事件。最后一次事件只代表当时观察，池快照独立确认收盘状态。")
	return p
}
func hasPoolEvidence(pools []poolEvidence) bool {
	for _, evidence := range pools {
		if evidence.Found != nil {
			return true
		}
	}
	return false
}

func validDay(day string) bool {
	normalized := normalizedTime(day, "")
	return normalized != nil && *normalized == day && len(day) == len(contract.AsOfDateLayout)
}
func openArchiveSQLite(path string) (*sql.DB, error) {
	if path == "" {
		return nil, errors.New("未配置本机 SQLite 归档路径")
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	file := url.URL{Path: filepath.ToSlash(absolute)}
	return sql.Open("sqlite", "file:"+file.EscapedPath()+"?mode=ro&_pragma=busy_timeout(12000)&_pragma=query_only(1)")
}

func anomalyTime(day, clock string) *string {
	at := normalizedTime(clock, day)
	if !validDay(day) || at == nil || len(*at) != len(contract.AsOfDateTimeLayout) || !strings.HasPrefix(*at, day+" ") {
		return nil
	}
	return at
}

func readAnomalyHistory(ctx context.Context, path, code, day string) ([]anomalyEvent, error) {
	return readStockChangeEvents(ctx, path, code, day, true)
}

func readStockChangeEvents(ctx context.Context, path, code, day string, sealsOnly bool) ([]anomalyEvent, error) {
	db, err := openArchiveSQLite(path)
	if err != nil {
		return nil, err
	}
	defer db.Close()

	predicate := "1=1"
	if sealsOnly {
		predicate = anomalyEventTypes
	}
	// Resolve the most recent recorded day and read its events in one SQLite snapshot.
	rows, err := db.QueryContext(ctx, `
		SELECT id, change_date, change_time, stock_name, change_type, type_name,
		       volume, price, change_rate, amount, industry, concept
		FROM stock_change_history
		WHERE stock_code COLLATE NOCASE IN (?1, ?2, ?3) AND `+predicate+`
		  AND change_date = COALESCE(NULLIF(?4, ''), (
		    SELECT MAX(change_date) FROM stock_change_history
		    WHERE stock_code COLLATE NOCASE IN (?1, ?2, ?3) AND `+predicate+`
		  ))`, code[2:], code, code[2:]+"."+code[:2], day)
	if err != nil {
		return nil, fmt.Errorf("读取 stock_change_history：%w", err)
	}
	defer rows.Close()
	events := []anomalyEvent{}
	for rows.Next() {
		e := anomalyEvent{Code: code}
		var clock string
		if err := rows.Scan(&e.id, &e.Date, &clock, &e.Name, &e.Type, &e.TypeName, &e.Volume, &e.Price, &e.ChangePct, &e.Amount, &e.Industry, &e.Concept); err != nil {
			return nil, err
		}
		e.At = anomalyTime(e.Date, clock)
		if e.At == nil {
			return nil, fmt.Errorf("异动记录 %d 的日期或时间无效", e.id)
		}
		e.EvidenceID = fmt.Sprintf("stock_change_history:%d", e.id)
		events = append(events, e)
	}
	sort.Slice(events, func(i, j int) bool {
		if *events[i].At == *events[j].At {
			return events[i].id < events[j].id
		}
		return *events[i].At < *events[j].At
	})
	return events, rows.Err()
}

func (s AnomalySource) readAnomalyPool(ctx context.Context, p *Packet, day, code string, current *anomalyState) ([]poolEvidence, bool, bool) {
	snap := poolSnapshotFn(ctx, day)
	if snap.Status == contract.StatusUnavailable || snap.Status == contract.StatusEmpty || market.PoolDate(snap.Date) != market.PoolDate(day) {
		p.Errors["pools"] = firstText(snap.Errors["date"], snap.Note, "该日四池不可用")
		return []poolEvidence{}, false, false
	}
	fetched, err := time.ParseInLocation(contract.AsOfDateTimeLayout, snap.FetchedAt, market.TradingLocation)
	if err != nil {
		p.Errors["pools"] = "四池采集时点未知"
		return []poolEvidence{}, false, false
	}
	p.FetchedAt = text(fetched.Format(contract.AsOfDateTimeLayout))
	p.Provider = text("stock_change_history + " + poolBaseProvider(snap.Provider, "ZT"))
	pools := make([]poolEvidence, 0, 2)
	var matches []poolEvidence
	for _, part := range []struct {
		kind string
		rows []market.PoolStock
	}{{"ZT", snap.ZT}, {"ZB", snap.ZB}} {
		entry := poolEvidence{Provider: poolBaseProvider(snap.Provider, part.kind), Date: day, Fetched: *p.FetchedAt,
			Kind: part.kind, Status: "unavailable", EvidenceID: "pool:" + part.kind + ":" + code}
		if msg := snap.Errors[part.kind]; msg != "" || part.rows == nil {
			p.Errors["pool_"+part.kind] = firstText(msg, "池不可用")
		} else {
			entry.QDate = normalizedTime(snap.Date, "")
			found := false
			entry.Status, entry.Found = "ok", &found
			for _, row := range part.rows {
				if normalized, ok := contract.NormalizeCode(row.Code); ok && normalized == code {
					raw, _ := json.Marshal(row)
					found, entry.Row = true, json.RawMessage(raw)
					matches = append(matches, entry)
					break
				}
			}
		}
		pools = append(pools, entry)
	}
	complete := pools[0].Found != nil && pools[1].Found != nil
	if !complete {
		return pools, false, false
	}
	closeAt, _ := time.ParseInLocation(contract.AsOfDateLayout, day, market.TradingLocation)
	closeAt = closeAt.Add(time.Duration(market.MinuteAfternoonClose) * time.Minute)
	if fetched.Before(closeAt) || (current.AsOf != nil && *p.FetchedAt < *current.AsOf) {
		p.Errors["pools"] = "池采集时点早于收盘或最后一条事件"
		return pools, true, false
	}
	if len(matches) != 1 {
		if len(matches) > 1 {
			p.Errors["pools"] = "证券同时出现在涨停池和炸板池，收盘状态未知"
		}
		return pools, true, false
	}
	current.State = sealed
	if matches[0].Kind == "ZB" {
		current.State = opened
	}
	current.CloseState, current.AsOf = current.State, text(day)
	current.Basis, current.EvidenceID = text("pool_snapshot"), text(matches[0].EvidenceID)
	p.Layer = "frozen"
	p.AsOf = current.AsOf
	return pools, true, true
}

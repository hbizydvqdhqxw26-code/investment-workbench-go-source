package capability

import (
	"context"
	"fmt"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

// ReviewMarketToolInput 是 review_market 的 MCP 入参，与 CLI `review market` 同一套参数词典。
// 只读：save=true 只在 data.process.record 里返回原判记录，从不写文件；record 传回原判即重放结算。
type ReviewMarketToolInput struct {
	Date      string      `json:"date" jsonschema:"Shanghai close cutoff YYYY-MM-DD"`
	Days      int         `json:"days,omitempty" jsonschema:"Visible sessions 1-550; for catalysts, 1-366 calendar days (default 7)"`
	View      string      `json:"view,omitempty" jsonschema:"Projection; default summary, or track when record is given"`
	ScopeMode string      `json:"scope_mode,omitempty" jsonschema:"Sample semantics; default by view and never changed by save"`
	Anchor    string      `json:"anchor,omitempty" jsonschema:"Freeze membership and level on this YYYY-MM-DD"`
	Anchors   []string    `json:"anchors,omitempty" jsonschema:"Anchor dates for cost_matrix"`
	Level     string      `json:"level,omitempty" jsonschema:"Reference price; default close"`
	Codes     []string    `json:"codes,omitempty" jsonschema:"A-share codes with sh/sz/bj prefix"`
	Group     string      `json:"group,omitempty" jsonschema:"Current watchlist group (not historical membership)"`
	Pool      string      `json:"pool,omitempty" jsonschema:"Frozen limit pool on the anchor day"`
	Pick      string      `json:"pick,omitempty" jsonschema:"Anchor-day SELECT returning code and optional cohort and level"`
	SQL       string      `json:"sql,omitempty" jsonschema:"One read-only SQLite SELECT or WITH query; see the schema view"`
	Limit     *int        `json:"limit,omitempty" jsonschema:"Maximum rows; default 100, 0 returns all"`
	Neighbors int         `json:"neighbors,omitempty" jsonschema:"Peers per member for the peers view; default 30"`
	Control   string      `json:"control,omitempty" jsonschema:"Strata for compare view: comma list of venue,ret5,vol20,amount20"`
	Metric    string      `json:"metric,omitempty" jsonschema:"Matched comparison metric; requires control"`
	MinCell   int         `json:"min_cell,omitempty" jsonschema:"Minimum observations per side per stratum; default 5"`
	Save      bool        `json:"save,omitempty" jsonschema:"Return a new forecast record in data.process.record; nothing is written"`
	Record    *ReviewPlan `json:"record,omitempty" jsonschema:"A record returned earlier with save=true, to replay and settle"`
	Thesis    string      `json:"thesis,omitempty" jsonschema:"Reason, expectation and invalidation conditions"`
	Reference string      `json:"reference,omitempty" jsonschema:"Dated comparison forecast, source and horizon"`
	Stance    string      `json:"stance,omitempty" jsonschema:"Stance relative to reference"`
	Due       string      `json:"due,omitempty" jsonschema:"Exact later trading date YYYY-MM-DD"`
	Expect    string      `json:"expect,omitempty" jsonschema:"One-row SELECT returning result 1, 0 or NULL"`
	Layer     string      `json:"layer,omitempty" jsonschema:"Judgment layer recorded with save"`
	Parent    string      `json:"parent,omitempty" jsonschema:"Digest of the earlier record this one keeps, revises or overturns"`
	Revision  string      `json:"revision,omitempty" jsonschema:"Relation to parent"`
	Detail    string      `json:"detail,omitempty" jsonschema:"summary keeps whole rows within 24000 bytes; full returns every row"`
}

// ReviewMarketEnums 为 CLI review market 和 MCP 共用视图的枚举值。
var ReviewMarketEnums = map[string][]string{
	"view":       {"summary", "inspect", "rows", "compare", "track", "groups", "relative", "reactions", "decisions", "peers", "regime", "feedback", "panorama", "schema"},
	"scope_mode": {scopeDailyMarket, scopeLookback, scopeFixedForward},
	"level":      {"close", "vwap", "high", "low", "prev_high", "prev_low"},
	"pool":       {"zt", "zb", "dt", "yzt"},
	"metric":     {"ret", "gap", "body", "vwap_gap", "above", "up", "over_high", "under_low", "amount_delta"},
	"stance":     {"aligned", "opposed", "unclear"},
	"layer":      {"market", "group", "trade"},
	"revision":   {"keep", "revise", "overturn"},
	"detail":     {"summary", "full"},
}

// ReviewMarketTool 运行一次只读复盘：默认按完整行裁到 DefaultPacketMaxBytes，save 时随包返回记录。
func (s AnomalySource) ReviewMarketTool(ctx context.Context, in ReviewMarketToolInput) (Packet, error) {
	if in.View == "cost_matrix" || in.View == "catalysts" {
		if in.Save || in.Record != nil {
			return Packet{}, fmt.Errorf("%s 不支持签发或结算原判", in.View)
		}
		ctx = resolve.WithOffline(ctx)
		review := ReviewInput{Codes: in.Codes, Group: in.Group, Anchors: in.Anchors, Days: in.Days, Date: in.Date}
		read := s.CostMatrix
		if in.View == "catalysts" {
			read = s.Catalysts
		}
		packet, err := read(ctx, review)
		if err == nil && in.Detail != "full" {
			err = BoundPacketRows(&packet, "rows", DefaultPacketMaxBytes, "请缩小查询范围或传 detail=full")
		}
		return packet, err
	}
	limit := 100
	if in.Limit != nil {
		limit = *in.Limit
	}
	run := MarketReviewInput{
		Date: in.Date, Days: in.Days, View: in.View, ScopeMode: in.ScopeMode, Anchor: in.Anchor, Level: in.Level,
		Codes: in.Codes, Group: in.Group, Pool: in.Pool, Pick: in.Pick, SQL: in.SQL, Limit: limit, Neighbors: in.Neighbors,
		Control: in.Control, Metric: in.Metric, MinCell: in.MinCell, Save: in.Save, Plan: in.Record,
		Thesis: in.Thesis, Reference: in.Reference, Stance: in.Stance, Due: in.Due, Expect: in.Expect,
		Layer: in.Layer, Parent: in.Parent, Revision: in.Revision,
	}
	if run.Days == 0 {
		run.Days = 5
	}
	if run.Neighbors == 0 {
		run.Neighbors = 30
	}
	if run.MinCell == 0 {
		run.MinCell = 5
	}
	packet, plan, err := s.ReviewMarket(ctx, run)
	if err != nil {
		return packet, err
	}
	if in.Save {
		if plan == nil || packet.Data == nil {
			return packet, fmt.Errorf("未生成原判记录：%v", packet.Errors)
		}
		if process, ok := packet.Data.Process.(map[string]any); ok {
			process["record"] = plan
			process["record_output"] = "returned_not_written"
		}
	}
	if in.Detail != "full" && (in.Limit == nil || *in.Limit != 0) {
		if err = BoundPacketRows(&packet, "rows", DefaultPacketMaxBytes, "请缩小查询范围或传 detail=full"); err != nil {
			return packet, err
		}
	}
	return packet, nil
}

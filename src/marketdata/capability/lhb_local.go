package capability

import (
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/lhb"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/models"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"strings"
)

func localLHBPacket(in LhbInput, view, code string, snap lhb.DailySnapshot, env resolve.Envelope[lhb.DailySnapshot]) Packet {
	p := Packet{Layer: resolve.LayerFrozen, Projection: "lhb", Status: contract.StatusUnavailable, Params: map[string]any{"date": in.Date, "view": view}, Provider: text(env.Provider), AsOf: normalizedTime(env.AsOf, snap.Date), FetchedAt: normalizedTime(env.FetchedAt, snap.Date), Errors: map[string]string{}}
	if !env.HasValue() {
		p.Errors["lhb"] = "本地没有该日定稿龙虎榜"
		p.Note = text("本地没有该日定稿龙虎榜，不能据此判定当日没有上榜记录。")
		return p
	}
	nets := map[string]*float64{"机构": nil, "北向": nil, "游资": nil, "量化": nil, "散户": nil}
	gaps := []string{}
	if len(snap.Seats) == 0 {
		gaps = append(gaps, "定稿日榜未归档席位明细，五类净额为 null，不能由上榜总净额推算")
	}
	seats := []models.LhbSeatDetailData{}
	for _, detail := range snap.Seats {
		normalized, _ := contract.NormalizeCode(detail.StockCode)
		if view == "seats" && normalized != code {
			continue
		}
		seats = append(seats, detail)
		unique := map[string]models.LhbSeatItem{}
		for _, row := range detail.BuySeats {
			if name := strings.TrimSpace(row.OperateDeptName); name != "" {
				unique[name] = row
			}
		}
		for _, row := range detail.SellSeats {
			name := strings.TrimSpace(row.OperateDeptName)
			if name == "" {
				continue
			}
			if prior, ok := unique[name]; ok {
				prior.Sell = row.Sell
				if prior.SeatType == "" {
					prior.SeatType = row.SeatType
				}
				unique[name] = prior
			} else {
				unique[name] = row
			}
		}
		for _, row := range unique {
			category := row.SeatType
			if category == "北向资金" {
				category = "北向"
			}
			if _, ok := nets[category]; !ok {
				gaps = append(gaps, "未分类席位："+row.OperateDeptName)
				continue
			}
			if nets[category] == nil {
				value := 0.0
				nets[category] = &value
			}
			*nets[category] += row.Buy - row.Sell
		}
	}
	limit := in.Limit
	if limit <= 0 {
		limit = 50
	}
	limit = min(limit, 100)
	state := map[string]any{"date": snap.Date, "rows": snap.Rows[:min(limit, len(snap.Rows))], "total": len(snap.Rows), "category_net": nets}
	if view == "seats" {
		state["seats"] = seats
		if len(seats) == 0 {
			gaps = append(gaps, "该股票本地席位明细缺失")
		}
	}
	p.Status = env.Status
	if len(gaps) > 0 {
		p.Status = contract.StatusPartial
	}
	p.Data = &Result{CurrentState: state, Gaps: gaps}
	p.Units = map[string]string{"category_net": contract.UnitYuan}
	p.Note = text("按来源席位分类汇总净买额，同名席位两侧只计算一次；未归档类别保持 null。三日榜保留来源累计口径。")
	return p
}

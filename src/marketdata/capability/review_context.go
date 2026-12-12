package capability

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/pools"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
)

type ReviewContext struct {
	Kind         string                     `json:"kind"`
	Date         string                     `json:"date"`
	EvidenceDate string                     `json:"evidenceDate"`
	AsOf         *string                    `json:"asOf"`
	Digest       string                     `json:"digest"`
	Packets      map[string]json.RawMessage `json:"packets"`
	Notes        []string                   `json:"notes"`
}

func ValidateReviewRequest(kind, date string) error {
	if kind != "daily" && kind != "strategy" {
		return fmt.Errorf("未知报告类型 %q", kind)
	}
	value, ok := contract.NormalizeAsOf(date, "", "")
	if !ok || value != date || len(date) != len(contract.AsOfDateLayout) {
		return fmt.Errorf("日期须为有效的 YYYY-MM-DD")
	}
	return nil
}

// ReadReviewContext packages the existing projections without replacing missing dates with live data.
func ReadReviewContext(ctx context.Context, kind, date string) (ReviewContext, error) {
	if err := ValidateReviewRequest(kind, date); err != nil {
		return ReviewContext{}, err
	}
	result := ReviewContext{Kind: kind, Date: date, Packets: map[string]json.RawMessage{}, Notes: []string{}}
	var pool Packet
	if kind == "daily" {
		pool = PoolSnapshot(ctx, PoolInput{Date: date, View: "summary"})
		closeTime := fmt.Sprintf("%02d:%02d", market.MinuteAfternoonClose/60, market.MinuteAfternoonClose%60)
		raw, err := HistoricalSnapshot(ctx, HistoricalSnapshotInput{Date: date, Time: closeTime, Action: "summary"})
		if err != nil {
			return ReviewContext{}, err
		}
		var state struct {
			AsOf   *string `json:"as_of"`
			Status string  `json:"status"`
		}
		if err := json.Unmarshal(raw, &state); err != nil {
			return ReviewContext{}, err
		}
		result.Packets["historical_snapshot"] = raw
		if state.Status != "unavailable" && state.AsOf != nil && *state.AsOf == date+" "+closeTime+":00" {
			result.setAsOf(state.AsOf)
		} else if state.Status != "unavailable" {
			return ReviewContext{}, fmt.Errorf("历史快照时点与请求不一致")
		}
	} else {
		result.Notes = append(result.Notes, "未登记目标日盘前历史快照。四池仅使用目标日前已采集的前序交易日数据；当日收盘不作为盘前依据。")
		pool = previousReviewPool(ctx, date)
	}
	if err := ctx.Err(); err != nil {
		return ReviewContext{}, err
	}
	raw, err := pool.JSON()
	if err != nil {
		return ReviewContext{}, err
	}
	result.Packets["pool_snapshot"] = raw
	if pool.Status != "unavailable" {
		result.setAsOf(pool.AsOf)
	}
	if result.AsOf == nil {
		result.Notes = append(result.Notes, "所选时点无可确认的数据。各数据包保留具体缺口。")
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		return ReviewContext{}, err
	}
	digest := sha256.Sum256(encoded)
	result.Digest = hex.EncodeToString(digest[:6])
	return result, nil
}

func (result *ReviewContext) setAsOf(value *string) {
	if value == nil || (result.AsOf != nil && *result.AsOf >= *value) {
		return
	}
	result.AsOf = value
	result.EvidenceDate, _, _ = strings.Cut(*value, " ")
}

// previousReviewPool 盘前依据只用目标日之前已经采集到的前序交易日四池（fetched_at 早于目标日），杜绝前视。
func previousReviewPool(ctx context.Context, date string) Packet {
	missing := Packet{
		Layer: "frozen", Projection: "pool_snapshot", Status: "unavailable",
		Params: map[string]any{"before_date": date},
		Errors: map[string]string{"source": "没有目标日前已采集且可读取的四池"},
		Note:   text("仅按采集时点已知的前序交易日数据构建盘前证据。"),
	}
	days, err := pools.TradingDaysBefore(date, reviewPoolLookback)
	if err != nil {
		missing.Errors["calendar"] = "交易日历不可用：" + err.Error()
		return missing
	}
	for _, day := range days {
		if ctx.Err() != nil {
			break
		}
		packet := PoolSnapshot(ctx, PoolInput{Date: day, View: "summary"})
		if packet.Status != "unavailable" && packet.FetchedAt != nil && *packet.FetchedAt < date {
			return packet
		}
	}
	return missing
}

// reviewPoolLookback 盘前依据最多往前找几个交易日。
const reviewPoolLookback = 5

package capability

import (
	"encoding/json"
	"fmt"
	"sort"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
)

type snapshotExclusion struct {
	Date   string `json:"date"`
	Reason string `json:"reason"`
}

type snapshotRegistry struct {
	History  []frozenSnapshot    `json:"history"`
	Excluded []snapshotExclusion `json:"excluded"`
	Window   int                 `json:"window"`
}

func (link snapshotLink) seriesRegistry(base frozenSnapshot, window int) snapshotRegistry {
	registry := snapshotRegistry{Window: window, History: []frozenSnapshot{}, Excluded: []snapshotExclusion{}}
	byDate := make(map[string][]frozenSnapshot)
	for _, entry := range link.Snapshots {
		if entry.Date < base.Date {
			byDate[entry.Date] = append(byDate[entry.Date], entry)
		}
	}
	dates := make([]string, 0, len(byDate))
	for date := range byDate {
		dates = append(dates, date)
	}
	sort.Sort(sort.Reverse(sort.StringSlice(dates)))
	for _, date := range dates {
		if len(registry.History)+len(registry.Excluded) >= window {
			break
		}
		var candidate frozenSnapshot
		for _, entry := range byDate[date] {
			if entry.Time == base.Time {
				candidate = entry
				break
			}
		}
		if candidate.Date == "" {
			registry.Excluded = append(registry.Excluded, snapshotExclusion{Date: date, Reason: "该日期未登记与基准相同的上海行情时点"})
			continue
		}
		registry.History = append(registry.History, candidate)
	}
	return registry
}

func addSnapshotPositions(raw []byte) ([]byte, error) {
	var packet map[string]json.RawMessage
	var data map[string]json.RawMessage
	var units map[string]string
	var rows []struct {
		Date    string
		AsOf    string `json:"as_of"`
		Metrics map[string]*float64
	}
	var baseline string
	if err := json.Unmarshal(raw, &packet); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(packet["data"], &data); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(packet["units"], &units); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data["rows"], &rows); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data["baseline_date"], &baseline); err != nil {
		return nil, err
	}
	positions := make(map[string]*market.MetricPosition)
	for _, name := range []string{"up_pct_including_flat", "median_return_pct", "covered_amount_yuan"} {
		var value *float64
		var basis string
		history := make([]market.DatedValue, 0, len(rows))
		for _, row := range rows {
			metric := row.Metrics[name]
			if row.Date == baseline {
				value = metric
				basis = row.AsOf
			} else if metric != nil {
				history = append(history, market.DatedValue{Date: row.Date, Value: *metric})
			}
		}
		if len(basis) != len(contract.AsOfDateTimeLayout) {
			return nil, fmt.Errorf("series 缺少基准快照时点")
		}
		positions[name] = market.PositionOf(value, "基准共同样本没有有效值", history, baseline,
			"没有严格早于基准日的有效共同样本快照", basis[11:])
	}
	data["positions"], _ = json.Marshal(positions)
	units["pct"] = contract.UnitPercent
	units["samples"] = contract.UnitDay
	packet["units"], _ = json.Marshal(units)
	packet["data"], _ = json.Marshal(data)
	out, err := json.Marshal(packet)
	if err != nil {
		return nil, err
	}
	return out, contract.ValidatePacket(out)
}

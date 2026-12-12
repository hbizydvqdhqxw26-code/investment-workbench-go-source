package market

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/tidwall/gjson"
)

// Provider budgets include the shared HTTP attempts and their retry window.
const MarketQuotesProviderTimeout = 3 * DefaultJSONAttemptTimeout
const MainFlowRankBudget = eastmoneyBoardBudget

// FetchMainFlowRank reads one server-sorted page (skill endpoint eastmoney clist).
// Fields and board filters were host-verified on 2026-12-02; no pagination.
func FetchMainFlowRank(ctx context.Context, get JSONGetter, req MarketRankRequest) (MarketRankResult, error) {
	fid, po := "f62", "1"
	if req.Field == "main_net_pct" {
		fid = "f184"
	} else if req.Field != "main_net" {
		return MarketRankResult{}, fmt.Errorf("unsupported main-flow rank field %q", req.Field)
	}
	if req.Asc {
		po = "0"
	}
	filters := []string{}
	for _, board := range []struct{ name, filter string }{{"主板", "m:0+t:6,m:1+t:2"}, {"创业板", "m:0+t:80"}, {"科创板", "m:1+t:23"}, {"北交所", "m:0+t:81+s:2048"}} {
		if len(req.Boards) == 0 || msBoardWanted(board.name, req.Boards) {
			filters = append(filters, board.filter)
		}
	}
	if len(filters) == 0 || req.Limit < 1 || req.Limit > 100 {
		return MarketRankResult{}, fmt.Errorf("invalid main-flow rank request")
	}
	query := url.Values{"pn": {"1"}, "pz": {"100"}, "po": {po}, "np": {"1"}, "fltt": {"2"}, "invt": {"2"}, "fid": {fid}, "fs": {strings.Join(filters, ",")}, "fields": {msQuoteFields + ",f13"}}
	var body []byte
	var err error
	for _, host := range eastmoneyQuoteHosts {
		if ctx.Err() != nil {
			return MarketRankResult{}, ctx.Err()
		}
		attempt, cancel := context.WithTimeout(ctx, eastmoneyClistAttempt)
		body, err = get(attempt, host+"/api/qt/clist/get?"+query.Encode(), omRef)
		cancel()
		if err == nil {
			break
		}
	}
	if err != nil {
		return MarketRankResult{}, err
	}
	var response struct {
		Data struct {
			Total int `json:"total"`
		} `json:"data"`
	}
	if err := decodeEastmoneyClist(body, &response); err != nil {
		return MarketRankResult{}, err
	}
	diff := gjson.GetBytes(body, "data.diff")
	if !diff.IsArray() || len(diff.Array()) != min(100, response.Data.Total) {
		return MarketRankResult{}, fmt.Errorf("main-flow rank page incomplete")
	}
	q := MarketQuotes{Provider: "eastmoney-clist", Rows: []MarketSnapshotRow{}}
	seen := map[string]bool{}
	for _, v := range diff.Array() {
		code, ok := contract.NormalizeCode(fmt.Sprintf("%d.%s", v.Get("f13").Int(), v.Get("f12").String()))
		if !ok || !v.Get("f13").Exists() || seen[code] || contract.BoardForCode(code) == "" {
			return MarketRankResult{}, fmt.Errorf("main-flow rank invalid or duplicate code")
		}
		seen[code] = true
		row := eastmoneySnapshotRow(v, msUniverseRow{market: code[:2], code: code[2:]})
		if row.AsOf == "" {
			return MarketRankResult{}, fmt.Errorf("main-flow rank timestamp missing")
		}
		q.Rows = append(q.Rows, *row)
		if row.AsOf > q.AsOf {
			q.AsOf = row.AsOf
		}
	}
	q.Universe = len(q.Rows)
	rank := RankFrom(q, QuotesState{}, req)
	if rank.Error != "" || rank.Matched < req.Limit && response.Data.Total > len(q.Rows) {
		return rank, fmt.Errorf("single page cannot fill filtered main-flow rank")
	}
	// Keep actual read/participation counts. The capability's existing coverage
	// check reports a partial snapshot instead of claiming thousands were read.
	rank.Universe = response.Data.Total
	return rank, nil
}

package board

import (
	"strings"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

func fundsSpec() resolve.DatasetSpec[FundSnapshot] {
	return resolve.DatasetSpec[FundSnapshot]{
		ID: fundsID, Basis: "eastmoney-bk-getbkzj-v2", FinalizeAfter: finalizeAfter,
		LiveTTL: liveTTL, Budget: fundsBudget, Validate: validateFunds,
	}
}

func rankSpec() resolve.DatasetSpec[market.BoardRankResult] {
	return resolve.DatasetSpec[market.BoardRankResult]{
		ID: rankID, Basis: "eastmoney-bk-clist-v1", FinalizeAfter: finalizeAfter,
		LiveTTL: liveTTL, Budget: rankBudget, Lead: fundsBudget, Validate: validateRank,
	}
}

func liveTTL(phase resolve.Phase) time.Duration {
	switch phase {
	case resolve.PhaseLunch:
		return time.Minute
	default:
		return 20 * time.Second
	}
}

func validateFunds(req resolve.Request, page FundSnapshot) resolve.Verdict {
	if page.Total <= 0 || len(page.Rows) == 0 || len(page.Rows) > page.Total {
		return invalidBoard("funds_invalid_total", "板块资金名单的行数与来源总数不一致")
	}
	complete := len(page.Rows) == page.Total
	for _, row := range page.Rows {
		if !matchingDay(row.AsOf, req.Key.Date) {
			return invalidBoard("source_wrong_trade_day", "板块资金包含其他交易日的观测")
		}
		complete = complete && row.ChangePct != nil && row.MainNet != nil
		if !verifiedTime(req, row.AsOf, false) {
			complete = false
		}
	}
	if !complete {
		return partialBoard("funds_incomplete", "板块资金缺少完整行、资金字段或可定稿的行情时点")
	}
	return resolve.Verdict{Usable: true, Complete: true}
}

func validateRank(req resolve.Request, page market.BoardRankResult) resolve.Verdict {
	if page.Provider == fundsLabel && len(page.Rows) == 0 {
		return resolve.Verdict{Issues: page.Issues}
	}
	want := min(page.Limit, page.Total)
	if page.Total <= 0 || len(page.Rows) > want || (page.Provider != fundsLabel && len(page.Rows) != want) {
		return invalidBoard("rank_short_page", "东财板块排行首页行数与来源总数不一致")
	}
	seen := make(map[string]bool, len(page.Rows))
	complete := len(page.Rows) == want && len(page.Issues) == 0
	for _, row := range page.Rows {
		if !strings.HasPrefix(row.Code, "BK") || seen[row.Code] || !matchingDay(row.AsOf, req.Key.Date) {
			return invalidBoard("rank_invalid_row", "东财板块排行出现重复代码或其他交易日的行情")
		}
		seen[row.Code] = true
		complete = complete && row.ChangePct != nil && row.MainNet != nil && row.MainPct != nil &&
			row.Leader != "" && row.Leader != "-" && row.LeaderCode != "" && row.LeaderCode != "-" &&
			row.LeaderPct != nil && verifiedTime(req, row.AsOf, true)
	}
	if !complete {
		if page.Provider == fundsLabel {
			return partialBoard("rank_using_funds", "东财板块资金快照缺少排行字段、行或可用行情时点")
		}
		return partialBoard("rank_incomplete", "东财板块排行缺少资金、领涨股或可用行情时点")
	}
	return resolve.Verdict{Usable: true, Complete: true}
}

func matchingDay(asOf, day string) bool {
	return asOf == "" || market.SnapshotTradeDate(asOf) == day
}

func verifiedTime(req resolve.Request, asOf string, requireLiveTime bool) bool {
	fullTime := len(asOf) == len(time.DateTime)
	if req.Settlement == resolve.Settled {
		return fullTime && market.SnapshotIsPostClose(asOf)
	}
	if req.Phase == resolve.PhaseClosing && fullTime {
		return market.SnapshotIsPostClose(asOf)
	}
	return !requireLiveTime || fullTime
}

func pageTime[T any](rows []T, day string, getTime func(T) string) string {
	at := ""
	for _, row := range rows {
		stamp := getTime(row)
		if len(stamp) != len(time.DateTime) || !matchingDay(stamp, day) {
			return ""
		}
		if at == "" || stamp < at {
			at = stamp
		}
	}
	return at
}

func invalidBoard(code, detail string) resolve.Verdict {
	return resolve.Verdict{Issues: []contract.Issue{boardIssue(code, detail)}}
}

func partialBoard(code, detail string) resolve.Verdict {
	return resolve.Verdict{Usable: true, Issues: []contract.Issue{boardIssue(code, detail)}}
}

func boardIssue(code, detail string) contract.Issue {
	return contract.Issue{Code: code, Severity: contract.SeverityWarn, Detail: detail}
}

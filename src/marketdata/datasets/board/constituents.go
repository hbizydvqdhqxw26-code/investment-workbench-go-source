package board

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

const (
	// ConstituentsDatasetID is the resolve store dataset id for Eastmoney BK constituents.
	ConstituentsDatasetID = "board.constituents"
	// ConstituentsBasis is the schema/source basis for finalized board constituent snapshots.
	ConstituentsBasis = "eastmoney-bk-constituents-v1"
	// ConstituentsFinalizeAfter is the post-close delay before constituent lists settle.
	ConstituentsFinalizeAfter = finalizeAfter
	// Share the total budget across the full snapshot, clist and any quote supplement.
	constituentsBudget = 24 * time.Second
)

func newConstituentsResolver(clock resolve.Clock, store resolve.Store) *resolve.Resolver[market.BKConstituentsFetch] {
	spec := resolve.DatasetSpec[market.BKConstituentsFetch]{
		ID: ConstituentsDatasetID, Basis: ConstituentsBasis, FinalizeAfter: ConstituentsFinalizeAfter,
		LiveTTL: liveTTL, Budget: constituentsBudget, Validate: validateConstituents,
	}
	api := market.NewBKConstituentsApi()
	return resolve.New(spec, clock, store, 0, onlineProvider[market.BKConstituentsFetch]{
		name: "eastmoney-bk-constituents", clock: clock, timeout: constituentsBudget,
		read: func(ctx context.Context, req resolve.Request) (market.BKConstituentsFetch, resolve.Meta, error) {
			fetch := api.FetchBKConstituentsContext(ctx, req.Key.Subject)
			return fetch, resolve.Meta{Provider: fetch.Provider, AsOf: fetch.AsOf, FetchedAt: fetch.FetchedAt}, nil
		},
	})
}

// Constituents returns the shared result in the existing board members shape.
func Constituents(ctx context.Context, code string) market.BKConstituentsFetch {
	return defaultDataset().Constituents(ctx, code)
}

func (d *Dataset) Constituents(ctx context.Context, rawCode string) market.BKConstituentsFetch {
	code, valid := contract.NormalizeBoardCode(rawCode)
	if !valid {
		out := market.BKConstituentsFetch{Code: strings.TrimSpace(rawCode), State: contract.StatusUnavailable}
		out.Errors = map[string]string{"code": "需要东财板块代码，格式如 BK0475"}
		if out.Code == "" {
			out.State = contract.StatusEmpty
			out.Errors["code"] = "板块代码为空"
		}
		return out
	}
	if resolve.Offline(ctx) {
		return d.localConstituents(ctx, code)
	}
	env := d.members.Resolve(ctx, resolve.Key{Subject: code})
	out := env.Value
	out.Code, out.State = code, env.Status
	if env.Status != contract.StatusOK && env.Status != contract.StatusEmpty {
		out.Errors = maps.Clone(out.Errors)
		if out.Errors == nil {
			out.Errors = map[string]string{}
		}
		for _, issue := range env.Issues {
			out.Errors[issue.Code] = issue.Detail
			if env.Status == contract.StatusUnavailable {
				if page, ok := strings.CutPrefix(issue.Code, "page_"); ok {
					if n, err := strconv.Atoi(page); err == nil {
						out.FailedPages = append(out.FailedPages, n)
					}
				}
			}
		}
	}
	return out
}

func (d *Dataset) localConstituents(ctx context.Context, code string) market.BKConstituentsFetch {
	out := market.BKConstituentsFetch{Code: code, State: contract.StatusUnavailable, Errors: map[string]string{}}
	store := d.members.Store
	if store == nil {
		out.Errors["store"] = "本地定稿库不可用"
		return out
	}
	rec, ok, err := store.LatestFinalized(ctx, resolve.Key{Dataset: d.members.Spec.ID, Subject: code, Date: d.members.Clock.Today()}, d.members.Spec.Basis)
	if err != nil || !ok {
		out.Errors["members"] = "本地没有板块定稿成员名单"
		return out
	}
	if err = json.Unmarshal(rec.Payload, &out); err != nil {
		out.State = contract.StatusUnavailable
		out.Errors = map[string]string{"members": err.Error()}
		return out
	}
	cache := resolve.RawCache{Store: store}
	dates, err := cache.ListStoredDates(ctx, "tdx.day", "rows", d.members.Clock.Today(), 1)
	if (len(dates) == 0 || dates[0] <= rec.Key.Date) && settledMemberQuotes(out, rec) {
		out.Provider, out.AsOf, out.FetchedAt = rec.Provider, rec.AsOf, rec.FetchedAt
		return out
	}
	out.Errors = map[string]string{"membership_date": rec.Key.Date}
	out.UnknownFields = map[string][]string{}
	out.Provider = "board.constituents + raw.tdx.day"
	day := ""
	daily := map[string]market.TDXDailyRow{}
	if err == nil && len(dates) > 0 {
		day = dates[0]
		rows, e := sources.ReadTDXDay(resolve.WithOffline(ctx), cache, day, true)
		if e == nil {
			for _, r := range rows {
				daily[r.Market+r.Code] = r
			}
		}
	}
	for i, member := range out.Rows {
		normalized, _ := contract.NormalizeCode(member.Code)
		row := market.BKConstituentStock{Code: member.Code, Name: member.Name}
		unknown := []string{"turnover_rate", "volume_ratio", "float_mv", "total_mv", "pe", "pb", "main_net", "main_net_pct", "limit_price", "limit_up"}
		if r, found := daily[normalized]; found && r.Close > 0 {
			row.Price = r.Close
			row.Volume = float64(r.Volume) / 100
			if amount := r.TradeAmount(); amount != nil {
				row.DealAmount = *amount
			} else {
				unknown = append(unknown, "amount")
			}
			if r.PrevClose > 0 {
				row.Change = r.Close - r.PrevClose
				row.ChangePercent = row.Change / r.PrevClose * 100
			} else {
				unknown = append(unknown, "change_pct", "change")
			}
		} else {
			unknown = append(unknown, "price", "volume", "amount", "change_pct", "change")
		}
		out.Rows[i] = row
		out.UnknownFields[member.Code] = unknown
	}
	out.AsOf = day
	out.FetchedAt = rec.FetchedAt
	out.State = contract.StatusPartial
	if day == "" {
		out.Errors["daily"] = "本地没有通达信日线，成员行情为未知"
	}
	return out
}

func settledMemberQuotes(out market.BKConstituentsFetch, rec resolve.Record) bool {
	if rec.Status != contract.StatusOK || out.State != contract.StatusOK || !matchingDay(rec.AsOf, rec.Key.Date) ||
		len(out.Rows) == 0 || len(out.Rows) != out.Total {
		return false
	}
	for _, row := range out.Rows {
		if row.Price <= 0 || slices.Contains(out.UnknownFields[row.Code], "price") {
			return false
		}
	}
	return true
}

func validateConstituents(req resolve.Request, fetch market.BKConstituentsFetch) resolve.Verdict {
	if fetch.State == contract.StatusUnavailable {
		var issues []contract.Issue
		for _, code := range slices.Sorted(maps.Keys(fetch.Errors)) {
			issues = append(issues, boardIssue(code, fetch.Errors[code]))
		}
		return resolve.Verdict{Issues: issues}
	}
	if fetch.State == contract.StatusEmpty {
		return resolve.Verdict{Usable: true, Empty: true}
	}
	if !matchingDay(fetch.AsOf, req.Key.Date) || !matchingDay(fetch.OldestAsOf, req.Key.Date) {
		return invalidBoard("source_wrong_trade_day", "板块成分包含其他交易日的行情")
	}
	if fetch.State == contract.StatusPartial {
		return resolve.Verdict{Usable: true}
	}
	if !verifiedTime(req, fetch.OldestAsOf, false) {
		return partialBoard("members_unverified_close", "成分股行情未全部达到可定稿时点")
	}
	for _, fields := range fetch.UnknownFields {
		if req.Settlement == resolve.Settled && slices.Contains(fields, "as_of") {
			return partialBoard("members_unverified_close", "部分成分股缺少可定稿的行情时点")
		}
	}
	return resolve.Verdict{Usable: true, Complete: true}
}

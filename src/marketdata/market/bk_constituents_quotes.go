package market

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
)

var bkConstituentQuoteSupplement = supplementBKConstituentQuotes

func supplementBKConstituentQuotes(ctx context.Context, out *BKConstituentsFetch) {
	if out == nil || len(out.Rows) == 0 {
		return
	}
	supported := []string{
		"price", "pre_close", "change_pct", "change", "volume", "amount", "volume_ratio", "as_of",
		"turnover_rate", "float_mv", "total_mv", "pb",
	}
	codes := make([]string, 0, len(out.Rows))
	requested := make(map[string]bool)
	for _, row := range out.Rows {
		missing := out.UnknownFields[row.Code]
		// A dated row with a valid previous close but no trading fields is suspended.
		suspended := !containsAnyMarketField(missing, []string{"pre_close", "as_of"}) &&
			containsMarketField(missing, "price") && containsMarketField(missing, "volume") && containsMarketField(missing, "amount")
		if suspended || !containsAnyMarketField(missing, []string{"price", "pre_close", "change_pct", "volume", "amount", "as_of"}) {
			continue
		}
		if code, ok := contract.NormalizeQuoteCode(row.Code); ok {
			codes = append(codes, code)
			requested[row.Code] = true
		}
	}
	if len(codes) == 0 {
		return
	}
	batch := ReadSecurityQuotes(ctx, marketSourceClient, codes)
	quotes := make(map[string]SecurityQuote, len(batch.Rows))
	for _, quote := range batch.Rows {
		quotes[quote.Code] = quote
	}
	providers := map[string]bool{}
	var failures []string
	for i := range out.Rows {
		row := &out.Rows[i]
		if !requested[row.Code] {
			continue
		}
		code, ok := contract.NormalizeQuoteCode(row.Code)
		quote, found := quotes[code]
		if !ok || !found {
			if containsAnyMarketField(out.UnknownFields[row.Code], supported) {
				failures = append(failures, row.Code)
			}
			continue
		}
		missing := out.UnknownFields[row.Code]
		if !containsAnyMarketField(missing, supported) {
			continue
		}
		quoteRow := securityQuoteSnapshotFields(quote)
		derived := quoteRow.deriveQuoteFields()
		price, preClose := quoteRow.Price, quoteRow.PreClose
		changed := false
		if missingField(missing, "price") && price != nil {
			row.Price, changed = *price, true
			missing = deleteMarketField(missing, "price")
		}
		if missingField(missing, "change_pct") && derived.ChangePct != nil {
			row.ChangePercent, changed = *derived.ChangePct, true
			missing = deleteMarketField(missing, "change_pct")
		}
		if missingField(missing, "change") && derived.ChangeAmount != nil {
			row.Change, changed = *derived.ChangeAmount, true
			missing = deleteMarketField(missing, "change")
		}
		if missingField(missing, "volume") {
			if shares := marketQuoteField(quote.Fields, "成交的股票数"); shares != nil && *shares >= 0 {
				row.Volume, changed = *shares/100, true
				missing = deleteMarketField(missing, "volume")
			}
		}
		if missingField(missing, "amount") {
			if amount := marketQuoteField(quote.Fields, "成交金额"); amount != nil && *amount >= 0 {
				row.DealAmount, changed = *amount, true
				missing = deleteMarketField(missing, "amount")
			}
		}
		if missingField(missing, "volume_ratio") {
			if ratio := marketQuoteField(quote.Fields, "量比"); ratio != nil && *ratio >= 0 {
				row.VolumeRatio, changed = *ratio, true
				missing = deleteMarketField(missing, "volume_ratio")
			}
		}
		for _, metric := range []struct {
			key, quoteField string
			target          *float64
		}{
			{"turnover_rate", "换手率", &row.TurnoverRate},
			{"float_mv", "流通市值", &row.FlowMarketCap},
			{"total_mv", "总市值", &row.TotalMarketCap},
			{"pb", "市净率", &row.PBRatio},
		} {
			if missingField(missing, metric.key) {
				if value := marketQuoteField(quote.Fields, metric.quoteField); value != nil {
					*metric.target, changed = *value, true
					missing = deleteMarketField(missing, metric.key)
				}
			}
		}
		if missingField(missing, "as_of") {
			if asOf, valid := contract.NormalizeAsOf(quote.Fields["日期"]+" "+quote.Fields["时间"], quote.Fields["日期"], ""); valid {
				missing = deleteMarketField(missing, "as_of")
				changed = true
				out.recordQuoteTime(asOf)
			}
		}
		if missingField(missing, "pre_close") && preClose != nil {
			missing = deleteMarketField(missing, "pre_close")
			changed = true
			session, _, _ := SessionDate(time.Now())
			date := ""
			if !session.IsZero() {
				date = session.Format(time.DateOnly)
			}
			row.LimitPrice = LimitPriceFor(*preClose, row.Code, row.Name, date)
			row.LimitUp = row.Price > 0 && row.LimitPrice > 0 && row.Price >= row.LimitPrice-0.005
		}
		if len(missing) == 0 {
			delete(out.UnknownFields, row.Code)
		} else {
			out.UnknownFields[row.Code] = missing
		}
		if containsAnyMarketField(missing, supported) {
			failures = append(failures, row.Code)
		}
		if changed {
			providers[quote.Provider] = true
		}
	}
	if len(providers) > 0 {
		names := make([]string, 0, len(providers))
		for provider := range providers {
			names = append(names, provider)
		}
		sort.Strings(names)
		out.Provider = strings.TrimSpace(out.Provider + " + " + strings.Join(names, "/") + "报价补全")
	}
	missingAsOf := false
	for _, fields := range out.UnknownFields {
		missingAsOf = missingAsOf || containsMarketField(fields, "as_of")
	}
	if !missingAsOf {
		delete(out.Errors, "as_of")
	}
	if len(failures) > 0 {
		if out.Errors == nil {
			out.Errors = map[string]string{}
		}
		shown := failures
		if len(shown) > 3 {
			shown = shown[:3]
		}
		out.Errors["quote_fallback"] = fmt.Sprintf("%d 只成分股备用报价未补全（%s）", len(failures), strings.Join(shown, "、"))
		if out.State == BKConstituentsOK {
			out.State = BKConstituentsPartial
		}
	} else if !missingAsOf && out.Total > 0 && len(out.Rows) == out.Total && len(out.FailedPages) == 0 {
		delete(out.Errors, "quotes")
		delete(out.Errors, "quote_fallback")
		delete(out.Errors, "clist")
		if len(out.Errors) == 0 {
			out.State = BKConstituentsOK
		}
	}
}

func positiveMarketQuoteField(fields map[string]string, name string) *float64 {
	value := marketQuoteField(fields, name)
	if value == nil || *value <= 0 {
		return nil
	}
	return value
}

func missingField(fields []string, wanted string) bool {
	return containsMarketField(fields, wanted)
}

func containsMarketField(fields []string, wanted string) bool {
	for _, field := range fields {
		if wanted == "" || field == wanted {
			return true
		}
	}
	return false
}

func deleteMarketField(fields []string, wanted string) []string {
	out := fields[:0]
	for _, field := range fields {
		if field != wanted {
			out = append(out, field)
		}
	}
	return out
}

func containsAnyMarketField(fields []string, wanted []string) bool {
	for _, field := range wanted {
		if containsMarketField(fields, field) {
			return true
		}
	}
	return false
}

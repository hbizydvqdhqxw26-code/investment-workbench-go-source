package screener

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
)

// CandidateCodes uses the target-day TDX universe once it is settled. During
// preview, the caller supplies codes observed in the day's quotes and pools.
// An explicit request survives either path, even when no facts are available.
func CandidateCodes(panel *Panel, day string, observed, requested []string) []string {
	set := make(map[string]struct{}, len(observed)+len(requested))
	if panel != nil && panel.Coverage.HasTargetTDX {
		for code, series := range panel.ByCode {
			if _, ok := series.BarAtDate(day); ok {
				set[code] = struct{}{}
			}
		}
	} else {
		for _, code := range observed {
			set[code] = struct{}{}
		}
	}
	for _, code := range requested {
		set[code] = struct{}{}
	}
	codes := make([]string, 0, len(set))
	for code := range set {
		codes = append(codes, code)
	}
	slices.Sort(codes)
	return codes
}

type PrefilterCandidate struct {
	Code, Name, Board string
	Present           bool
	IsST              *bool
	Suspended         *bool
	ListDays          *float64
	Pool              EvalOutcome
}

// ComputeListDays returns the calendar age as of day for a known listing date.
func ComputeListDays(listDate, day string) *int {
	date, ok := contract.NormalizeAsOf(listDate, "", "")
	if !ok {
		return nil
	}
	start, err := time.Parse(time.DateOnly, date)
	if err != nil || len(day) < len(time.DateOnly) {
		return nil
	}
	end, err := time.Parse(time.DateOnly, day[:len(time.DateOnly)])
	if err != nil || end.Before(start) {
		return nil
	}
	days := int(end.Sub(start).Hours() / 24)
	return &days
}

// ListingProofBars sizes the local panel read for the exclusion alone.
func ListingProofBars(days int) int {
	if days <= 0 {
		return 0
	}
	return min(days, cumulativeHistoryBars-1) + 1
}

// ProvenListDays returns a lower bound from the first observed trade only when
// it establishes eligibility. Price adjustment may mask a real raw close.
func (s *Series) ProvenListDays(day string, threshold int) *float64 {
	if s == nil || threshold <= 0 {
		return nil
	}
	close := s.rawClose
	if len(close) == 0 {
		close = s.Close
	}
	for i, date := range s.Dates {
		if date > day {
			break
		}
		if price := seriesValue(close, i); finite(price) && price > 0 {
			if age := ComputeListDays(date, day); age != nil && *age >= threshold {
				bound := float64(*age)
				return &bound
			}
			break
		}
	}
	return nil
}

// PoolMembership combines same-day pool membership with price-based flags.
// A settled flag takes precedence over the corresponding zt/dt list.
func PoolMembership(kind string, settled, available, member bool, limitFlag *float64) EvalOutcome {
	if kind == "zt" || kind == "dt" {
		if settled && limitFlag != nil {
			return evalOutcome(*limitFlag != 0, true)
		}
		member = member || (limitFlag != nil && *limitFlag != 0)
	}
	return evalOutcome(member, available)
}

// EvalPrefilters applies the same scope and exclusion rules before either
// public entry point evaluates its rule groups.
func EvalPrefilters(spec ScreenSpec, candidates []PrefilterCandidate, codeAllow map[string]struct{}, scopeIncomplete bool, board string, trackFunnel bool) ([]EvalOutcome, []RuleFunnelStat, [][]ScreenerUnknownItem) {
	outcomes := make([]EvalOutcome, len(candidates))
	unknowns := make([][]ScreenerUnknownItem, len(candidates))
	for i := range outcomes {
		outcomes[i] = EvalHit
	}
	var funnel []RuleFunnelStat
	apply := func(kind, field, label string, eval func(PrefilterCandidate) EvalOutcome) {
		stat := RuleFunnelStat{ID: kind + "_" + field, Kind: kind, GroupLogic: kind, Field: field, Label: label}
		for i, candidate := range candidates {
			if !trackFunnel && outcomes[i] == EvalMiss {
				continue
			}
			out := eval(candidate)
			if out == EvalUnknown && outcomes[i] != EvalMiss {
				item := prefilterUnknown(spec, candidate, kind, field, label, codeAllow)
				unknowns[i] = append(unknowns[i], item)
				if trackFunnel && outcomes[i] == EvalHit {
					stat.UnknownSamples = appendUnknownSample(stat.UnknownSamples, item, maxFunnelUnknownSamples)
				}
			}
			if trackFunnel && out == EvalHit {
				stat.StandaloneHit++
			}
			if trackFunnel && outcomes[i] == EvalHit {
				stat.BeforeCount++
				//exhaustive:enforce
				switch out {
				case EvalUnknown:
					stat.UnknownCount++
				case EvalMiss:
					stat.MissCount++
				case EvalHit:
					stat.PassCount++
				}
			}
			if out == EvalMiss || (outcomes[i] == EvalHit && out == EvalUnknown) {
				outcomes[i] = out
			}
		}
		if trackFunnel {
			stat.AfterCount = stat.PassCount
			funnel = append(funnel, stat)
		}
	}
	scope := spec.Scope
	explicit := make(map[string]struct{}, len(scope.Codes))
	for _, code := range scope.Codes {
		explicit[code] = struct{}{}
	}
	apply("scope", scope.Kind, "筛选范围", func(c PrefilterCandidate) EvalOutcome {
		if board != "" && c.Board != board {
			return EvalMiss
		}
		if scope.Kind == "market" && scope.Value != "" && scope.Value != "全部" && c.Board != scope.Value {
			return EvalMiss
		}
		if scope.Kind == "codes" || len(explicit) > 0 {
			if _, included := explicit[c.Code]; !included {
				return EvalMiss
			}
		}
		if scope.Kind == "board" || scope.Kind == "group" {
			if _, included := codeAllow[c.Code]; !included {
				return evalOutcome(false, !scopeIncomplete)
			}
		}
		if !c.Present {
			return EvalUnknown
		}
		pool := strings.ToLower(scope.Value)
		if scope.Kind == "pool" && pool != "" && pool != "all" {
			return c.Pool
		}
		return EvalHit
	})
	exclude := spec.Exclude
	if exclude.ExcludeST {
		apply("exclude", "is_st", "排除 ST", func(c PrefilterCandidate) EvalOutcome {
			return evalOutcome(c.IsST != nil && !*c.IsST, c.IsST != nil)
		})
	}
	if exclude.ExcludeSuspended {
		apply("exclude", "suspended", "排除停牌", func(c PrefilterCandidate) EvalOutcome {
			return evalOutcome(c.Suspended != nil && !*c.Suspended, c.Suspended != nil)
		})
	}
	if days := exclude.ExcludeNewDays; days > 0 {
		apply("exclude", "list_days", fmt.Sprintf("排除上市不足 %d 天", days), func(c PrefilterCandidate) EvalOutcome {
			return evalOutcome(c.ListDays != nil && *c.ListDays >= float64(days), c.ListDays != nil)
		})
	}
	if len(exclude.ExcludeBoards) > 0 {
		apply("exclude", "board", "排除指定板块", func(c PrefilterCandidate) EvalOutcome {
			return evalOutcome(!slices.Contains(exclude.ExcludeBoards, c.Board), c.Board != "")
		})
	}
	return outcomes, funnel, unknowns
}

func prefilterUnknown(spec ScreenSpec, c PrefilterCandidate, kind, field, label string, codeAllow map[string]struct{}) ScreenerUnknownItem {
	item := ScreenerUnknownItem{Code: c.Code, Name: c.Name, Stage: "prefilter", Field: field, FieldLabel: label}
	if kind == "scope" {
		item.Field = "scope"
		_, included := codeAllow[c.Code]
		switch {
		case (field == "board" || field == "group") && !included:
			item.Reason = "筛选范围的成员数据不完整"
		case !c.Present:
			item.Reason = "缺少该证券当日行情"
		case field == "pool":
			item.Field, item.FieldLabel = "pool", "四池范围"
			item.Reason = "缺少当日四池数据，无法确认是否入池"
		}
		return item
	}
	switch field {
	case "list_days":
		item.Reason = fmt.Sprintf("缺少上市日期（无法确认是否满 %d 天）", spec.Exclude.ExcludeNewDays)
	case "is_st":
		item.Reason = "缺少当日 ST 状态"
	case "suspended":
		item.Reason = "缺少当日停牌状态"
	case "board":
		item.Reason = "缺少所属交易板块"
	}
	return item
}

func evalOutcome(pass, known bool) EvalOutcome {
	if !known {
		return EvalUnknown
	}
	if pass {
		return EvalHit
	}
	return EvalMiss
}

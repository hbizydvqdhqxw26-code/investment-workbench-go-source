package capability

import (
	"slices"
	"strings"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/screener"
)

func evaluateScreenerScan(candidates []screenerCandidate, draft screener.ScreenSpecDraftValidation, board string,
	data screenerScanData, customs []screener.CustomIndicatorSpec, criteriaMaxBars int) ([]screenerScanHit, []screener.ScreenerGroupAggregate, []screener.RuleFunnelStat, int, int, map[string]bool, []screener.ScreenerUnknownItem) {
	spec := draft.Normalized
	initial, funnel, prefilterUnknowns := screenerScanFunnel(candidates, spec, board, data)
	tree := screener.EffectiveRuleTree(spec)
	programs := map[*screener.ScreenRule]*screener.Program{}
	for _, rule := range tree.ActiveRules() {
		var source string
		switch rule.Field {
		case "expr":
			source, _ = rule.Value.(string)
		case "block":
			source, _, _ = screener.CompileBlockRule(*rule)
		default:
			if indExpr, matched, err := screener.CompileIndicatorFieldRule(*rule); matched && err == nil {
				source = indExpr
			}
		}
		if strings.TrimSpace(source) != "" {
			programs[rule], _ = screener.CompileWithCustom(source, customs)
		}
	}
	criteriaSeriesByCandidate := make([]*screener.Series, len(candidates))
	bjUnknownByCandidate := make([][]string, len(candidates))
	results, stats := screener.EvalRuleTreeWithFunnel(len(candidates), initial, tree,
		func(i int, rule *screener.ScreenRule) (screener.EvalOutcome, string, *screener.HitEvidence, bool) {
			c := candidates[i]
			if !c.present {
				return screener.EvalUnknown, "缺少该证券当日行情", nil, true
			}
			trackBJ := initial[i] != screener.EvalMiss && strings.HasPrefix(c.hit.Code, "bj")
			if prog := programs[rule]; prog != nil {
				evalSeries := criteriaSeriesByCandidate[i]
				if evalSeries == nil {
					evalSeries = c.series.CausalWindow(c.hit.SignalDate, criteriaMaxBars)
					criteriaSeriesByCandidate[i] = evalSeries
				}
				out, ev := prog.EvalEvidenceAtDate(evalSeries, c.hit.SignalDate)
				if out == screener.EvalUnknown {
					if trackBJ {
						bjUnknownByCandidate[i] = append(bjUnknownByCandidate[i], prog.UsedIdents()...)
					}
					return out, prog.UnknownReason(evalSeries, c.hit.SignalDate), ev, prog.UsesSnapshot()
				}
				return out, "", ev, false
			}
			out, _ := screener.EvalScalarRule(*rule, screener.ScalarFacts{
				Number: c.number(rule.Field), Text: c.strings[rule.Field], Bool: c.boolean(rule.Field),
				ConceptsLoaded: data.conceptsLoaded, ConceptsComplete: data.conceptsComplete,
				CoveredIndexes: data.constituentsCovered, AbsentBound: c.scalarBounds[rule.Field],
			})
			if out == screener.EvalUnknown && trackBJ {
				bjUnknownByCandidate[i] = append(bjUnknownByCandidate[i], rule.Field)
			}
			return out, "", nil, out == screener.EvalUnknown
		}, true, func(i int) (string, string) { return candidates[i].hit.Code, candidates[i].hit.Name })
	funnel = append(funnel, stats...)
	bjUnknownByField := map[string]bool{}
	for _, fields := range bjUnknownByCandidate {
		for _, field := range fields {
			bjUnknownByField[field] = true
		}
	}

	var sortProgram *screener.Program
	if spec.SortExpr != "" {
		sortProgram, _ = screener.CompileWithCustom(spec.SortExpr, customs)
	}
	evaluable, unknown := 0, 0
	matches := make([]screenerCandidate, 0)
	for i, result := range results {
		//exhaustive:enforce
		switch result.Outcome {
		case screener.EvalUnknown:
			unknown++
		case screener.EvalMiss:
			if initial[i] != screener.EvalMiss {
				evaluable++
			}
		case screener.EvalHit:
			evaluable++
			c := candidates[i]
			c.hit.Evidence = append([]screener.HitEvidence{}, result.Evidences...)
			for j := range c.hit.Evidence {
				ev := &c.hit.Evidence[j]
				if c.hit.TriggerDate == c.hit.SignalDate && ev.TriggerDate != "" {
					c.hit.TriggerDate = ev.TriggerDate
				}
				for _, bar := range ev.KeyBars {
					if bar.Date != "" && !slices.ContainsFunc(c.hit.KeyBars, func(k screener.KeyBarRef) bool { return k.Date == bar.Date }) {
						c.hit.KeyBars = append(c.hit.KeyBars, bar)
					}
				}
			}
			if score, ok := sortProgram.EvalValueAtDate(c.series, c.hit.SignalDate); ok {
				c.hit.SortScore = &score
			}
			matches = append(matches, c)
		}
	}

	sortScreenerCandidates(matches, spec)
	hits := make([]screenerScanHit, 0, len(matches))
	groupRows := make([]screener.GroupRowInput, 0, len(matches))
	for _, c := range matches {
		hits = append(hits, c.hit)
		if spec.GroupBy != "" {
			var boardCount *int
			if n, ok := c.numbers["board_count"]; ok {
				count := int(n)
				boardCount = &count
			}
			groupRows = append(groupRows, screener.GroupRowInput{
				Code: c.hit.Code, Name: c.hit.Name, Board: c.hit.Board, Industry: c.hit.Industry,
				ChangePct: c.number("change_pct"), Amount: c.number("amount"), InZT: c.numbers["in_zt"] == 1,
				BoardCount: boardCount, BoardType: c.strings["board_type"], Reason: c.strings["reason"],
			})
		}
	}
	aggregates := append([]screener.ScreenerGroupAggregate{}, screener.AggregateGroups(groupRows, spec.GroupBy)...)
	return hits, aggregates, funnel, evaluable, unknown, bjUnknownByField, screener.CollectUnknownItems(prefilterUnknowns, results)
}

func screenerScanFunnel(candidates []screenerCandidate, spec screener.ScreenSpec, board string,
	data screenerScanData) ([]screener.EvalOutcome, []screener.RuleFunnelStat, [][]screener.ScreenerUnknownItem) {
	inputs := make([]screener.PrefilterCandidate, len(candidates))
	codeAllow := make(map[string]struct{}, len(spec.Scope.Codes))
	for _, code := range spec.Scope.Codes {
		codeAllow[code] = struct{}{}
	}
	pool := strings.ToLower(spec.Scope.Value)
	members, available := data.pools[pool]
	for i, c := range candidates {
		_, member := members[c.hit.Code]
		inputs[i] = screener.PrefilterCandidate{
			Code: c.hit.Code, Name: c.hit.Name, Board: c.hit.Board, Present: c.present,
			IsST: c.boolean("is_st"), Suspended: c.boolean("suspended"), ListDays: c.number("list_days"),
			Pool: screener.PoolMembership(pool, c.settledTDX, available, member, c.number("in_"+pool)),
		}
		if inputs[i].ListDays == nil && c.present {
			inputs[i].ListDays = c.series.ProvenListDays(c.hit.SignalDate, spec.Exclude.ExcludeNewDays)
		}
	}
	return screener.EvalPrefilters(spec, inputs, codeAllow, false, board, true)
}

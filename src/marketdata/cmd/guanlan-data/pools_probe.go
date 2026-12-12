package main

import (
	"encoding/json"
	"io"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/pools"

	"github.com/spf13/cobra"
)

func newPoolsProbeCmd(name string, hidden bool, out io.Writer) *cobra.Command {
	var date, source string
	var force bool
	var listDays int
	cmd := &cobra.Command{
		Use:    name,
		Short:  "Probe online four-pool providers directly without writing to SQLite",
		Hidden: hidden,
		Args:   cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if offline, _ := cmd.Flags().GetBool("offline"); offline {
				return flagErrorf("probe pools requires online access")
			}
			configureProduct()
			if date == "" {
				return flagErrorf("用法：guanlan-data %s --date YYYY-MM-DD [--source NAME] [--force] [--list-days N]", cmd.CommandPath())
			}
			if listDays > 0 {
				diffs, err := pools.ReconcileLists(cmd.Context(), date, listDays)
				if err != nil {
					return err
				}
				return writeProbeJSON(out, listReconcileReport(date, diffs))
			}
			results, err := pools.Probe(cmd.Context(), date, source, force)
			if err != nil {
				return err
			}
			return writeProbeJSON(out, results)
		},
	}
	cmd.Flags().StringVar(&date, "date", "", "交易日 YYYY-MM-DD 或 YYYYMMDD（必填）")
	cmd.Flags().StringVar(&source, "source", "", "只测一个来源：eastmoney-push2ex / ths-datacenter（默认全部）")
	cmd.Flags().BoolVar(&force, "force", false, "能力声明不支持（超出历史深度）也照样请求")
	cmd.Flags().IntVar(&listDays, "list-days", 0, "以 --date 为终点往前 N 个交易日，逐日对比盘后包算出的涨停/炸板/跌停名单与同花顺三池")
	return cmd
}

func writeProbeJSON(out io.Writer, v any) error {
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

// listReconcileReport 汇总逐日对账：一致的天只计数，不一致、取不到或有未知连板数的天原样列出。
func listReconcileReport(end string, diffs []pools.ListDiff) map[string]any {
	var matched, member, board, failed, unknownBoards int
	var shown []pools.ListDiff
	for _, d := range diffs {
		switch {
		case d.Error != "":
			failed++
		case d.Matches():
			matched++
		}
		if len(d.OnlyComputed)+len(d.OnlyTHS) > 0 {
			member++
		}
		if len(d.BoardDiff) > 0 {
			board++
		}
		unknownBoards += len(d.BoardUnknown)
		if !d.Matches() || len(d.BoardUnknown)+len(d.Unknown) > 0 {
			shown = append(shown, d)
		}
	}
	return map[string]any{"end": end, "days": len(diffs), "matched_days": matched, "member_diff_days": member,
		"board_diff_days": board, "error_days": failed, "board_unknown": unknownBoards, "days_not_matched": shown}
}

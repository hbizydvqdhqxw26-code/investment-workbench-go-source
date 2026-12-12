package main

import (
	"encoding/json"
	"io"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/breadth"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/index"

	"github.com/spf13/cobra"
)

func newMarketHistoryProbeCmd(name, kind string, hidden bool, out io.Writer) *cobra.Command {
	var date, source, symbol string
	var force bool
	short := "Probe online breadth provider directly without writing to SQLite"
	if kind == "index" {
		short = "Probe online index daily provider directly without writing to SQLite"
	}
	cmd := &cobra.Command{
		Use:    name,
		Short:  short,
		Hidden: hidden,
		Args:   cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if offline, _ := cmd.Flags().GetBool("offline"); offline {
				return flagErrorf("probe %s requires online access", kind)
			}
			configureProduct()
			if date == "" {
				return flagErrorf("用法：guanlan-data %s --date YYYY-MM-DD", cmd.CommandPath())
			}
			enc := json.NewEncoder(out)
			enc.SetIndent("", "  ")
			if kind == "index" {
				if symbol == "" {
					return flagErrorf("用法：guanlan-data %s --date YYYY-MM-DD --symbol sh000001|sz399106", cmd.CommandPath())
				}
				results, err := index.Probe(cmd.Context(), symbol, date, source, force)
				if err != nil {
					return err
				}
				return enc.Encode(results)
			}
			results, err := breadth.Probe(cmd.Context(), date, source, force)
			if err != nil {
				return err
			}
			return enc.Encode(results)
		},
	}
	cmd.Flags().StringVar(&date, "date", "", "交易日 YYYY-MM-DD（必填）")
	cmd.Flags().StringVar(&source, "source", "", "只测试此来源")
	cmd.Flags().BoolVar(&force, "force", false, "忽略来源能力声明，直接探测")
	if kind == "index" {
		cmd.Flags().StringVar(&symbol, "symbol", "", "指数 sh000001 或 sz399106（必填）")
	}
	return cmd
}

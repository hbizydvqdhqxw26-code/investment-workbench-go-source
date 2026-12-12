package main

import (
	"strings"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/capability"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/internal/product"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/spf13/cobra"
)

func newArchiveImportCmd(app *cliApp) *cobra.Command {
	var source, boards string
	var dryRun bool
	cmd := &cobra.Command{
		Use: "import", Short: "Import explicitly selected legacy archives into the standalone profile", Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if strings.TrimSpace(source) == "" {
				return flagErrorf("data import requires --from-stock-db")
			}
			if app.noStore && !dryRun {
				return flagErrorf("data import requires persistent storage; use --dry-run with --no-store")
			}
			dir, err := product.CheckedDataDir(app.dataDir)
			if err != nil {
				return err
			}
			report, err := product.ImportArchive(cmd.Context(), dir, source, boards, dryRun)
			p := capability.Packet{
				Layer: resolve.LayerFrozen, Provider: archiveText("SQLite"), Projection: "data_import",
				Status: contract.StatusOK, Params: map[string]any{"dry_run": dryRun},
				Errors: map[string]string{},
				Note:   archiveText("仅从明确指定的旧库和可选板块文件导入。已存在的历史记录按来源身份去重，原文件保持只读。"),
				Units: map[string]string{
					"rows_seen": contract.UnitRecord, "rows_written": contract.UnitRecord, "rows_skipped": contract.UnitRecord,
				},
			}
			if err != nil {
				p.Status = contract.StatusUnavailable
				p.Errors["archive"] = err.Error()
			} else if len(report.Gaps) > 0 {
				p.Status = contract.StatusPartial
			}
			if len(report.Tables) > 0 || err == nil {
				p.Data = &capability.Result{CurrentState: report, Gaps: report.Gaps}
			}
			raw, err := p.JSON()
			if err != nil {
				return err
			}
			return emitRawPacket(app.out, app.stderr, raw, outputOpts{format: app.format, fields: app.fields, strictExit: true})
		},
	}
	cmd.Flags().StringVar(&source, "from-stock-db", "", "explicit source SQLite database (read only)")
	cmd.Flags().StringVar(&boards, "boards-file", "", "explicit dynamic-boards.json to import")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "report source coverage without writing the standalone profile")
	return cmd
}

func archiveText(s string) *string { return &s }

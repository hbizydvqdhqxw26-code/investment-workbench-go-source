package main

import (
	"encoding/json"
	"fmt"
	"io"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/capability"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/spf13/cobra"
)

func newPreparationCmd(app *cliApp, prepare bool) *cobra.Command {
	name, short := "plan", "Check which query inputs are available offline"
	if prepare {
		name, short = "prepare", "Fetch and store inputs for a query"
	}
	return &cobra.Command{
		Use: name + " -- QUERY [FLAGS]", Short: short,
		Args: func(cmd *cobra.Command, args []string) error {
			if cmd.ArgsLenAtDash() != 0 || len(args) == 0 {
				return flagErrorf("data %s requires -- followed by a query", name)
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if prepare && (app.noStore || app.offline) {
				return flagErrorf("data prepare requires online access and a writable store")
			}
			ctx, record := resolve.WithResolutionRecord(cmd.Context())
			var out io.Writer = io.Discard
			if prepare {
				out = app.out
				ctx = resolve.WithPreparation(ctx)
			}
			child := &cliApp{out: out, stderr: app.stderr}
			root := newRootCmd(child)
			root.PersistentPreRunE = func(query *cobra.Command, _ []string) error {
				if query.Annotations[annotationQuery] != "true" {
					return flagErrorf("data %s requires a data query", name)
				}
				if save := query.Flags().Lookup("save"); save != nil && save.Changed && save.Value.String() != "-" {
					return flagErrorf("data %s does not write review records", name)
				}
				if child.dataDir == "" {
					child.dataDir = app.dataDir
				}
				if prepare && (child.noStore || child.offline) {
					return flagErrorf("data prepare requires online access and a writable store")
				}
				child.offline = !prepare
				child.noStore = child.noStore || app.noStore
				if !prepare {
					child.format, child.fields = "json", nil
				} else if !query.Flags().Changed("format") {
					child.format = app.format
				}
				return nil
			}
			err := runCommand(ctx, root, args, out, app.stderr)
			if err != nil && !isSilentError(err) {
				return err
			}
			report := record.Report()
			if prepare {
				raw, _ := json.Marshal(report)
				fmt.Fprintf(app.stderr, "data prepare %s\n", raw)
				return err
			}
			p := capability.DataPlanPacket(map[string]any{"query": args}, report)
			return emitCapabilityPacket(app.out, app.stderr, p, outputOpts{format: app.format, fields: app.fields, strictExit: true})
		},
	}
}

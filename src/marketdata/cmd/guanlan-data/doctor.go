package main

import (
	"context"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/capability"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/internal/product"
	"github.com/spf13/cobra"
)

func newDoctorCmd(app *cliApp) *cobra.Command {
	var probe bool
	cmd := &cobra.Command{
		Use: "doctor", Short: "Inspect the standalone profile and data coverage", Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if probe && app.offline {
				return flagErrorf("data doctor --probe is incompatible with --offline")
			}
			return emitCapabilityPacket(app.out, app.stderr, doctorPacket(cmd.Context(), app, probe),
				outputOpts{format: app.format, fields: app.fields, strictExit: true})
		},
	}
	cmd.Flags().BoolVar(&probe, "probe", false, "run the existing online source probes")
	return cmd
}

func (app *cliApp) doctorInput() capability.DoctorInput {
	dataDir, err := product.CheckedDataDir(app.dataDir)
	return capability.DoctorInput{
		Version: buildVersion, Commit: buildCommit, Protocol: protocolBaseline,
		DataDir: dataDir, DataDirErr: err, ConfigDir: product.DefaultConfigDir(),
	}
}

func (app *cliApp) mcpDoctor(ctx context.Context) capability.Packet {
	in := app.doctorInput()
	in.Session = app.session
	return capability.Doctor(ctx, in)
}

func doctorPacket(ctx context.Context, app *cliApp, probe bool) capability.Packet {
	in := app.doctorInput()
	in.ShowPaths, in.Probe = true, probe
	configureProduct()
	session, closeStore, err := product.Open(ctx, product.Options{
		DataDir: in.DataDir, ConfigDir: in.ConfigDir, NoStore: app.noStore || in.DataDirErr != nil,
	}, buildVersion)
	if err == nil {
		defer closeStore()
	}
	in.Session, in.StoreErr = session, err
	return capability.Doctor(ctx, in)
}

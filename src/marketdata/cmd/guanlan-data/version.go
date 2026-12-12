package main

import (
	"fmt"
	"io"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/internal/product"
	"github.com/spf13/cobra"
)

var (
	buildVersion = "dev"
	buildCommit  = "unknown"
	buildTime    = "unknown"
)

const protocolBaseline = "C06 / MCP 2025-11-25 / CLI v1"

func formatVersionLine() string {
	return fmt.Sprintf("guanlan-data %s (commit %s, built %s, protocol %s, schema_version %d)", buildVersion, buildCommit, buildTime, protocolBaseline, product.SchemaVersion)
}

func newVersionCmd(out io.Writer) *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print build version, commit, and protocol baseline",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			_, err := fmt.Fprintln(out, formatVersionLine())
			return err
		},
	}
}

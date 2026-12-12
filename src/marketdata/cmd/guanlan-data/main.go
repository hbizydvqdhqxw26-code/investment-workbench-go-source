package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/capability"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/internal/product"
	"github.com/spf13/cobra"
)

// cliApp 承载根级通用选项（--format / --fields / --offline）与输出流。
type cliApp struct {
	out, stderr io.Writer
	format      string
	fields      []string
	offline     bool
	dataDir     string
	noStore     bool
	source      capability.AnomalySource
	session     *product.Session
}

const annotationLegacy = "guanlan.legacy"
const annotationQuery = "guanlan.query"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	err := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	if err != nil {
		if !isSilentError(err) {
			fmt.Fprintln(os.Stderr, err)
		}
		os.Exit(exitCodeFor(err))
	}
}

// run 构造标准 Cobra 命令树并执行。旧扁平命令以根级隐藏命令挂载、沿用旧退出语义；
// 新分域命令启用 0/1/2/130 语义退出码与 stdout/stderr 隔离。
func run(ctx context.Context, args []string, out, stderr io.Writer) error {
	app := &cliApp{out: out, stderr: stderr}
	return runCommand(ctx, newRootCmd(app), args, out, stderr)
}

func runCommand(ctx context.Context, root *cobra.Command, args []string, out, stderr io.Writer) error {
	ctx = capability.WithDailyPreparationOutput(ctx, args, stderr)
	root.SetArgs(args)
	root.SetOut(out)
	root.SetErr(stderr)
	cmd, err := root.ExecuteContextC(ctx)
	if err == nil {
		return nil
	}
	if strings.HasPrefix(err.Error(), "unknown command") || strings.HasPrefix(err.Error(), "unknown flag") {
		err = wrapFlagError(err)
	}
	if cmd != nil && cmd.Annotations[annotationLegacy] == "true" && !errors.Is(err, context.Canceled) {
		// 旧根级兼容命令过渡期保留旧退出码 1（含参数错），避免打断既有脚本。
		var ce *codedError
		if errors.As(err, &ce) {
			return err
		}
		return &codedError{code: exitError, err: err}
	}
	return err
}

func newRootCmd(app *cliApp) *cobra.Command {
	root := &cobra.Command{
		Use:           "guanlan-data",
		Short:         "Guanlan read-only market data CLI and MCP server",
		Long:          "观澜独立取数 CLI / MCP。数据包命令输出 C06 外壳；stdout 只写载荷，诊断写 stderr。",
		Version:       buildVersion,
		SilenceErrors: true,
		SilenceUsage:  true,
	}
	root.SetVersionTemplate(formatVersionLine() + "\n")
	root.CompletionOptions.DisableDefaultCmd = true
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error { return wrapFlagError(err) })
	defaultHelp := root.HelpFunc()
	root.SetHelpFunc(func(c *cobra.Command, args []string) {
		// 帮助也先装载 CLI 自己的出口与 Key 配置，与取数命令一致。
		configureProduct()
		defaultHelp(c, args)
	})
	pf := root.PersistentFlags()
	stringEnumFlag(root, pf, &app.format, "format", "json", []string{"json", "md", "csv"}, "output format")
	csvListFlag(pf, &app.fields, "fields", "tabular projections only: keep these row fields (comma separated)")
	pf.BoolVar(&app.offline, "offline", false, "strict offline mode (read local archives only)")
	pf.StringVar(&app.dataDir, "data-dir", "", "standalone market data directory")
	pf.BoolVar(&app.noStore, "no-store", false, "use only in-memory market data")

	addDomainCommands(root, app)
	addLegacyCommands(root, app)
	root.AddCommand(newVersionCmd(app.out))
	return root
}

func markLegacy(cmd *cobra.Command, stderr io.Writer) *cobra.Command {
	if cmd.Annotations == nil {
		cmd.Annotations = map[string]string{}
	}
	cmd.Annotations[annotationLegacy] = "true"
	// 旧命令帮助沿用写 stderr。
	cmd.SetOut(stderr)
	return cmd
}

func noArgs(cmd *cobra.Command, args []string) error {
	if len(args) > 0 {
		return flagErrorf("%s: unexpected arguments %q", cmd.CommandPath(), args)
	}
	return nil
}

func domainGroup(use, short string) *cobra.Command {
	return &cobra.Command{Use: use, Short: short, Args: noArgs}
}

func addDomainCommands(root *cobra.Command, app *cliApp) {
	groups := map[string]*cobra.Command{
		"market":  domainGroup("market", "Market state, rank, sparks, and anomaly process"),
		"pool":    domainGroup("pool", "Four-pool archived snapshots"),
		"board":   domainGroup("board", "Board rank, members, and dynamic boards"),
		"stock":   domainGroup("stock", "Security search, quote, bars, fundamentals, notices, reports, evidence"),
		"news":    domainGroup("news", "Telegraph and policy news archives"),
		"screen":  domainGroup("screen", "Screener catalog, indicators, draft, scan, study"),
		"review":  domainGroup("review", "Offline review packages"),
		"history": domainGroup("history", "Frozen snapshots, bars, fund flow, futures"),
		"data":    domainGroup("data", "Archive coverage and current time"),
		"probe":   domainGroup("probe", "Per-source online probes (no writes)"),
	}
	for _, spec := range packetSpecs() {
		if spec.domain == "" {
			continue
		}
		parent, ok := groups[spec.domain]
		if !ok {
			continue
		}
		parent.AddCommand(newPacketCmd(app, spec, spec.leaf, true))
	}
	groups["review"].AddCommand(newReviewMarketCmd(app))
	groups["data"].AddCommand(newDoctorCmd(app), newArchiveImportCmd(app), newExportCmd(app))
	groups["data"].AddCommand(newCollectCmd(app), newJobsCmd(app), newCompareCmd(app))
	groups["data"].AddCommand(newPreparationCmd(app, false), newPreparationCmd(app, true))
	groups["probe"].AddCommand(newPoolsProbeCmd("pools", false, app.out))
	groups["probe"].AddCommand(newMarketHistoryProbeCmd("breadth", "breadth", false, app.out))
	groups["probe"].AddCommand(newMarketHistoryProbeCmd("index", "index", false, app.out))
	for _, g := range groups {
		root.AddCommand(g)
	}
	root.AddCommand(newLhbCmd(app))
	root.AddCommand(newMCPCmd(app))
}

func addLegacyCommands(root *cobra.Command, app *cliApp) {
	for _, spec := range packetSpecs() {
		if spec.legacy == "" || spec.legacy == "lhb" {
			continue
		}
		cmd := newPacketCmd(app, spec, spec.legacy, false)
		cmd.Hidden = true
		root.AddCommand(markLegacy(cmd, app.stderr))
	}
	root.AddCommand(markLegacy(newPoolsProbeCmd("pools-probe", true, app.out), app.stderr))
	root.AddCommand(markLegacy(newMarketHistoryProbeCmd("breadth-probe", "breadth", true, app.out), app.stderr))
	root.AddCommand(markLegacy(newMarketHistoryProbeCmd("index-probe", "index", true, app.out), app.stderr))
}

func writeRawPacket(w io.Writer, raw []byte) error {
	_, err := w.Write(append(raw, '\n'))
	return err
}

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/capability"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"

	"github.com/spf13/cobra"
)

type reviewMarketFlags struct {
	in                        capability.MarketReviewInput
	save, load, file, sqlFile string
	detail                    string
}

func writeReviewHeaderBody(b *strings.Builder, p map[string]any) {
	d, _ := p["data"].(map[string]any)
	a, _ := p["params"].(map[string]any)
	f, _ := d["process"].(map[string]any)
	e, _ := d["evidence"].(map[string]any)
	fmt.Fprintf(b, "%v · %v 至 %v · %v 固定 %v 只 · %v / %v\n\n", a["view"], f["start"], a["date"], a["anchor"], f["member_count"], f["selection"], a["level"])
	b.WriteString("定稿未复权。价格、成交额为元，涨幅为 %。t=0 为查询截止日，结算时为到期日。明细和完整口径见 JSON。\n\n")
	show := func(m map[string]any, keys ...string) {
		for _, k := range keys {
			v := m[k]
			if v == nil || v == "" {
				continue
			}
			s, ok := v.(string)
			if !ok {
				raw, _ := json.Marshal(v)
				s = string(raw)
			}
			fmt.Fprintf(b, "- %s  %s\n", k, s)
		}
	}
	show(a, "pick", "control", "metric", "min_cell")
	show(f, "scope_mode", "scope", "member_preview", "saved_at")
	if record, ok := f["record"]; ok {
		if raw, err := json.Marshal(record); err == nil {
			fmt.Fprintf(b, "\n原判仅输出，尚未写入文件。请单独保存下列 JSON。\n\n```json\n%s\n```\n\n", raw)
		}
	}
	show(e, "membership_change", "comparison", "context", "thesis", "reference", "stance", "layer", "parent_digest", "revision", "rolling")
	if e["outcome"] != "unscored" {
		show(e, "issued", "due", "expect", "due_coverage", "proof", "outcome", "relative_result", "scope")
	}
}

func newReviewMarketCmd(app *cliApp) *cobra.Command {
	rf := &reviewMarketFlags{}
	var offline bool
	cmd := &cobra.Command{
		Use:   "market",
		Short: "Offline market review with fixed cohorts, cross-day tracking, and read-only SQL",
		Long:  "定稿日线复盘入口。先用 --view schema 查看字段。--pick 在 anchor 截面选人，--sql 可跨日自由计算。",
		Example: "  guanlan-data review market --date 2026-12-03 --format md\n" +
			"  guanlan-data review market --date 2026-12-03 --anchor 2026-12-02 --pool zt --view track --format md",
		Args:        cobra.NoArgs,
		Annotations: map[string]string{annotationQuery: "true"},
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			if offline || app.offline {
				ctx = resolve.WithOffline(ctx)
			}
			if app.noStore {
				ctx = capability.WithoutDailyPreparation(ctx)
			}
			warning, closeStore, err := app.openStore(ctx, rf.in.View != "schema" && !resolve.Offline(ctx))
			if err != nil {
				return err
			}
			defer closeStore()
			return rf.run(ctx, app.source, app.out, app.stderr, outputOpts{
				storeWarning: warning,
				format:       app.format,
				fields:       app.fields,
				strictExit:   true,
				boundRows:    rf.boundRows(cmd, app.format),
			})
		},
	}
	fs := cmd.Flags()
	i := &rf.in
	fs.StringVar(&i.Date, "date", "", "Shanghai close cutoff YYYY-MM-DD (required)")
	fs.IntVar(&i.Days, "days", 5, "visible sessions, extended back to anchor if needed (1..550)")
	stringEnumFlag(cmd, fs, &i.View, "view", "", capability.ReviewMarketEnums["view"], "projection view")
	fs.StringVar(&i.Anchor, "anchor", "", "freeze membership and level here (YYYY-MM-DD)")
	stringEnumFlag(cmd, fs, &i.Level, "level", "", capability.ReviewMarketEnums["level"], "reference price level")
	csvListFlag(fs, &i.Codes, "code", "A-share codes; repeat or separate with commas")
	addHiddenFlagAlias(fs, "code", "codes")
	fs.StringVar(&rf.file, "codes-file", "", "UTF-8 code list file or - for stdin")
	fs.StringVar(&i.Group, "group", "", "current watchlist group (not historical membership)")
	stringEnumFlag(cmd, fs, &i.Pool, "pool", "", capability.ReviewMarketEnums["pool"], "frozen anchor pool")
	fs.StringVar(&i.Pick, "pick", "", "anchor-only SELECT returning code and optionally cohort and level")
	fs.StringVar(&i.SQL, "sql", "", "read-only SQLite SELECT over daily, latest, members, selected, track, sessions")
	fs.StringVar(&rf.sqlFile, "sql-file", "", "UTF-8 SQL file or - for stdin")
	fs.IntVar(&i.Limit, "limit", 100, "maximum displayed rows, 0 returns all")
	fs.IntVar(&i.Neighbors, "neighbors", 30, "historical neighbors per center for peers (use --days 61)")
	fs.StringVar(&i.Control, "control", "", "compare: comma-separated venue,ret5,vol20,amount20 fixed on anchor")
	stringEnumFlag(cmd, fs, &i.Metric, "metric", "", capability.ReviewMarketEnums["metric"], "matched comparison metric")
	fs.IntVar(&i.MinCell, "min-cell", 5, "minimum observations per side per stratum")
	fs.StringVar(&rf.save, "save", "", "create a new JSON record, or - to return data.process.record without writing")
	fs.StringVar(&rf.load, "load", "", "read a record or --save - JSON packet from a file or - (stdin)")
	fs.StringVar(&i.Thesis, "thesis", "", "reason, expectation and invalidation conditions")
	fs.StringVar(&i.Reference, "reference", "", "dated comparison forecast, source and horizon")
	stringEnumFlag(cmd, fs, &i.Stance, "stance", "", capability.ReviewMarketEnums["stance"], "forecast stance relative to reference")
	fs.StringVar(&i.Due, "due", "", "exact later trading date YYYY-MM-DD")
	fs.StringVar(&i.Expect, "expect", "", "one-row SELECT returning result (1,0,NULL); optional expected_n, valid_n, min_coverage columns gate coverage")
	stringEnumFlag(cmd, fs, &i.Layer, "layer", "", capability.ReviewMarketEnums["layer"], "judgment layer recorded with --save")
	fs.StringVar(&i.Parent, "parent", "", "digest of the earlier record this one keeps, revises or overturns")
	stringEnumFlag(cmd, fs, &i.Revision, "revision", "", capability.ReviewMarketEnums["revision"], "relation to --parent")
	stringEnumFlag(cmd, fs, &rf.detail, "detail", "summary", capability.ReviewMarketEnums["detail"], "payload budget: summary keeps whole rows within 24KB (default unless --limit 0 or csv); full returns every row")
	stringEnumFlag(cmd, fs, &i.ScopeMode, "scope-mode", "", capability.ReviewMarketEnums["scope_mode"], "sample semantics; default by view, never changed by --save")
	fs.BoolVar(&offline, "offline", false, "read only finalized local market archives")
	return cmd
}

// boundRows 默认按 24KB 完整行预算输出；显式 --limit 0 或 CSV 导出视为要全量，--detail 显式给出时以它为准。
func (f *reviewMarketFlags) boundRows(cmd *cobra.Command, format string) bool {
	fs := cmd.Flags()
	if !fs.Changed("detail") && (format == "csv" || (fs.Changed("limit") && f.in.Limit == 0)) {
		return false
	}
	return f.detail == "summary"
}

func readReviewText(path string) (string, error) {
	var b []byte
	var err error
	if path == "-" {
		b, err = io.ReadAll(os.Stdin)
	} else {
		b, err = os.ReadFile(path)
	}
	return strings.TrimPrefix(string(b), "\ufeff"), err
}

func (f *reviewMarketFlags) run(ctx context.Context, s capability.AnomalySource, out, stderr io.Writer, opts outputOpts) error {
	i := &f.in
	stdin := 0
	for _, path := range []string{f.load, f.file, f.sqlFile} {
		if path == "-" {
			stdin++
		}
	}
	if stdin > 1 {
		return flagErrorf("only one of --load, --codes-file and --sql-file may read stdin")
	}
	if f.file != "" {
		raw, err := readReviewText(f.file)
		if err != nil {
			return err
		}
		codes := strings.Fields(strings.ReplaceAll(raw, ",", " "))
		if len(codes) == 0 {
			return flagErrorf("empty codes file")
		}
		i.Codes = append(i.Codes, codes...)
	}
	if f.sqlFile != "" {
		if i.SQL != "" {
			return flagErrorf("choose --sql or --sql-file")
		}
		raw, err := readReviewText(f.sqlFile)
		if err != nil {
			return err
		}
		if strings.TrimSpace(raw) == "" {
			return flagErrorf("empty SQL")
		}
		i.SQL = raw
	}
	if f.load != "" {
		raw, err := readReviewText(f.load)
		if err != nil {
			return err
		}
		var envelope struct {
			Projection string `json:"projection"`
			Data       struct {
				Process struct {
					Record json.RawMessage `json:"record"`
				} `json:"process"`
			} `json:"data"`
		}
		if err = json.Unmarshal([]byte(raw), &envelope); err != nil {
			return err
		}
		if envelope.Projection != "" {
			if envelope.Projection != "review_market" || len(envelope.Data.Process.Record) == 0 {
				return flagErrorf("packet has no saved record. Use the original JSON record or a --save - JSON packet")
			}
			raw = string(envelope.Data.Process.Record)
		}
		var p capability.ReviewPlan
		if err = json.Unmarshal([]byte(raw), &p); err != nil {
			return err
		}
		i.Plan = &p
	}
	i.Save = f.save != ""
	packet, plan, err := s.ReviewMarket(ctx, *i)
	if err != nil {
		return err
	}
	if i.Save && (plan == nil || packet.Data == nil) {
		return fmt.Errorf("未生成原判，未写入文件。%v", packet.Errors)
	}
	if f.save == "-" {
		process, ok := packet.Data.Process.(map[string]any)
		if !ok {
			return fmt.Errorf("missing review process")
		}
		process["record"] = plan
		process["record_output"] = "stdout_only"
	}
	if i.Save && f.save != "-" {
		b, e := json.MarshalIndent(plan, "", "  ")
		if e != nil {
			return e
		}
		file, e := os.OpenFile(f.save, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			if errors.Is(e, os.ErrPermission) {
				return fmt.Errorf("%w。未保存。可用 --save - --format json 返回完整记录，由调用方在可写目录独占新建文件，随后用 --load 核对", e)
			}
			return e
		}
		_, e = file.Write(append(b, '\n'))
		ce := file.Close()
		if e != nil || ce != nil {
			os.Remove(f.save)
			if e != nil {
				return e
			}
			return ce
		}
	}
	resolve.RecordResult(ctx, packet.Status)
	return emitCapabilityPacket(out, stderr, packet, opts)
}

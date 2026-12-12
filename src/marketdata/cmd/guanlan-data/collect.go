package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/capability"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/concepts"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/internal/product"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/spf13/cobra"
)

// 期指日报东财约 17:30–20:00 发布：16:30 起每 30 分钟取一次，22:40 后当天不再取。
const (
	futuresCollectOpen  = 16*time.Hour + 30*time.Minute
	futuresCollectClose = 22*time.Hour + 40*time.Minute
	futuresCollectRetry = 30 * time.Minute
	// 板块日资金在收盘后观测一次即为终值：15:10 起，未取到终值时每 30 分钟重试到 20:00。
	fundFlowCollectOpen  = 15*time.Hour + 10*time.Minute
	fundFlowCollectClose = 20 * time.Hour
	// 财联社近期快讯缓存只有最近一段，按分钟留存。
	telegraphCollectInterval = time.Minute
	// 东财异动流只给最新一页：交易日集合竞价起至收盘后 5 分钟，每分钟留存一次。
	anomalyCollectInterval = time.Minute
	anomalyCollectTail     = 5
)

func collectDomains() []product.CollectDomain {
	return []product.CollectDomain{
		{Name: "anomaly", Next: nextAnomalyCollect, Run: collectAnomaly},
		{Name: "concepts", Next: nextConceptsCollect, Run: collectConcepts},
		{Name: "fundflow", Next: nextFundFlowCollect, Run: collectFundFlow},
		{Name: "futures", Next: nextFuturesCollect, Run: collectFutures},
		{Name: "minute", Next: nextMinuteCollect, Run: collectMinute},
		{Name: "policy", Next: nextPolicyCollect, Run: collectPolicy},
		{Name: "pools", Next: nextPoolsCollect, Run: collectPools},
		{Name: "telegraph", Next: func(now time.Time, _ string, _ bool) time.Time { return now.Add(telegraphCollectInterval) }, Run: collectTelegraph},
	}
}

func collectDomainNames() []string {
	var names []string
	for _, d := range collectDomains() {
		names = append(names, d.Name)
	}
	return names
}

func futuresCollectDay(day time.Time) bool {
	if v := market.TradingDayAt(day); v.Known {
		return v.IsTrading
	}
	return day.Weekday() != time.Saturday && day.Weekday() != time.Sunday
}

// nextWindowCollect 当天交易日的资料未覆盖时在发布窗口内按 retry 重试，覆盖后或窗口已过则排到下一个交易日窗口开始。
func nextWindowCollect(now time.Time, watermark string, open, closing, retry time.Duration) time.Time {
	local := now.In(market.TradingLocation)
	for offset := range 15 {
		day := time.Date(local.Year(), local.Month(), local.Day()+offset, 0, 0, 0, 0, market.TradingLocation)
		if day.Format(time.DateOnly) <= watermark || !futuresCollectDay(day) {
			continue
		}
		if start := day.Add(open); local.Before(start) {
			return start
		}
		if end := day.Add(closing); local.Before(end) {
			if next := local.Add(retry); next.Before(end) {
				return next
			}
			return end
		}
	}
	return local.Add(24 * time.Hour)
}

func nextFuturesCollect(now time.Time, watermark string, _ bool) time.Time {
	return nextWindowCollect(now, watermark, futuresCollectOpen, futuresCollectClose, futuresCollectRetry)
}

// 概念成员东财只给当前归属，历史补不回来：每个交易日收盘定稿后取一次存进 market.db，
// 未取到完整定稿时每 30 分钟重试到 22:40；过了零点再取就只是盘前预览，不算当天的。
func nextConceptsCollect(now time.Time, watermark string, _ bool) time.Time {
	open := time.Duration(market.TradingSessionBounds().Close)*time.Minute + concepts.Spec().FinalizeAfter
	return nextWindowCollect(now, watermark, open, futuresCollectClose, futuresCollectRetry)
}

func collectConcepts(ctx context.Context, _ *sql.DB, now time.Time, _ string) (product.CollectOutcome, error) {
	day := now.In(market.TradingLocation).Format(time.DateOnly)
	snap, env := concepts.AsOf(ctx, day)
	out := product.CollectOutcome{Rows: len(snap.Rows), Detail: map[string]any{"as_of": snap.AsOf, "status": env.Status, "layer": env.Layer, "complete": snap.Complete}}
	if !env.HasValue() {
		return out, fmt.Errorf("概念成员 %s 未取到：%s", day, issueText(env.Issues))
	}
	// 以盘面全景实际读到的为准：本地能读回当天的完整定稿才推进水位。
	if stored, ok := concepts.LatestStored(ctx, day); ok && stored.AsOf == day {
		out.Watermark = day
	} else {
		out.Gaps = append(out.Gaps, fmt.Sprintf("概念成员 %s 取到 %d 只，尚未存成完整定稿（盘中或不完整），稍后重取", day, len(snap.Rows)))
	}
	return out, nil
}

func issueText(issues []contract.Issue) string {
	msgs := make([]string, 0, len(issues))
	for _, issue := range issues {
		msgs = append(msgs, issue.Code+" "+issue.Detail)
	}
	return strings.Join(msgs, "；")
}

func nextFundFlowCollect(now time.Time, watermark string, _ bool) time.Time {
	return nextWindowCollect(now, watermark, fundFlowCollectOpen, fundFlowCollectClose, futuresCollectRetry)
}

func collectFundFlow(ctx context.Context, db *sql.DB, now time.Time, _ string) (product.CollectOutcome, error) {
	res := capability.CollectFundFlowDaily(ctx, db, now)
	out := product.CollectOutcome{Detail: res}
	complete := 0
	for _, kind := range []string{capability.FundFlowBoardIndustry, capability.FundFlowBoardConcept} {
		out.Rows += int(res.Rows[kind])
		switch {
		case res.Errors[kind] != "":
			out.Gaps = append(out.Gaps, kind+"："+res.Errors[kind])
		case !res.Complete[kind]:
			out.Gaps = append(out.Gaps, kind+"：收盘前的观测，未标终值")
		default:
			complete++
		}
	}
	if len(res.Errors) == 2 {
		return out, errors.New(strings.Join(out.Gaps, "；"))
	}
	if complete == 2 {
		out.Watermark = res.Date
	}
	return out, nil
}

// nextAnomalyCollect 交易时段内每分钟一次，时段外排到下一个交易日的集合竞价开始。
func nextAnomalyCollect(now time.Time, _ string, _ bool) time.Time {
	local := now.In(market.TradingLocation)
	bounds := market.TradingSessionBounds()
	for offset := range 15 {
		day := time.Date(local.Year(), local.Month(), local.Day()+offset, 0, 0, 0, 0, market.TradingLocation)
		if !futuresCollectDay(day) {
			continue
		}
		if open := day.Add(time.Duration(bounds.AuctionStart) * time.Minute); local.Before(open) {
			return open
		}
		if local.Before(day.Add(time.Duration(bounds.Close+anomalyCollectTail) * time.Minute)) {
			return local.Add(anomalyCollectInterval)
		}
	}
	return local.Add(24 * time.Hour)
}

func collectAnomaly(ctx context.Context, db *sql.DB, now time.Time, watermark string) (product.CollectOutcome, error) {
	res, err := capability.CollectStockChanges(ctx, db, now)
	out := product.CollectOutcome{Rows: int(res.Saved), Detail: res}
	if err != nil {
		return out, err
	}
	if res.Latest != "" {
		out.Watermark = res.Date + " " + res.Latest
	}
	// 只有取满一页时才可能漏：本页最早一条仍晚于上次留存的最晚一条。
	if earliest := res.Date + " " + res.Earliest; res.Fetched >= capability.AnomalyPageSize &&
		strings.HasPrefix(watermark, res.Date+" ") && earliest > watermark {
		out.Gaps = append(out.Gaps, fmt.Sprintf("上次留存至 %s，本页最早 %s，其间异动超过一页的部分未留下", watermark, earliest))
	}
	return out, nil
}

func collectFutures(ctx context.Context, db *sql.DB, now time.Time, _ string) (product.CollectOutcome, error) {
	res := capability.ArchiveFuturesPositions(ctx, db, now, capability.FuturesArchiveDays)
	out := product.CollectOutcome{Detail: res}
	for _, n := range res.Rows {
		out.Rows += n
	}
	for _, variety := range capability.FuturesArchiveVarieties {
		if reason, ok := res.Errors[variety]; ok {
			out.Gaps = append(out.Gaps, variety+"："+reason)
		}
	}
	if len(res.Rows) == 0 {
		return out, errors.New(strings.Join(out.Gaps, "；"))
	}
	// 四个品种都取到才推进水位：水位是全部品种已覆盖到的交易日。
	if len(res.Errors) == 0 {
		for _, latest := range res.Latest {
			if out.Watermark == "" || latest < out.Watermark {
				out.Watermark = latest
			}
		}
	}
	return out, nil
}

func nextPolicyCollect(now time.Time, watermark string, ok bool) time.Time {
	if !ok {
		return now.Add(futuresCollectRetry)
	}
	return capability.NextPolicyCollect(now, watermark)
}

func collectPolicy(ctx context.Context, db *sql.DB, now time.Time, _ string) (product.CollectOutcome, error) {
	res, err := capability.CollectPolicyNews(ctx, db, now)
	out := product.CollectOutcome{Rows: int(res.Saved), Detail: res}
	if err != nil {
		return out, err
	}
	out.Watermark = capability.LastPolicyArchiveSlot(now).Format("2006-01-02 15:04")
	return out, nil
}

// collectTelegraph 三源各取一次。水位只跟财联社（缓存最长、按编号可补读）；新浪、外媒按本批与已留存是否重合判漏采。
// 单源失败记缺口，三源都失败才算本次失败。
func collectTelegraph(ctx context.Context, db *sql.DB, now time.Time, watermark string) (product.CollectOutcome, error) {
	detail := map[string]capability.TelegraphCollectResult{}
	var out product.CollectOutcome
	var errs []error
	record := func(source string, res capability.TelegraphCollectResult, err error) {
		if err != nil {
			errs = append(errs, fmt.Errorf("%s：%w", source, err))
			out.Gaps = append(out.Gaps, source+" 本次未取到："+err.Error())
			return
		}
		detail[source] = res
		out.Rows += res.Fetched
		if res.Gap != "" {
			out.Gaps = append(out.Gaps, res.Gap)
		}
	}
	cls, err := capability.CollectCLSTelegraphs(ctx, db)
	record(capability.TelegraphSourceCLS, cls, err)
	if err == nil {
		out.Watermark = cls.Latest
		if watermark != "" && cls.Earliest > watermark {
			out.Gaps = append(out.Gaps, fmt.Sprintf("%s：上次留存至 %s，本次缓存最早 %s，中间的快讯可能已漏采",
				capability.TelegraphSourceCLS, watermark, cls.Earliest))
		}
	}
	sina, err := capability.CollectSinaTelegraphs(ctx, db, now)
	record(capability.TelegraphSourceSina, sina, err)
	tv, err := capability.CollectTradingViewTelegraphs(ctx, db, nil)
	record(capability.TelegraphSourceTradingView, tv, err)
	if len(detail) == 0 {
		return product.CollectOutcome{}, errors.Join(errs...)
	}
	out.Detail = detail
	return out, nil
}

func (app *cliApp) openCollector(ctx context.Context, verb string) (product.Collector, func() error, error) {
	if app.noStore {
		return product.Collector{}, nil, flagErrorf("data %s requires a writable standalone profile; remove --no-store", verb)
	}
	warning, closeStore, err := app.openStore(ctx, true)
	if err != nil {
		return product.Collector{}, nil, err
	}
	if app.session == nil || app.session.ArchiveDB == nil {
		closeStore()
		if warning == "" {
			warning = "独立归档未打开"
		}
		return product.Collector{}, nil, fmt.Errorf("data %s 需要可写的独立归档：%s", verb, warning)
	}
	return product.Collector{
		DB: app.session.ArchiveDB, Domains: collectDomains(), Now: resolve.SystemClock().Now, Owner: product.CollectOwner(),
	}, closeStore, nil
}

func collectPacket(projection, note string) capability.Packet {
	return capability.Packet{
		Layer: resolve.LayerFrozen, Provider: archiveText("SQLite"), Projection: projection, Status: contract.StatusOK,
		Params: map[string]any{}, Errors: map[string]string{}, Note: archiveText(note),
		Units: map[string]string{"rows": contract.UnitRecord, "last_rows": contract.UnitRecord, "attempts": contract.UnitCall},
	}
}

func (app *cliApp) emitCollectPacket(p capability.Packet) error {
	raw, err := p.JSON()
	if err != nil {
		return err
	}
	return emitRawPacket(app.out, app.stderr, raw, outputOpts{format: app.format, fields: app.fields, strictExit: true})
}

func newCollectCmd(app *cliApp) *cobra.Command {
	var domains []string
	var follow bool
	cmd := &cobra.Command{
		Use: "collect", Short: "Collect time-limited facts into the standalone archive (once, or --follow in the foreground)", Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if app.offline {
				return flagErrorf("data collect is incompatible with --offline")
			}
			if follow && app.format != "json" {
				return flagErrorf("data collect --follow writes one JSON record per run; --format must be json")
			}
			if len(domains) == 0 {
				domains = collectDomainNames()
			}
			collector, closeStore, err := app.openCollector(cmd.Context(), "collect")
			if err != nil {
				return err
			}
			defer closeStore()
			var selected []product.CollectDomain
			for _, name := range domains {
				d, ok := collector.Domain(name)
				if !ok {
					return flagErrorf("data collect --domain: unknown %q (want %s)", name, strings.Join(collectDomainNames(), ", "))
				}
				selected = append(selected, d)
			}
			if follow {
				enc := json.NewEncoder(app.out)
				return collector.Follow(cmd.Context(), selected, func(run product.CollectRun) error { return enc.Encode(run) })
			}
			runs, runErr := collector.RunOnce(cmd.Context(), selected)
			p := collectPacket("data_collect", "按域各采一次并写入独立归档；已取消或正被其他进程采集的域跳过。持续采集用 --follow，任务状态用 data jobs。")
			p.Layer = resolve.LayerLive
			p.Params["domains"] = domains
			var gaps []string
			succeeded := 0
			for _, run := range runs {
				switch {
				case run.Skipped != "":
					gaps = append(gaps, run.Domain+"："+run.Skipped)
				case run.Error != "":
					p.Errors[run.Domain] = run.Error
				default:
					succeeded++
					for _, gap := range run.Outcome.Gaps {
						gaps = append(gaps, run.Domain+"："+gap)
					}
				}
			}
			if gaps == nil {
				gaps = []string{}
			}
			switch {
			case succeeded == 0:
				// unavailable 不带 data：跳过原因与失败一并放进 errors。
				p.Status = contract.StatusUnavailable
				for _, run := range runs {
					if run.Skipped != "" {
						p.Errors[run.Domain] = run.Skipped
					}
				}
			case succeeded < len(runs) || len(gaps) > 0:
				p.Status = contract.StatusPartial
			}
			if succeeded > 0 {
				p.Data = &capability.Result{CurrentState: map[string]any{"runs": runs}, Gaps: gaps}
			}
			if err := app.emitCollectPacket(p); err != nil {
				return err
			}
			return runErr
		},
	}
	csvListFlag(cmd.Flags(), &domains, "domain", "collect only these domains: "+strings.Join(collectDomainNames(), ", "))
	cmd.Flags().BoolVar(&follow, "follow", false, "keep collecting in the foreground until interrupted (one JSON record per run)")
	return cmd
}

func newJobsCmd(app *cliApp) *cobra.Command {
	cmd := &cobra.Command{
		Use: "jobs", Short: "Show collection jobs; cancel or resume a domain", Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			collector, closeStore, err := app.openCollector(cmd.Context(), "jobs")
			if err != nil {
				return err
			}
			defer closeStore()
			jobs, err := collector.Jobs(cmd.Context())
			if err != nil {
				return err
			}
			return app.emitJobs(jobs, nil)
		},
	}
	for _, action := range []struct{ use, short string }{
		{"cancel", "Stop collecting a domain until it is resumed"},
		{"resume", "Clear a cancellation and collect the domain at the next run"},
	} {
		cmd.AddCommand(&cobra.Command{
			Use: action.use + " DOMAIN", Short: action.short,
			Args: func(cmd *cobra.Command, args []string) error {
				if len(args) != 1 || !slices.Contains(collectDomainNames(), args[0]) {
					return flagErrorf("data jobs %s requires one domain: %s", action.use, strings.Join(collectDomainNames(), ", "))
				}
				return nil
			},
			RunE: func(cmd *cobra.Command, args []string) error {
				collector, closeStore, err := app.openCollector(cmd.Context(), "jobs "+action.use)
				if err != nil {
					return err
				}
				defer closeStore()
				change := collector.Resume
				if action.use == "cancel" {
					change = collector.Cancel
				}
				job, err := change(cmd.Context(), args[0])
				if err != nil {
					return err
				}
				return app.emitJobs([]product.Job{job}, map[string]any{"action": action.use, "domain": args[0]})
			},
		})
	}
	return cmd
}

func (app *cliApp) emitJobs(jobs []product.Job, params map[string]any) error {
	p := collectPacket("data_jobs", "每个采集域一行：状态、覆盖水位、最近一次结果与漏采、连续失败次数和下一次应采时点。租约过期的运行记为失败，下次采集续上。")
	if params != nil {
		p.Params = params
	}
	var gaps []string
	for _, job := range jobs {
		for _, gap := range job.Gaps {
			gaps = append(gaps, job.Domain+"："+gap)
		}
		if job.State == product.JobFailed {
			gaps = append(gaps, job.Domain+"："+job.LastError)
		}
	}
	sort.Strings(gaps)
	if gaps == nil {
		gaps = []string{}
	} else {
		p.Status = contract.StatusPartial
	}
	p.Data = &capability.Result{CurrentState: map[string]any{"jobs": jobs}, Gaps: gaps}
	return app.emitCollectPacket(p)
}

func newExportCmd(app *cliApp) *cobra.Command {
	var to, start, end string
	cmd := &cobra.Command{
		Use: "export", Short: "Export the standalone archive (optionally a date range) to a portable directory", Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if strings.TrimSpace(to) == "" {
				return flagErrorf("data export requires --to")
			}
			for _, d := range []string{start, end} {
				if d != "" {
					if _, err := time.Parse(time.DateOnly, d); err != nil {
						return flagErrorf("data export dates must be YYYY-MM-DD: %q", d)
					}
				}
			}
			if start != "" && end != "" && start > end {
				return flagErrorf("data export --start must not be after --end")
			}
			collector, closeStore, err := app.openCollector(cmd.Context(), "export")
			if err != nil {
				return err
			}
			defer closeStore()
			manifest, err := product.ExportArchive(cmd.Context(), collector.DB, app.session.BoardsPath, to, start, end,
				buildVersion, collector.Now().In(market.TradingLocation).Format(time.RFC3339))
			p := collectPacket("data_export", "导出独立归档的五张表（按上海日期过滤）与动态板块文件，不含本机采集任务记录。恢复见 restore。")
			p.Params = map[string]any{"start_date": start, "end_date": end}
			p.Units = map[string]string{"rows_seen": contract.UnitRecord, "rows_written": contract.UnitRecord, "rows_skipped": contract.UnitRecord}
			if err != nil {
				p.Status = contract.StatusUnavailable
				p.Errors["export"] = err.Error()
			} else {
				p.Data = &capability.Result{CurrentState: manifest, Gaps: []string{}}
			}
			return app.emitCollectPacket(p)
		},
	}
	cmd.Flags().StringVar(&to, "to", "", "target directory (must not already hold an export)")
	cmd.Flags().StringVar(&start, "start", "", "first Shanghai date to include (YYYY-MM-DD)")
	cmd.Flags().StringVar(&end, "end", "", "last Shanghai date to include (YYYY-MM-DD)")
	return cmd
}

func newCompareCmd(app *cliApp) *cobra.Command {
	var source string
	var days int
	cmd := &cobra.Command{
		Use: "compare", Short: "Compare per-day archive coverage of an explicit legacy stock.db with the standalone archive", Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if strings.TrimSpace(source) == "" {
				return flagErrorf("data compare requires --from-stock-db")
			}
			if days < 1 || days > 366 {
				return flagErrorf("data compare --days must be between 1 and 366")
			}
			dir, err := product.CheckedDataDir(app.dataDir)
			if err != nil {
				return err
			}
			tables, err := product.CompareArchive(cmd.Context(), dir, source, days)
			p := collectPacket("data_compare", "移交唯一写者前按表对照旧库与独立归档：两边首末日期、最近若干个有数据日期的逐日行数，以及只有一边有数据的日期。两边都只读。")
			p.Params = map[string]any{"days": days}
			p.Units = map[string]string{"legacy_rows": contract.UnitRecord, "archive_rows": contract.UnitRecord}
			if err != nil {
				p.Status = contract.StatusUnavailable
				p.Errors["compare"] = err.Error()
				return app.emitCollectPacket(p)
			}
			var gaps []string
			for _, name := range slices.Sorted(maps.Keys(tables)) {
				t := tables[name]
				if t.Gap != "" {
					gaps = append(gaps, name+"："+t.Gap)
				}
				if len(t.LegacyOnly) > 0 {
					gaps = append(gaps, fmt.Sprintf("%s：%d 天只有旧库有数据，最近 %s", name, len(t.LegacyOnly), t.LegacyOnly[0]))
				}
				for _, source := range slices.Sorted(maps.Keys(t.BySource)) {
					if only := t.BySource[source].LegacyOnly; len(only) > 0 {
						gaps = append(gaps, fmt.Sprintf("%s[%s]：%d 天只有旧库有数据，最近 %s", name, source, len(only), only[0]))
					}
				}
			}
			if gaps == nil {
				gaps = []string{}
			} else {
				p.Status = contract.StatusPartial
			}
			p.Data = &capability.Result{CurrentState: tables, Gaps: gaps}
			return app.emitCollectPacket(p)
		},
	}
	cmd.Flags().StringVar(&source, "from-stock-db", "", "explicit legacy SQLite database (read only)")
	cmd.Flags().IntVar(&days, "days", 10, "most recent dates with data to compare")
	return cmd
}

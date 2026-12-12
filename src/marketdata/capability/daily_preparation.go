package capability

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/screener"
)

type dailyPreparationKey struct{}
type dailyPreparationOutput struct {
	args   []string
	stderr io.Writer
}

// WithDailyPreparationOutput supplies the exact CLI command and diagnostic stream.
func WithDailyPreparationOutput(ctx context.Context, args []string, stderr io.Writer) context.Context {
	return context.WithValue(ctx, dailyPreparationKey{}, dailyPreparationOutput{args: args, stderr: stderr})
}

// WithoutDailyPreparation preserves archive-only reads when the caller disables the product store.
func WithoutDailyPreparation(ctx context.Context) context.Context {
	return context.WithValue(ctx, dailyPreparationKey{}, false)
}

func prepareDailyOnline(ctx context.Context) bool {
	_, automatic := ctx.Value(dailyPreparationKey{}).(dailyPreparationOutput)
	return !resolve.Offline(ctx) && (automatic || resolve.Preparing(ctx))
}

func latestSettledTDXDay(clock resolve.Clock) string {
	day := clock.SessionDay(market.TDXDailyFinalizeAfter)
	if day == "" {
		day = clock.Today()
	}
	if state, known := clock.SettlementOf(day, market.TDXDailyFinalizeAfter); known && state == resolve.Settled {
		return day
	}
	prev, _ := clock.PrevTradingDay(day)
	return prev
}

func prepareScanDay(clock resolve.Clock, day string) bool {
	if day == "" {
		return true
	}
	state, known := clock.SettlementOf(day, market.TDXDailyFinalizeAfter)
	return !known || state == resolve.Settled
}

func prepareDailyWindow(ctx context.Context, p *Packet, clock resolve.Clock,
	end string, count int, required []string, command []string,
) (context.Context, bool) {
	if !prepareDailyOnline(ctx) {
		return ctx, true
	}
	clock = clock.ForContext(ctx)
	if end == "" {
		end = latestSettledTDXDay(clock)
	}
	if !validDay(end) || end > clock.Today() {
		return ctx, true
	}
	dates, _ := clock.TradingDaysBack(end, max(1, count))
	trading, known := clock.IsTradingDay(end)
	if len(dates) == 0 && (!known || trading) {
		dates = append(dates, end)
	}
	dates = append(dates, required...)
	slices.SortFunc(dates, func(a, b string) int { return strings.Compare(b, a) })
	dates = slices.Compact(dates)
	out, _ := ctx.Value(dailyPreparationKey{}).(dailyPreparationOutput)
	ctx, prepared := sources.PrepareTDXDates(ctx, clock, dates, func(day string, position, total int) {
		if out.stderr != nil {
			fmt.Fprintf(out.stderr, "准备通达信盘后包 %s (%d/%d)\n", day, position, total)
		}
	})
	if len(prepared.Missing) == 0 {
		return ctx, true
	}
	if len(out.args) > 0 {
		command = out.args
	}
	resume := dailyPreparationCommand(command)
	if len(out.args) > 0 {
		note := "补齐盘后包后继续查询：" + resume
		if p.Note != nil && *p.Note != "" {
			note = *p.Note + "\n" + note
		}
		p.Note = text(note)
	}
	p.Status = contract.StatusPartial
	p.Issues = append(p.Issues, contract.Issue{
		Code: "tdx_preparation_incomplete", Severity: contract.SeverityWarn,
		Detail: fmt.Sprintf("通达信盘后日线已就绪 %d 天，待补 %d 天", len(prepared.Completed), len(prepared.Missing)),
	})
	p.Data = &Result{Process: map[string]any{"preparation": map[string]any{
		"completed_dates":  prepared.Completed,
		"missing_dates":    prepared.Missing,
		"budget_exhausted": prepared.TimedOut,
		"resume_command":   resume,
	}}, Gaps: []string{"缺通达信盘后包：" + strings.Join(prepared.Missing, "、")}}
	return ctx, false
}

func dailyPreparationCommand(args []string) string {
	const bare = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_-.=+,/:"
	apostrophe := `'\''`
	if runtime.GOOS == "windows" {
		apostrophe = "''" // PowerShell single-quoted string escape.
	}
	var command strings.Builder
	command.WriteString("guanlan-data data prepare --")
	for _, arg := range args {
		command.WriteByte(' ')
		if arg == "" || strings.Trim(arg, bare) != "" {
			command.WriteByte('\'')
			command.WriteString(strings.ReplaceAll(arg, "'", apostrophe))
			command.WriteByte('\'')
		} else {
			command.WriteString(arg)
		}
	}
	return command.String()
}

func countTradingWindow(clock resolve.Clock, start, end string, warmup int) int {
	first, err1 := clock.ParseDay(start)
	last, err2 := clock.ParseDay(end)
	if err1 != nil || err2 != nil || first.After(last) {
		return 0
	}
	possible := int(last.Sub(first)/(24*time.Hour)) + 2
	dates, _ := clock.TradingDaysBack(end, possible)
	n := 0
	for _, day := range dates {
		if day >= start {
			n++
		}
	}
	return n + warmup
}

func normalizedScreenSpecArg(spec screener.ScreenSpec) string {
	data, _ := json.Marshal(spec)
	return string(data)
}

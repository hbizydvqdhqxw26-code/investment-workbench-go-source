package capability

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

type HistoricalBarsInput struct {
	Code       string `json:"code" jsonschema:"One A-share code, for example sh600519"`
	Period     string `json:"period" jsonschema:"1d, 5m, minute, or 1m; minute and 1m query one Shanghai date"`
	StartDate  string `json:"start_date" jsonschema:"First Shanghai date YYYY-MM-DD, inclusive"`
	EndDate    string `json:"end_date" jsonschema:"Last Shanghai date YYYY-MM-DD, inclusive"`
	Time       string `json:"time,omitempty" jsonschema:"Shanghai cutoff on end_date, HH:MM or HH:MM:SS, default 15:00"`
	Before     string `json:"before,omitempty" jsonschema:"Exclusive Shanghai date for an earlier page; pass params.next_before from the previous result"`
	PageDays   int    `json:"page_days,omitempty" jsonschema:"Calendar days per page, 1 to 550; omit to query the entire requested range"`
	OnlineFill bool   `json:"online_fill,omitempty" jsonschema:"Opt in to bounded Tencent unadjusted daily gap fill for Shanghai and Shenzhen only; default reads only frozen TickFlow"`
}

func HistoricalBars(ctx context.Context, in HistoricalBarsInput) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	params := map[string]any{"code": in.Code, "period": in.Period, "start_date": in.StartDate, "end_date": in.EndDate, "time": in.Time}
	window := &queryWindow{Requested: queryDates{in.StartDate, in.EndDate}}
	params["window"] = window
	unavailable := func(key, note string) ([]byte, error) {
		packet := Packet{Layer: "frozen", Provider: text("tickflow"), Projection: "historical_bars", Params: params,
			Status: "unavailable", Errors: map[string]string{key: note}, Note: text(note)}
		return packet.JSON()
	}
	code, ok := contract.NormalizeCode(in.Code)
	if !ok {
		return unavailable("code", "需要有效证券代码，例如 sh600519")
	}
	nativeIntraday := in.Period == "minute" || in.Period == "1m"
	if in.Period != "1d" && in.Period != "5m" && !nativeIntraday {
		return unavailable("period", "period 须为 1d、5m、minute 或 1m")
	}
	start, startErr := time.Parse(contract.AsOfDateLayout, in.StartDate)
	end, endErr := time.Parse(contract.AsOfDateLayout, in.EndDate)
	if startErr != nil || endErr != nil || start.After(end) {
		return unavailable("dates", "需提供有效的 start_date 和 end_date (YYYY-MM-DD)，且起始日期不得晚于结束日期")
	}
	requestedStart, requestedEnd := start, end
	if in.Before != "" {
		before, err := time.Parse(time.DateOnly, in.Before)
		if err != nil || !before.After(start) {
			return unavailable("before", "before 须为晚于 start_date 的排他日期 YYYY-MM-DD")
		}
		if !end.Before(before) {
			end = before.AddDate(0, 0, -1)
		}
	}
	if in.PageDays < 0 || in.PageDays > market.TencentDailyMaxDays {
		return unavailable("page_days", "page_days 须在 1 至 550，省略则按整个请求区间")
	}
	if in.PageDays > 0 {
		if first := end.AddDate(0, 0, 1-in.PageDays); first.After(start) {
			start = first
		}
	}
	if in.Time == "" || !end.Equal(requestedEnd) {
		// 默认截到下午收盘：时刻取交易日历的唯一定义，不在这里另写钟点
		in.Time = fmt.Sprintf("%02d:%02d", market.MinuteAfternoonClose/60, market.MinuteAfternoonClose%60)
	}
	clock, ok := snapshotClock(in.Time)
	if !ok {
		return unavailable("time", "time 须为上海时间 HH:MM 或 HH:MM:SS")
	}
	in.Code, in.Time = code, clock
	in.StartDate, in.EndDate = start.Format(time.DateOnly), end.Format(time.DateOnly)
	window.Page = &queryDates{in.StartDate, in.EndDate}
	params["code"], params["time"], params["start_date"], params["end_date"] = code, clock, in.StartDate, in.EndDate
	if nativeIntraday {
		_, kind, valid := contract.ClassifyCode(code)
		if !valid || (kind != contract.KindStock && kind != contract.KindIndex && !(in.Period == "1m" && kind == contract.KindETF)) {
			return unavailable("code", "minute 支持沪深京 A 股和指数；1m 还支持场内基金")
		}
		if in.StartDate != in.EndDate || in.Before != "" || in.PageDays != 0 {
			return unavailable("dates", "minute 和 1m 按单个上海日期查询，请令 start_date 与 end_date 相同")
		}
		if in.OnlineFill {
			return unavailable("online_fill", "online_fill 仅用于沪深 1d 冻结归档补缺")
		}
		return historicalIntraday(ctx, in, params, window)
	}
	if in.Before != "" || in.PageDays > 0 {
		params["requested_start_date"], params["requested_end_date"] = requestedStart.Format(time.DateOnly), requestedEnd.Format(time.DateOnly)
		params["before"], params["page_days"], params["next_before"] = in.Before, in.PageDays, nil
		if start.After(requestedStart) {
			params["next_before"] = in.StartDate
			window.ContinueWith = map[string]any{"before": in.StartDate, "page_days": in.PageDays}
		}
	}
	if in.OnlineFill {
		params["online_fill"] = true
	}
	raw, err := readLocalHistoricalBars(ctx, in, unavailable)
	if err != nil {
		return raw, err
	}
	var packet Packet
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&packet); err != nil {
		return nil, err
	}
	if dates, ok := packet.Params["missing_dates"].([]any); ok {
		window.MissingDates = []string{}
		for _, value := range dates {
			if date, ok := value.(string); ok {
				window.MissingDates = append(window.MissingDates, date)
			}
		}
	}
	packet.Params = params
	if in.OnlineFill && !resolve.Offline(ctx) {
		if err := fillHistoricalBarsOnline(ctx, &packet, in, start, end, market.TencentDailyRaw); err != nil {
			return nil, err
		}
	}
	if packet.Data != nil {
		switch state := packet.Data.CurrentState.(type) {
		case map[string]any:
			rows, _ := state["rows"].([]any)
			window.Rows = len(rows)
			for _, value := range rows {
				row, _ := value.(map[string]any)
				date, _ := row["date"].(string)
				window.observe(date)
			}
		case historicalDailyState:
			window.Rows = len(state.Rows)
			for _, row := range state.Rows {
				date, _ := row["date"].(string)
				window.observe(date)
				if row["provider"] == "tencent" {
					window.MissingDates = slices.DeleteFunc(window.MissingDates, func(day string) bool { return day == date })
				}
			}
		}
	}
	window.Complete = (packet.Status == "ok" || packet.Status == "empty") && window.coversRequest()
	return packet.JSON()
}

func readLocalHistoricalBars(ctx context.Context, in HistoricalBarsInput, unavailable func(string, string) ([]byte, error)) ([]byte, error) {
	link, err := readHistoricalLink()
	if err != nil {
		return unavailable("configuration", err.Error())
	}
	root := link.barsRoot(in.Period)
	if !snapshotFileExists(link.BarsReader) || root == "" {
		return unavailable("configuration", "请在 snapshot-link.json 登记 bars_reader 和对应周期原料根")
	}
	query, err := json.Marshal(HistoricalBarsInput{
		Code: in.Code, Period: in.Period, StartDate: in.StartDate, EndDate: in.EndDate, Time: in.Time,
	})
	if err != nil {
		return nil, err
	}
	raw, err := link.runBarsReader(ctx, root, "--query", string(query))
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return unavailable("reader", err.Error())
	}
	if err := contract.ValidatePacket(raw); err != nil {
		return unavailable("reader", err.Error())
	}
	return raw, nil
}

func (link snapshotLink) barsRoot(period string) string {
	if period == "5m" {
		return link.BarsMinutesRoot
	}
	return link.BarsDailyRoot
}

func (link snapshotLink) runBarsReader(ctx context.Context, root string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, historicalReaderTimeout)
	defer cancel()
	command := []string{"-B", "-X", "utf8", link.BarsReader, "--root", root}
	if link.BarsUpdatesRoot != "" {
		command = append(command, "--updates-root", link.BarsUpdatesRoot)
	}
	if link.BarsDatasetIndex != "" || link.BarsDatasetRoot != "" {
		command = append(command, "--dataset-index", link.BarsDatasetIndex, "--dataset-root", link.BarsDatasetRoot)
	}
	cmd := exec.CommandContext(ctx, link.Python, append(command, args...)...)
	cmd.Dir = link.Cwd
	cmd.WaitDelay = time.Second
	hideSnapshotConsole(cmd)
	raw, err := cmd.Output()
	if ctx.Err() != nil {
		return nil, fmt.Errorf("historical bars reader: %w", ctx.Err())
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		if detail := strings.TrimSpace(string(exit.Stderr)); detail != "" {
			return nil, errors.New(detail)
		}
	}
	return bytes.TrimRight(raw, "\r\n"), err
}

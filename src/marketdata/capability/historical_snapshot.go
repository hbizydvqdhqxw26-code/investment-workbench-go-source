package capability

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
)

// Shared 30-second budget for local historical reader processes.
const historicalReaderTimeout = time.Minute / 2

type HistoricalSnapshotInput struct {
	Window         int      `json:"window,omitempty" jsonschema:"series only: maximum earlier registered snapshots, 1 to 250 (default 250)"`
	ComparisonMode string   `json:"comparison_mode,omitempty" jsonschema:"For compare or compare_members: adjacent (default) or snapshot_pair to compare endpoint states"`
	Action         string   `json:"action,omitempty" jsonschema:"coverage (default), summary, members, securities, compare, compare_members, or series"`
	Date           string   `json:"date,omitempty" jsonschema:"Exact earlier or single snapshot date YYYY-MM-DD from coverage"`
	Time           string   `json:"time,omitempty" jsonschema:"Exact Asia/Shanghai time HH:MM or HH:MM:SS; required when that date has multiple configured times"`
	ToDate         string   `json:"to_date,omitempty" jsonschema:"Later snapshot date YYYY-MM-DD for compare or compare_members at the same time"`
	Group          string   `json:"group,omitempty" jsonschema:"members: all, up, down, flat, unknown; compare_members: entered, exited, common, pct_both, pct_earlier_only, pct_later_only, pct_neither, amount_both, amount_earlier_only, amount_later_only, amount_neither"`
	Limit          int      `json:"limit,omitempty" jsonschema:"Rows per members or compare_members page: 1 to 200, default 25"`
	Cursor         string   `json:"cursor,omitempty" jsonschema:"Repeat the preceding members or compare_members query with its next_cursor"`
	Codes          []string `json:"codes,omitempty" jsonschema:"For securities: 1 to 10 codes with sh/sz/bj market prefixes, in request order"`
	Transition     []string `json:"transition,omitempty" jsonschema:"For compare_members instead of group: two states (earlier and later), each up, down, flat or unknown"`
}

type snapshotLink struct {
	Python           string           `json:"python"`
	Script           string           `json:"script"`
	Cwd              string           `json:"cwd"`
	BarsReader       string           `json:"bars_reader"`
	BarsDatasetIndex string           `json:"bars_dataset_index"`
	BarsDatasetRoot  string           `json:"bars_dataset_root"`
	BarsUpdatesRoot  string           `json:"bars_updates_root"`
	BarsDailyRoot    string           `json:"bars_daily_root"`
	BarsMinutesRoot  string           `json:"bars_minutes_root"`
	Snapshots        []frozenSnapshot `json:"snapshots"`
}

type frozenSnapshot struct {
	Date  string `json:"date"`
	Time  string `json:"time"`
	Facts string `json:"facts"`
}

// HistoricalSnapshot reads only configured frozen facts via the existing snapshot CLI.
// The reader's C06 JSON is validated without decoding and re-encoding its contents.
func HistoricalSnapshot(ctx context.Context, in HistoricalSnapshotInput) ([]byte, error) {
	in.Action = strings.ReplaceAll(strings.TrimSpace(in.Action), "-", "_")
	if in.Action == "" {
		in.Action = "coverage"
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	switch in.Action {
	case "coverage", "summary", "members", "securities", "compare", "compare_members", "series":
	default:
		return snapshotUnavailable(in, "request", "未知历史快照操作。先用 coverage 查看可用视图。")
	}
	isComparison := in.Action == "compare" || in.Action == "compare_members"
	if isComparison && in.ComparisonMode == "" {
		in.ComparisonMode = "adjacent"
	}
	if in.ComparisonMode != "" && (!isComparison || (in.ComparisonMode != "adjacent" && in.ComparisonMode != "snapshot_pair")) {
		return snapshotUnavailable(in, "request", "comparison_mode 仅适用于比较，须为 adjacent 或 snapshot_pair")
	}
	if in.Window != 0 && (in.Action != "series" || in.Window < 0 || in.Window > market.PositionWindow) {
		return snapshotUnavailable(in, "request", "window 仅适用于 series，范围 1 至 250")
	}
	if in.Action == "series" && in.Window == 0 {
		in.Window = market.PositionWindow
	}

	link, err := readSnapshotLink()
	if err != nil {
		return snapshotUnavailable(in, "configuration", err.Error())
	}
	if in.Action == "coverage" {
		return link.coverage(in)
	}
	args, err := link.arguments(in)
	if err != nil {
		return snapshotUnavailable(in, "request", err.Error())
	}
	ctx, cancel := context.WithTimeout(ctx, historicalReaderTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, link.Python, args...)
	cmd.Dir = link.Cwd
	cmd.WaitDelay = time.Second
	if in.Action == "series" {
		base, err := link.lookup(in.Date, in.Time)
		if err != nil {
			return snapshotUnavailable(in, "request", err.Error())
		}
		input, err := json.Marshal(link.seriesRegistry(base, in.Window))
		if err != nil {
			return nil, err
		}
		cmd.Stdin = bytes.NewReader(input)
	}
	hideSnapshotConsole(cmd)
	raw, runErr := cmd.Output()
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("historical snapshot reader: %w", err)
	}
	raw = bytes.TrimRight(raw, "\r\n")
	packetErr := contract.ValidatePacket(raw)
	if runErr == nil && packetErr == nil {
		if in.Action == "series" {
			return addSnapshotPositions(raw)
		}
		return raw, nil
	}
	var exit *exec.ExitError
	if errors.As(runErr, &exit) {
		var status struct{ Status string }
		if exit.ExitCode() == 2 && packetErr == nil && json.Unmarshal(raw, &status) == nil && status.Status == "unavailable" {
			return raw, nil
		}
		if diagnostic := strings.TrimSpace(string(exit.Stderr)); diagnostic != "" {
			return snapshotUnavailable(in, "reader", diagnostic)
		}
	}
	if runErr != nil {
		return snapshotUnavailable(in, "reader", runErr.Error())
	}
	return snapshotUnavailable(in, "reader", packetErr.Error())
}

func readSnapshotLink() (snapshotLink, error) {
	link, err := readHistoricalLink()
	if err != nil {
		return snapshotLink{}, err
	}
	if !snapshotFileExists(link.Script) {
		return snapshotLink{}, errors.New("历史快照配置的读取脚本文件不可用")
	}

	seen := make(map[string]bool)
	for i := range link.Snapshots {
		entry := &link.Snapshots[i]
		clock, ok := snapshotClock(entry.Time)
		if _, err := time.Parse(contract.AsOfDateLayout, entry.Date); err != nil || !ok {
			return snapshotLink{}, fmt.Errorf("历史快照配置第 %d 项日期或时刻无效", i+1)
		}
		key := entry.Date + " " + clock
		if seen[key] {
			return snapshotLink{}, fmt.Errorf("历史快照配置重复登记 %s", key)
		}
		seen[key] = true
		entry.Time = clock
	}
	return link, nil
}

// snapshotConfigPath 只认显式配置（WB_SNAPSHOT_CONFIG）或可执行文件同目录的 snapshot-link.json；不读观澜发布的路径。
func snapshotConfigPath() string {
	path := strings.TrimSpace(os.Getenv("WB_SNAPSHOT_CONFIG"))
	if path != "" {
		return path
	}
	if base := executableDir(); base != "" {
		path = filepath.Join(base, "snapshot-link.json")
		if snapshotFileExists(path) {
			return path
		}
	}
	return ""
}

func executableDir() string {
	exe, err := os.Executable()
	if err != nil || exe == "" {
		return ""
	}
	return filepath.Dir(exe)
}

func readHistoricalLink() (snapshotLink, error) {
	path := snapshotConfigPath()
	if path == "" {
		base := executableDir()
		if base == "" {
			return snapshotLink{}, errors.New("无法定位历史快照配置。请设置 WB_SNAPSHOT_CONFIG")
		}
		path = filepath.Join(base, "snapshot-link.json")
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return snapshotLink{}, errors.New("历史快照配置路径无效")
	}
	raw, err := os.ReadFile(absolute)
	if err != nil {
		return snapshotLink{}, fmt.Errorf("历史快照配置不可读。请检查 WB_SNAPSHOT_CONFIG 或可执行文件同目录的 snapshot-link.json: %w", err)
	}
	var link snapshotLink
	if err := json.Unmarshal(raw, &link); err != nil {
		return snapshotLink{}, errors.New("历史快照配置不是有效的 snapshot-link.json")
	}
	base := filepath.Dir(absolute)
	for i := range link.Snapshots {
		link.Snapshots[i].Facts = snapshotPath(base, link.Snapshots[i].Facts)
	}

	link.Python = snapshotPath(base, link.Python)
	link.Script = snapshotPath(base, link.Script)
	link.Cwd = snapshotPath(base, link.Cwd)
	link.BarsReader = snapshotPath(base, link.BarsReader)
	link.BarsUpdatesRoot = snapshotPath(base, link.BarsUpdatesRoot)
	link.BarsDatasetIndex = snapshotPath(base, link.BarsDatasetIndex)
	link.BarsDatasetRoot = snapshotPath(base, link.BarsDatasetRoot)
	link.BarsDailyRoot = snapshotPath(base, link.BarsDailyRoot)
	link.BarsMinutesRoot = snapshotPath(base, link.BarsMinutesRoot)
	if link.Cwd == "" {
		script := link.Script
		if script == "" {
			script = link.BarsReader
		}
		link.Cwd = filepath.Dir(script)
	}
	if !snapshotFileExists(link.Python) {
		return snapshotLink{}, errors.New("历史快照配置的 Python 不可用")
	}
	if info, err := os.Stat(link.Cwd); err != nil || !info.IsDir() {
		return snapshotLink{}, errors.New("历史快照配置的工作目录不可用")
	}
	return link, nil
}

func snapshotPath(base, path string) string {
	path = strings.TrimSpace(path)
	if path == "" || filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(base, path)
}

func snapshotFileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func snapshotClock(clock string) (string, bool) {
	for _, layout := range []string{"15:04:05", "15:04"} {
		if parsed, err := time.Parse(layout, clock); err == nil && parsed.Format(layout) == clock {
			return parsed.Format("15:04:05"), true
		}
	}
	return "", false
}

func (link snapshotLink) coverage(in HistoricalSnapshotInput) ([]byte, error) {
	type entry struct {
		Date   string `json:"date"`
		Time   string `json:"time"`
		Status string `json:"status"`
	}
	entries := make([]entry, 0, len(link.Snapshots))
	missing := false
	for _, snapshot := range link.Snapshots {
		status := "file_present"
		if !snapshotFileExists(snapshot.Facts) {
			status = "unavailable"
			missing = true
		}
		entries = append(entries, entry{Date: snapshot.Date, Time: snapshot.Time, Status: status})
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Date == entries[j].Date {
			return entries[i].Time < entries[j].Time
		}
		return entries[i].Date < entries[j].Date
	})
	packet := snapshotPacket(in)
	packet.Status = "ok"
	if len(entries) == 0 {
		packet.Status = "empty"
	} else if missing {
		packet.Status = "partial"
		packet.Errors["facts"] = "部分登记的冻结事实文件不可用"
	}
	packet.Note = text("只列本机配置登记的快照。file_present 表示冻结文件存在，样本覆盖、还原模式与输入版本须读实际快照。")
	packet.Units = map[string]string{"max_page_size": contract.UnitItem, "max_securities": contract.UnitItem}
	packet.Data = &Result{CurrentState: map[string]any{
		"timezone": "Asia/Shanghai", "snapshots": entries,
		"actions":       []string{"summary", "members", "securities", "compare", "compare_members", "series"},
		"max_page_size": 200, "max_securities": 10,
		"comparison": "须为相同时刻，日期相邻及原料可比性由冻结快照读取程序核验。",
	}, Gaps: []string{}}
	return packet.JSON()
}

func (link snapshotLink) lookup(date, clock string) (frozenSnapshot, error) {
	if _, err := time.Parse(contract.AsOfDateLayout, date); err != nil {
		return frozenSnapshot{}, errors.New("历史快照日期须为 YYYY-MM-DD")
	}
	if clock != "" {
		normalized, ok := snapshotClock(clock)
		if !ok {
			return frozenSnapshot{}, errors.New("历史快照时刻须为上海时间 HH:MM 或 HH:MM:SS")
		}
		clock = normalized
	}
	var found frozenSnapshot
	for _, entry := range link.Snapshots {
		if entry.Date != date || (clock != "" && entry.Time != clock) {
			continue
		}
		if found.Date != "" {
			return frozenSnapshot{}, fmt.Errorf("%s 登记了多个时刻，请用 coverage 核对并指定时刻", date)
		}
		found = entry
	}
	if found.Date == "" {
		return frozenSnapshot{}, fmt.Errorf("%s %s 未登记冻结快照，请用 coverage 核对", date, clock)
	}
	if !snapshotFileExists(found.Facts) {
		return frozenSnapshot{}, fmt.Errorf("%s %s 的冻结事实文件不可用", found.Date, found.Time)
	}
	return found, nil
}

func (link snapshotLink) arguments(in HistoricalSnapshotInput) ([]string, error) {
	base, err := link.lookup(in.Date, in.Time)
	if err != nil {
		return nil, err
	}
	action := strings.ReplaceAll(in.Action, "_", "-")
	args := []string{"-B", "-X", "utf8", link.Script, base.Date, "--time", base.Time, "--facts", base.Facts, action}
	if in.Action == "compare" || in.Action == "compare_members" {
		later, err := link.lookup(in.ToDate, base.Time)
		if err != nil {
			return nil, err
		}
		args = append(args, "--to-date", later.Date, "--to-facts", later.Facts)
		if in.ComparisonMode != "" {
			args = append(args, "--comparison-mode", in.ComparisonMode)
		}
	}
	if in.Action == "securities" {
		if len(in.Codes) == 0 || len(in.Codes) > 10 {
			return nil, errors.New("securities 需要 1 到 10 个带市场前缀的证券代码")
		}
		return append(append(args, "--"), in.Codes...), nil
	}
	if in.Action == "members" || in.Action == "compare_members" {
		if in.Limit < 0 || in.Limit > 200 {
			return nil, errors.New("分页 limit 须为 1 到 200")
		}
		if len(in.Transition) != 0 {
			if in.Action != "compare_members" || len(in.Transition) != 2 || in.Group != "" {
				return nil, errors.New("transition 只适用于 compare_members，须有两个状态且不能同时指定 group")
			}
			for _, state := range in.Transition {
				switch state {
				case "up", "down", "flat", "unknown":
				default:
					return nil, errors.New("transition 状态须为 up、down、flat 或 unknown")
				}
			}
			args = append(args, "--transition", in.Transition[0], in.Transition[1])
		}
		if in.Group != "" {
			args = append(args, "--group="+in.Group)
		}
		if in.Limit != 0 {
			args = append(args, "--limit", strconv.Itoa(in.Limit))
		}
		if in.Cursor != "" {
			args = append(args, "--cursor="+in.Cursor)
		}
	}
	return args, nil
}

func snapshotPacket(in HistoricalSnapshotInput) Packet {
	params := map[string]any{"action": in.Action}
	if in.Window != 0 {
		params["window"] = in.Window
	}
	if in.ComparisonMode != "" {
		params["comparison_mode"] = in.ComparisonMode
	}
	if in.Date != "" {
		params["date"] = in.Date
	}
	if in.Time != "" {
		params["time"] = in.Time
	}
	if in.ToDate != "" {
		params["to_date"] = in.ToDate
	}
	return Packet{Layer: "frozen", Provider: text("历史快照登记"), Projection: "market_snapshot." + in.Action,
		Params: params, Errors: map[string]string{}}
}

func snapshotUnavailable(in HistoricalSnapshotInput, kind, message string) ([]byte, error) {
	packet := snapshotPacket(in)
	packet.Status = "unavailable"
	packet.Errors[kind] = message
	packet.Note = text(message)
	return packet.JSON()
}

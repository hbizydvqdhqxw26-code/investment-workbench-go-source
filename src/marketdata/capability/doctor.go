package capability

import (
	"context"
	"os"
	"path/filepath"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/breadth"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/index"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/pools"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/internal/product"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market/egress"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

type DoctorInput struct {
	Version, Commit, Protocol string
	ConfigDir, DataDir        string
	Session                   *product.Session
	DataDirErr, StoreErr      error
	ShowPaths, Probe          bool
}

// Doctor inspects the active profile without opening or writing a store. MCP runs the redacted, local-only view.
func Doctor(ctx context.Context, in DoctorInput) Packet {
	domains, egressErr := egress.ProxyState()
	keySources := map[string]any{}
	for _, provider := range []string{market.ProviderKeyFuyao, market.ProviderKeyTickFlow} {
		_, source := market.ProviderAPIKeyWithSource(provider)
		keySources[provider] = map[string]any{"configured": source != "none", "source": source}
	}
	var keysErr error
	if in.ConfigDir != "" {
		keysErr = market.ProviderKeysConfigError(filepath.Join(in.ConfigDir, "market-api-keys.json"))
	}
	config := map[string]any{
		"market-egress.json":   inspectConfigFile(in.ConfigDir, "market-egress.json", egressErr),
		"market-api-keys.json": inspectConfigFile(in.ConfigDir, "market-api-keys.json", keysErr),
	}
	problems := map[string]string{}
	if egressErr != nil {
		problems["egress"] = "market-egress.json 读取失败或配置无效"
	}
	if keysErr != nil && !os.IsNotExist(keysErr) {
		problems["api_keys"] = "market-api-keys.json 读取失败或配置无效"
	}
	if in.DataDirErr != nil {
		problems["data_dir"] = "资料目录不可用"
		if in.ShowPaths {
			problems["data_dir"] = in.DataDirErr.Error()
		}
	}
	if in.StoreErr != nil {
		problems["market_db"] = "行情库不可读"
		if in.ShowPaths {
			problems["market_db"] = in.StoreErr.Error()
		}
	}
	var schemaVersion any
	coverage := []resolve.FinalizedCoverage{}
	if in.Session != nil {
		if store, ok := in.Session.Store.(*resolve.GormStore); ok {
			schemaVersion = in.Session.Version
			var err error
			if coverage, err = store.Coverage(ctx); err != nil {
				problems["coverage"] = "无法统计定稿覆盖"
				if in.ShowPaths {
					problems["coverage"] = err.Error()
				}
			}
		}
	}
	archive := map[string]string{}
	archiveState := doctorFileState(in.DataDir, product.ArchiveName)
	for _, tool := range []string{"anomaly_process", "telegraph", "policy_news_archive", "fund_flow_history", "futures_history"} {
		archive[tool] = archiveState
	}
	archive["dynamic_boards"] = doctorFileState(in.DataDir, product.BoardsName)
	state := map[string]any{
		"version": in.Version, "commit": in.Commit, "protocol": in.Protocol,
		"schema_version": schemaVersion, "supported_schema_version": product.SchemaVersion,
		"config_dir": inspectDirectory(in.ConfigDir, in.ShowPaths), "data_dir": inspectDirectory(in.DataDir, in.ShowPaths),
		"config_files": config, "api_keys": keySources, "archive_tools": archive,
	}
	// Domain rules and stored dataset labels can contain user-supplied strings.
	if in.ShowPaths {
		state["egress"] = map[string]any{"proxy_domains": domains, "error": problems["egress"]}
		state["coverage"] = coverage
	} else {
		state["egress"] = map[string]any{"proxy_domain_count": len(domains), "error": problems["egress"]}
		state["coverage"] = map[string]int{"dataset_count": len(coverage)}
	}
	coverageQuery := "data_coverage(view=coverage)"
	if in.ShowPaths {
		coverageQuery = "guanlan-data data coverage"
	}
	note := "本机配置与定稿资料；档案文件存在时可用 " + coverageQuery + " 核查覆盖。"
	if in.Probe {
		state["probes"] = doctorProbes(ctx, problems)
		note += "含在线来源探测。"
	}
	status := contract.StatusOK
	if len(problems) != 0 {
		status = contract.StatusPartial
	}
	return Packet{Layer: resolve.LayerFrozen, Projection: "data_doctor", Params: map[string]any{"probe": in.Probe},
		Status: status, Note: &note, Errors: problems, Data: &Result{CurrentState: state, Gaps: []string{}}}
}

func inspectDirectory(path string, showPath bool) map[string]any {
	stat, err := os.Stat(path)
	state := map[string]any{"exists": err == nil, "writable": err == nil && stat.IsDir() && directoryWritable(path)}
	if showPath {
		state["path"] = path
	}
	return state
}

func inspectConfigFile(dir, file string, parseError error) map[string]bool {
	if dir == "" {
		return map[string]bool{"exists": false, "valid": false}
	}
	_, err := os.Stat(filepath.Join(dir, file))
	exists := !os.IsNotExist(err)
	return map[string]bool{"exists": exists, "valid": exists && err == nil && parseError == nil}
}

func doctorFileState(dir, file string) string {
	if dir == "" {
		return "unconfigured"
	}
	stat, err := os.Stat(filepath.Join(dir, file))
	switch {
	case os.IsNotExist(err):
		return "missing"
	case err != nil || !stat.Mode().IsRegular():
		return "unreadable"
	default:
		return "present"
	}
}

// Doctor reports probe outcomes without printing upstream bodies or errors that could contain provider credentials.
func doctorProbes(ctx context.Context, problems map[string]string) any {
	clock := resolve.SystemClock()
	date, err := clock.PrevTradingDay(clock.Today())
	if err != nil {
		problems["probe_date"] = "无法确定最近已结束的交易日"
		return nil
	}
	statuses := map[string]map[string]string{"pools": {}, "breadth": {}, "index": {}}
	poolResults, poolErr := pools.Probe(ctx, date, "", false)
	for _, result := range poolResults {
		statuses["pools"][result.Source] = doctorProbeStatus(result.Supports, result.Status)
	}
	breadthResults, breadthErr := breadth.Probe(ctx, date, "", false)
	for _, result := range breadthResults {
		statuses["breadth"][result.Source] = doctorProbeStatus(result.Supports, result.Status)
	}
	indexResults, indexErr := index.Probe(ctx, "sh000001", date, "", false)
	for _, result := range indexResults {
		statuses["index"][result.Source] = doctorProbeStatus(result.Supports, result.Status)
	}
	for label, err := range map[string]error{"pools": poolErr, "breadth": breadthErr, "index": indexErr} {
		if err != nil {
			problems["probe_"+label] = "探测未完成"
		}
	}
	return map[string]any{"date": date, "results": statuses}
}

func doctorProbeStatus(supported bool, status string) string {
	if status != "" {
		return status
	}
	if !supported {
		return "unsupported"
	}
	return contract.StatusUnavailable
}

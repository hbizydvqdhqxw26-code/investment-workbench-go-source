package constituents

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

type Getter = market.JSONGetter

// index_constituents in a-stock-data-pro (L12 indexes.py):
//   - CSI: https://oss-ch.csindex.com.cn/static/html/csindex/public/uploads/file/autofile/cons/{code}cons.xls
//   - CNI: https://www.cnindex.com.cn/sample-detail/download-history?indexcode={code}
type officialProvider struct {
	get   Getter
	clock resolve.Clock
}

func (officialProvider) Name() string { return SourceOfficial }

func (p officialProvider) Supports(req resolve.Request) (resolve.Capability, bool) {
	return resolve.Capability{Priority: 1, Timeout: 45 * time.Second, OfflineCache: true}, req.Key.Subject == "" && req.LatestSession
}

func (p officialProvider) Fetch(ctx context.Context, req resolve.Request) (Snapshot, resolve.Meta, error) {
	snap := Snapshot{
		AsOf:        req.Key.Date,
		Rows:        []Row{},
		IndexCounts: map[string]int{},
		Provider:    p.Name(),
	}
	ctx, fetched := resolve.WithFetchRecord(ctx)
	raw := sources.Cache()
	raw.Now = p.clock.Now
	settled := req.Settlement == resolve.Settled

	byCode := map[string][]string{}
	var issues []contract.Issue

	for _, def := range TrackedIndexes {
		if err := ctx.Err(); err != nil {
			return snap, resolve.Meta{}, err
		}
		endpoint, referer := indexEndpoint(def)
		sourceKey := p.Name() + "-" + def.Code
		body, fromCache, err := raw.GetVerified(ctx, sourceKey, req.Key.Date, endpoint, settled, func(ctx context.Context) ([]byte, error) {
			return p.get(ctx, endpoint, referer)
		})
		if err != nil {
			issues = append(issues, contract.Issue{
				Code:     "index_fetch_failed",
				Severity: contract.SeverityWarn,
				Detail:   fmt.Sprintf("%s(%s) 获取失败: %v", def.Label, def.Code, err),
			})
			continue
		}
		codes, err := parseIndexMembers(def, body)
		if err != nil && fromCache && !resolve.Offline(ctx) {
			body, fromCache, err = raw.GetVerified(resolve.WithForceRefresh(ctx), sourceKey, req.Key.Date, endpoint, settled, func(ctx context.Context) ([]byte, error) {
				return p.get(ctx, endpoint, referer)
			})
			if err == nil {
				codes, err = parseIndexMembers(def, body)
			}
		}
		if err != nil || len(codes) == 0 {
			issues = append(issues, contract.Issue{
				Code:     "index_parse_failed",
				Severity: contract.SeverityWarn,
				Detail:   fmt.Sprintf("%s(%s) 解析失败: %v", def.Label, def.Code, err),
			})
			continue
		}
		if len(codes) < def.MinCount {
			issues = append(issues, contract.Issue{
				Code:     "index_incomplete",
				Severity: contract.SeverityWarn,
				Detail:   fmt.Sprintf("%s(%s) 成分数 %d 低于完整性下限 %d，不计入完整覆盖", def.Label, def.Code, len(codes), def.MinCount),
			})
		} else {
			snap.CoveredIndexes = append(snap.CoveredIndexes, def.Label)
			if settled && !fromCache {
				_ = raw.Keep(ctx, sourceKey, req.Key.Date, endpoint, body)
			}
		}
		snap.IndexCounts[def.Label] = len(codes)
		for _, code := range codes {
			if !slices.Contains(byCode[code], def.Label) {
				byCode[code] = append(byCode[code], def.Label)
			}
		}
	}

	if len(byCode) == 0 {
		return snap, resolve.Meta{Issues: issues}, fmt.Errorf("official-index-constituents: %s", resolve.IssueText(issues))
	}

	codes := make([]string, 0, len(byCode))
	for c := range byCode {
		codes = append(codes, c)
	}
	sort.Strings(codes)
	snap.Rows = make([]Row, 0, len(codes))
	for _, c := range codes {
		snap.Rows = append(snap.Rows, Row{Code: c, Indexes: byCode[c]})
	}
	return snap, resolve.Meta{Provider: p.Name(), FetchedAt: fetched.Latest(), Issues: issues}, nil
}

func indexEndpoint(def IndexDef) (endpoint, referer string) {
	if def.Provider == "cni" {
		return "https://www.cnindex.com.cn/sample-detail/download-history?indexcode=" + def.Code,
			"https://www.cnindex.com.cn/"
	}
	return fmt.Sprintf("https://oss-ch.csindex.com.cn/static/html/csindex/public/uploads/file/autofile/cons/%scons.xls", def.Code),
		"https://www.csindex.com.cn/"
}

func parseIndexMembers(def IndexDef, body []byte) ([]string, error) {
	var rows [][]string
	var err error
	if bytes.HasPrefix(body, []byte("PK\x03\x04")) {
		rows, err = parseXLSXRows(body)
	} else {
		rows, err = parseBIFF8Rows(body)
	}
	if err != nil {
		return nil, err
	}
	if len(rows) < 2 {
		return nil, fmt.Errorf("%s 成分表行数不足", def.Label)
	}

	headerRow, codeCol, indexCol := -1, -1, -1
	for n, row := range rows[:min(len(rows), 8)] {
		for i, header := range row {
			h := strings.Join(strings.FieldsFunc(header, unicode.IsSpace), "")
			switch {
			case strings.Contains(h, "ConstituentCode"), h == "成份券代码", h == "成分券代码", h == "样本代码":
				codeCol = i
			case strings.Contains(h, "IndexCode"), h == "指数代码":
				indexCol = i
			}
		}
		if codeCol >= 0 {
			headerRow = n
			break
		}
		indexCol = -1
	}
	if headerRow < 0 {
		return nil, fmt.Errorf("%s 成分表缺少代码列 (headers=%v)", def.Label, rows[0])
	}

	seen := map[string]bool{}
	out := make([]string, 0, len(rows)-headerRow-1)
	for _, row := range rows[headerRow+1:] {
		if codeCol >= len(row) {
			continue
		}
		rawCode := strings.TrimSpace(row[codeCol])
		if rawCode == "" {
			continue
		}
		if indexCol >= 0 && indexCol < len(row) {
			indexCode := strings.TrimSpace(row[indexCol])
			if indexCode != "" && (!isAllDigits(indexCode) || strings.TrimLeft(indexCode, "0") != strings.TrimLeft(def.Code, "0")) {
				return nil, fmt.Errorf("%s 成分表返回其他指数 %q", def.Label, indexCode)
			}
		}
		// 兼容可能被数值化去掉前导零的 6 位 A 股代码（仅对纯数字补零）
		if len(rawCode) < 6 && isAllDigits(rawCode) {
			rawCode = strings.Repeat("0", 6-len(rawCode)) + rawCode
		}
		code, kind, ok := contract.ClassifyCode(rawCode)
		if !ok || kind != contract.KindStock || seen[code] {
			continue
		}
		seen[code] = true
		out = append(out, code)
	}
	sort.Strings(out)
	return out, nil
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

package concepts

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"

	"github.com/tidwall/gjson"
)

type Getter = market.JSONGetter

// Eastmoney F10 RPT_F10_CORETHEME_BOARDTYPE (IS_PRECISE="1"):
// 2026-11-24 实测全市场核心概念共 42,383 条，pageSize=5000 仅需 9 页串行拉全。
type eastmoneyProvider struct {
	get   Getter
	clock resolve.Clock
}

func (eastmoneyProvider) Name() string { return SourceEastmoney }

func (p eastmoneyProvider) Supports(req resolve.Request) (resolve.Capability, bool) {
	return resolve.Capability{Priority: 1, Timeout: 80 * time.Second, Pace: time.Second, OfflineCache: true}, req.Key.Subject == "" && req.LatestSession
}

type rawPage struct {
	key  string
	body []byte
}

func (p eastmoneyProvider) Fetch(ctx context.Context, req resolve.Request) (Snapshot, resolve.Meta, error) {
	ctx, fetched := resolve.WithFetchRecord(ctx)
	raw := sources.Cache()
	raw.Now = p.clock.Now
	settled := req.Settlement == resolve.Settled

	snap, fresh, fromCache, err := p.fetchOnce(ctx, raw, req, settled)
	if err != nil && settled && fromCache && !resolve.Offline(ctx) {
		snap, fresh, _, err = p.fetchOnce(resolve.WithForceRefresh(ctx), raw, req, settled)
	}
	if err != nil {
		return snap, resolve.Meta{}, err
	}
	if settled && Spec().Validate(req, snap).Complete {
		for _, pg := range fresh {
			_ = raw.Keep(ctx, p.Name(), req.Key.Date, pg.key, pg.body)
		}
	}
	return snap, resolve.Meta{Provider: p.Name(), FetchedAt: fetched.Latest()}, nil
}

func (p eastmoneyProvider) fetchOnce(ctx context.Context, raw resolve.RawCache, req resolve.Request, settled bool) (Snapshot, []rawPage, bool, error) {
	snap := Snapshot{AsOf: req.Key.Date, Rows: []Row{}, Provider: p.Name()}
	const pageSize, maxPages = 5000, 30
	q := url.Values{
		"reportName":  {"RPT_F10_CORETHEME_BOARDTYPE"},
		"columns":     {"SECURITY_CODE,BOARD_NAME,NEW_BOARD_CODE"},
		"filter":      {`(IS_PRECISE="1")`},
		"sortColumns": {"SECURITY_CODE,NEW_BOARD_CODE"},
		"sortTypes":   {"1,1"},
		"pageSize":    {strconv.Itoa(pageSize)},
		"source":      {"HSF10"},
		"client":      {"PC"},
	}

	byCode := map[string][]string{}
	seenRowKeys := map[string]bool{}
	seenPageHashes := map[string]bool{}
	var fresh []rawPage
	anyFromCache := false
	expectedPages := 1
	expectedCount := 0
	totalRawRows := 0

	// 严格串行分页，遵循东财共享风控约束；整轮核对分页元数据与去重通过后才由调用方 Keep。
	for page := 1; page <= expectedPages; page++ {
		if err := ctx.Err(); err != nil {
			return snap, nil, anyFromCache, err
		}
		q.Set("pageNumber", strconv.Itoa(page))
		endpoint := "https://datacenter.eastmoney.com/securities/api/data/v1/get?" + q.Encode()
		body, fromCache, err := raw.GetVerified(ctx, p.Name(), req.Key.Date, endpoint, settled, func(ctx context.Context) ([]byte, error) {
			return p.get(ctx, endpoint, "https://emweb.securities.eastmoney.com/")
		})
		if err != nil {
			return snap, nil, anyFromCache, err
		}
		if fromCache {
			anyFromCache = true
		} else {
			fresh = append(fresh, rawPage{key: endpoint, body: body})
		}

		parsed, err := parseConceptPage(body, pageSize)
		if err != nil {
			return snap, nil, anyFromCache, err
		}
		if page == 1 {
			expectedPages = parsed.totalPages
			expectedCount = parsed.totalCount
			if expectedPages > maxPages {
				return snap, nil, anyFromCache, fmt.Errorf("eastmoney-concepts exceeds %d pages: %d", maxPages, expectedPages)
			}
		} else {
			if parsed.totalPages != expectedPages || parsed.totalCount != expectedCount {
				return snap, nil, anyFromCache, fmt.Errorf("eastmoney-concepts pagination shifted at page %d (pages %d->%d, count %d->%d)",
					page, expectedPages, parsed.totalPages, expectedCount, parsed.totalCount)
			}
		}
		if parsed.rawCount == 0 {
			return snap, nil, anyFromCache, fmt.Errorf("eastmoney-concepts empty page %d", page)
		}
		if page < expectedPages && parsed.rawCount < pageSize {
			return snap, nil, anyFromCache, fmt.Errorf("eastmoney-concepts short page %d: got %d < %d", page, parsed.rawCount, pageSize)
		}
		if seenPageHashes[parsed.pageHash] {
			return snap, nil, anyFromCache, fmt.Errorf("eastmoney-concepts duplicate page payload at page %d", page)
		}
		seenPageHashes[parsed.pageHash] = true

		pageSeen := make(map[string]bool, len(parsed.rawKeys))
		for _, rk := range parsed.rawKeys {
			if seenRowKeys[rk] && !pageSeen[rk] {
				return snap, nil, anyFromCache, fmt.Errorf("eastmoney-concepts cross-page duplicate key %q at page %d", rk, page)
			}
			pageSeen[rk] = true
			seenRowKeys[rk] = true
		}
		totalRawRows += parsed.rawCount

		for _, pair := range parsed.pairs {
			if !slices.Contains(byCode[pair.code], pair.name) {
				byCode[pair.code] = append(byCode[pair.code], pair.name)
			}
		}
	}
	if totalRawRows != expectedCount {
		return snap, nil, anyFromCache, fmt.Errorf("eastmoney-concepts count mismatch: got %d, expected %d", totalRawRows, expectedCount)
	}

	codes := make([]string, 0, len(byCode))
	for code := range byCode {
		codes = append(codes, code)
	}
	sort.Strings(codes)
	snap.Rows = make([]Row, 0, len(codes))
	for _, code := range codes {
		snap.Rows = append(snap.Rows, Row{Code: code, Concepts: byCode[code]})
	}
	snap.Complete = len(snap.Rows) >= minConceptsCompleteRows
	return snap, fresh, anyFromCache, nil
}

type conceptPair struct {
	code string
	name string
}

type conceptPageResult struct {
	pairs      []conceptPair
	rawKeys    []string
	rawCount   int
	totalPages int
	totalCount int
	pageHash   string
}

func parseConceptPage(body []byte, pageSize int) (conceptPageResult, error) {
	if !gjson.ValidBytes(body) {
		return conceptPageResult{}, fmt.Errorf("invalid eastmoney-concepts json")
	}
	root := gjson.ParseBytes(body)
	data := root.Get("result.data")
	if !data.IsArray() || root.Get("success").Raw == "false" {
		return conceptPageResult{}, fmt.Errorf("invalid eastmoney-concepts response")
	}
	pagesRes := root.Get("result.pages")
	countRes := root.Get("result.count")
	if !pagesRes.Exists() || pagesRes.Type != gjson.Number || !countRes.Exists() || countRes.Type != gjson.Number {
		return conceptPageResult{}, fmt.Errorf("eastmoney-concepts missing result.pages or result.count metadata")
	}
	totalPages := int(pagesRes.Int())
	totalCount := int(countRes.Int())
	if totalPages <= 0 || totalCount <= 0 || totalPages != (totalCount+pageSize-1)/pageSize {
		return conceptPageResult{}, fmt.Errorf("eastmoney-concepts inconsistent pagination pages=%d count=%d pageSize=%d", totalPages, totalCount, pageSize)
	}
	items := data.Array()
	h := sha1.New()
	out := make([]conceptPair, 0, len(items))
	rawKeys := make([]string, 0, len(items))
	for _, item := range items {
		bare := strings.TrimSpace(item.Get("SECURITY_CODE").String())
		boardCode := strings.TrimSpace(item.Get("NEW_BOARD_CODE").String())
		name := strings.TrimSpace(item.Get("BOARD_NAME").String())
		rk := bare + "|" + boardCode + "|" + name
		rawKeys = append(rawKeys, rk)
		_, _ = h.Write([]byte(rk))
		_, _ = h.Write([]byte{'\n'})
		code, kind, ok := contract.ClassifyCode(bare)
		if !ok || kind != contract.KindStock || name == "" {
			continue
		}
		out = append(out, conceptPair{code: code, name: name})
	}
	return conceptPageResult{
		pairs:      out,
		rawKeys:    rawKeys,
		rawCount:   len(items),
		totalPages: totalPages,
		totalCount: totalCount,
		pageHash:   hex.EncodeToString(h.Sum(nil)),
	}, nil
}

package hotrank

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"

	"github.com/tidwall/gjson"
)

type Getter = market.JSONGetter

// ths_hot_list in a-stock-data-pro (L10 sentiment.py):
// https://dq.10jqka.com.cn/fuyao/hot_list_data/out/hot_list/v1/stock?stock_type=a&type=hour&list_type=normal
type thsProvider struct {
	get   Getter
	clock resolve.Clock
}

func (thsProvider) Name() string { return SourceTHS }

func (p thsProvider) Supports(req resolve.Request) (resolve.Capability, bool) {
	return resolve.Capability{Priority: 1, Timeout: 10 * time.Second, OfflineCache: true}, req.Key.Subject == "" && req.LatestSession
}

func (p thsProvider) Fetch(ctx context.Context, req resolve.Request) (Snapshot, resolve.Meta, error) {
	snap := Snapshot{Date: req.Key.Date, Rows: []Row{}, Provider: p.Name()}
	ctx, fetched := resolve.WithFetchRecord(ctx)
	raw := sources.Cache()
	raw.Now = p.clock.Now
	settled := req.Settlement == resolve.Settled
	endpoint := "https://dq.10jqka.com.cn/fuyao/hot_list_data/out/hot_list/v1/stock?stock_type=a&type=hour&list_type=normal"
	body, fromCache, err := raw.GetVerified(ctx, p.Name(), req.Key.Date, endpoint, settled, func(ctx context.Context) ([]byte, error) {
		return p.get(ctx, endpoint, "https://eq.10jqka.com.cn/")
	})
	if err != nil {
		return snap, resolve.Meta{}, err
	}
	rows, contiguousMax, err := parseTHSHotList(body)
	if (err != nil || contiguousMax < TopLimit) && fromCache && !resolve.Offline(ctx) {
		body, fromCache, err = raw.GetVerified(resolve.WithForceRefresh(ctx), p.Name(), req.Key.Date, endpoint, settled, func(ctx context.Context) ([]byte, error) {
			return p.get(ctx, endpoint, "https://eq.10jqka.com.cn/")
		})
		if err == nil {
			rows, contiguousMax, err = parseTHSHotList(body)
		}
	}
	if err != nil {
		return snap, resolve.Meta{}, err
	}
	snap.Rows = rows
	snap.MaxRank = contiguousMax
	if settled && !fromCache && Spec().Validate(req, snap).Complete {
		_ = raw.Keep(ctx, p.Name(), req.Key.Date, endpoint, body)
	}
	return snap, resolve.Meta{Provider: p.Name(), FetchedAt: fetched.Latest()}, nil
}

// parseTHSHotList parses THS hourly hot list and computes the strict 1-to-1 contiguous rank prefix 1..K.
// Only valid, deduplicated A-share rows contribute to the prefix; any invalid code, duplicate stock, or
// conflicting rank truncates contiguous coverage at that rank so absent stocks are never misclassified.
func parseTHSHotList(body []byte) ([]Row, int, error) {
	if !gjson.ValidBytes(body) {
		return nil, 0, fmt.Errorf("invalid ths-hotrank json")
	}
	root := gjson.ParseBytes(body)
	if status := root.Get("status_code"); status.Exists() && status.String() != "0" {
		return nil, 0, fmt.Errorf("ths-hotrank status_code=%s", status.String())
	}
	list := root.Get("data.stock_list")
	if !list.IsArray() {
		return nil, 0, fmt.Errorf("invalid ths-hotrank response: missing data.stock_list")
	}
	items := list.Array()
	rows := make([]Row, 0, len(items))
	seenCode := make(map[string]bool, len(items))
	rankCode := make(map[int]string, len(items))
	badRank := make(map[int]bool)
	for i, item := range items {
		rank := int(item.Get("order").Int())
		if rank <= 0 {
			rank = i + 1
		}
		bare := strings.TrimSpace(item.Get("code").String())
		code, kind, ok := contract.ClassifyCode(bare)
		if !ok || kind != contract.KindStock {
			badRank[rank] = true
			continue
		}
		if seenCode[code] {
			badRank[rank] = true
			continue
		}
		if _, conflict := rankCode[rank]; conflict {
			badRank[rank] = true
			continue
		}
		seenCode[code] = true
		rankCode[rank] = code
		var rankChg *int
		if rc := market.QuoteNumber(item.Get("hot_rank_chg")); rc != nil {
			v := int(*rc)
			rankChg = &v
		}
		var concepts []string
		for _, c := range item.Get("tag.concept_tag").Array() {
			if s := strings.TrimSpace(c.String()); s != "" {
				concepts = append(concepts, s)
			}
		}
		rows = append(rows, Row{
			Code:     code,
			Name:     strings.TrimSpace(item.Get("name").String()),
			Rank:     rank,
			Heat:     market.QuoteNumber(item.Get("rate")),
			RankChg:  rankChg,
			Concepts: concepts,
			Tag:      strings.TrimSpace(item.Get("tag.popularity_tag").String()),
		})
	}
	contiguous := 0
	for !badRank[contiguous+1] && rankCode[contiguous+1] != "" {
		contiguous++
	}
	return rows, contiguous, nil
}

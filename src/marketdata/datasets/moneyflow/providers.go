package moneyflow

import (
	"context"
	"fmt"
	"regexp"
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

// sina_money_flow_rank(kind=stock) in a-stock-data-pro. Top 1000 by r0_net,
// not an exhaustive market total; all three upstream fractions become percent.
type sinaProvider struct {
	get   Getter
	clock resolve.Clock
}

func (sinaProvider) Name() string { return SourceSina }
func (sinaProvider) Supports(req resolve.Request) (resolve.Capability, bool) {
	return resolve.Capability{Priority: 1, Timeout: 35 * time.Second, OfflineCache: true}, req.Key.Subject == "" && req.LatestSession
}

func (p sinaProvider) Fetch(ctx context.Context, req resolve.Request) (MarketFlow, resolve.Meta, error) {
	snap := MarketFlow{Date: req.Key.Date, Rows: []Row{}, Provider: p.Name()}
	ctx, fetched := resolve.WithFetchRecord(ctx)
	raw := sources.Cache()
	raw.Now = p.clock.Now
	get := raw.Getter(p.Name(), req.Key.Date, req.Settlement == resolve.Settled, p.get, func(body []byte) bool {
		_, count, err := flowRows(body)
		return err == nil && count > 0
	})
	seen := map[string]bool{}
	for page := 1; page <= 10; page++ {
		if err := ctx.Err(); err != nil {
			return snap, resolve.Meta{}, err
		}
		endpoint := fmt.Sprintf("https://vip.stock.finance.sina.com.cn/quotes_service/api/json_v2.php/MoneyFlow.ssl_bkzj_ssggzj?page=%d&num=100&sort=r0_net&asc=0&bankuai=&shichang=", page)
		body, err := get(ctx, endpoint, "https://vip.stock.finance.sina.com.cn/")
		if err != nil {
			return snap, resolve.Meta{}, err
		}
		rows, count, err := flowRows(body)
		if err != nil {
			return snap, resolve.Meta{}, err
		}
		for _, row := range rows {
			if !seen[row.Code] {
				snap.Rows = append(snap.Rows, row)
				seen[row.Code] = true
			}
		}
		// A short page is terminal too; count raw rows, not rows left after filtering.
		if count < 100 {
			break
		}
	}
	return snap, resolve.Meta{Provider: p.Name(), FetchedAt: fetched.Latest(), Issues: []contract.Issue{{
		Code: "ranked_subset", Severity: contract.SeverityInfo, Detail: "按主力净流入降序最多取前1000只，非全市场资金总额"}}}, nil
}

// Match quoted strings before bare keys so punctuation inside names is untouched.
var sinaJSONToken = regexp.MustCompile(`"(?:[^"\\]|\\.)*"|[a-zA-Z_][a-zA-Z_0-9]*\s*:`)

func flowRows(body []byte) ([]Row, int, error) {
	if !gjson.ValidBytes(body) {
		body = sinaJSONToken.ReplaceAllFunc(body, func(token []byte) []byte {
			if token[0] == '"' {
				return token
			}
			key := strings.TrimSpace(string(token[:len(token)-1]))
			return []byte(strconv.Quote(key) + ":")
		})
	}
	root := gjson.ParseBytes(body)
	if !gjson.ValidBytes(body) || !root.IsArray() {
		return nil, 0, fmt.Errorf("invalid sina-moneyflow response")
	}
	items := root.Array()
	rows := make([]Row, 0, len(items))
	for _, item := range items {
		code, kind, ok := contract.ClassifyCode(item.Get("symbol").String())
		if !ok || kind != contract.KindStock {
			continue
		}
		netPct := market.QuoteNumber(item.Get("ratioamount"))
		mainPct := market.QuoteNumber(item.Get("r0_ratio"))
		retailPct := market.QuoteNumber(item.Get("r3_ratio"))
		if netPct != nil {
			*netPct *= 100
		}
		if mainPct != nil {
			*mainPct *= 100
		}
		if retailPct != nil {
			*retailPct *= 100
		}
		rows = append(rows, Row{Code: code, Name: item.Get("name").String(), Amount: market.QuoteNumber(item.Get("amount")),
			NetAmount: market.QuoteNumber(item.Get("netamount")), NetPct: netPct,
			MainNet: market.QuoteNumber(item.Get("r0_net")), MainNetPct: mainPct,
			RetailNet: market.QuoteNumber(item.Get("r3_net")), RetailPct: retailPct})
	}
	return rows, len(items), nil
}

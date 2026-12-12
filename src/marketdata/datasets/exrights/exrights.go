// Package exrights 提供 A 股除权除息事件及日线前、后复权计算。
// 实测与边界见 docs/数据CLI独立分发与观澜迁移方案.md §10.4。
package exrights

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

const (
	DatasetID = "exrights.events"
	Basis     = "A 股除权除息事件：通达信 gbbq 第 1 类 → 扶摇 adjustment-factors，缺配股条款时查东财 RPT_IPO_ALLOTMENT"

	SourceGBBQ      = "tdx-gbbq"
	SourceFuyao     = "fuyao-adjustment"
	SourceEastmoney = "eastmoney-allotment"

	eastmoneyAllotmentURL = "https://datacenter-web.eastmoney.com/api/data/v1/get"
	eastmoneyReferer      = "https://data.eastmoney.com/"
	eastmoneyEmptyCode    = 9201 // 「返回数据为空」：该股确实没有配股
)

// Event 一个除权除息日，全部按每股计。
type Event struct {
	ExDate         string  `json:"ex_date"`
	CashPerShare   float64 `json:"cash_per_share,omitempty"`
	BonusPerShare  float64 `json:"bonus_per_share,omitempty"` // 送股 + 转增（扶摇不拆分）
	RightsPerShare float64 `json:"rights_per_share,omitempty"`
	RightsPrice    float64 `json:"rights_price,omitempty"`
	// Unpriced 缺少关键条款，这天的除权因子未知。
	Unpriced bool `json:"unpriced,omitempty"`
}

// Events 某只股票截至 Through（含）的全部除权除息事件，按除权日升序。
type Events struct {
	Code    string  `json:"code"`
	Through string  `json:"through"`
	Events  []Event `json:"events"`
	// RightsChecked 当前来源的配股条款完整，或已用配股清单补足。
	RightsChecked bool `json:"rights_checked"`
}

type fuyaoFetch func(ctx context.Context, code string, through time.Time) ([]market.FuyaoAdjustmentEvent, error)

// Spec 键 = {Subject: 个股代码, Date: 截至的交易日}。不设 Empty：非交易日没有「确实没有事件」这回事，调用方只用交易日作键。
func Spec() resolve.DatasetSpec[Events] {
	return resolve.DatasetSpec[Events]{
		ID: DatasetID, Basis: Basis,
		LiveTTL: func(resolve.Phase) time.Duration { return 6 * time.Hour },
		Budget:  3 * market.DefaultJSONAttemptTimeout,
		Validate: func(req resolve.Request, v Events) resolve.Verdict {
			usable := v.Code == req.Key.Subject && v.Through == req.Key.Date
			return resolve.Verdict{Usable: usable, Complete: usable && v.RightsChecked}
		},
	}
}

type provider struct {
	clock resolve.Clock
	key   func() string
	fuyao fuyaoFetch
	get   market.JSONGetter
}

func (provider) Name() string { return SourceFuyao }

func (p provider) Supports(req resolve.Request) (resolve.Capability, bool) {
	_, kind, valid := contract.ClassifyCode(req.Key.Subject)
	return resolve.Capability{Priority: 2, Timeout: 2 * market.DefaultJSONAttemptTimeout},
		valid && kind == contract.KindStock && strings.TrimSpace(p.key()) != ""
}

func (p provider) Fetch(ctx context.Context, req resolve.Request) (Events, resolve.Meta, error) {
	through, err := p.clock.ParseDay(req.Key.Date)
	if err != nil {
		return Events{}, resolve.Meta{}, err
	}
	rows, err := p.fuyao(ctx, req.Key.Subject, through)
	if err != nil {
		return Events{}, resolve.Meta{}, err
	}
	meta := resolve.Meta{Provider: SourceFuyao + "+" + SourceEastmoney, AsOf: req.Key.Date}
	rights, rightsErr := readAllotments(ctx, p.get, req.Key.Subject, req.Key.Date)
	if rightsErr != nil {
		meta.Provider = SourceFuyao
		meta.Issues = append(meta.Issues, contract.Issue{Code: "exrights_rights_unchecked", Severity: contract.SeverityWarn,
			Detail: fmt.Sprintf("东财配股清单不可用，配股日的除权因子可能缺失：%v", rightsErr)})
	}
	out := merge(req.Key.Subject, req.Key.Date, rows, rights, rightsErr == nil)
	return out, meta, nil
}

type allotment struct {
	exDate     string
	perShare   float64
	issuePrice float64
}

// readAllotments 东财 RPT_IPO_ALLOTMENT：PLACING_RATIO 为每 10 股配售股数，ISSUE_PRICE 为配股价，EX_DIVIDEND_DATE 为除权日。
func readAllotments(ctx context.Context, get market.JSONGetter, code, through string) ([]allotment, error) {
	q := url.Values{"reportName": {"RPT_IPO_ALLOTMENT"}, "columns": {"ALL"}, "pageSize": {"50"},
		"filter": {fmt.Sprintf(`(SECURITY_CODE="%s")`, code[2:])}}
	body, err := get(ctx, eastmoneyAllotmentURL+"?"+q.Encode(), eastmoneyReferer)
	if err != nil {
		return nil, err
	}
	return parseAllotments(body, code, through)
}

func parseAllotments(body []byte, code, through string) ([]allotment, error) {
	var reply struct {
		Success bool   `json:"success"`
		Code    int    `json:"code"`
		Message string `json:"message"`
		Result  *struct {
			Pages int `json:"pages"`
			Data  []struct {
				SecuCode string   `json:"SECUCODE"`
				Ratio    *float64 `json:"PLACING_RATIO"`
				Price    *float64 `json:"ISSUE_PRICE"`
				ExDate   *string  `json:"EX_DIVIDEND_DATE"`
			} `json:"data"`
		} `json:"result"`
	}
	if err := json.Unmarshal(body, &reply); err != nil {
		return nil, fmt.Errorf("东财配股清单格式异常: %w", err)
	}
	if !reply.Success {
		if reply.Code == eastmoneyEmptyCode {
			return nil, nil
		}
		return nil, fmt.Errorf("东财配股清单返回错误 %d: %s", reply.Code, reply.Message)
	}
	if reply.Result == nil || reply.Result.Pages > 1 {
		return nil, fmt.Errorf("东财配股清单分页异常")
	}
	want := code[2:] + "." + strings.ToUpper(code[:2])
	out := []allotment{}
	for _, row := range reply.Result.Data {
		if row.SecuCode != want {
			continue
		}
		if row.ExDate == nil || len(*row.ExDate) < 10 || row.Ratio == nil || row.Price == nil || *row.Ratio <= 0 || *row.Price <= 0 {
			// 已公告未实施的配股没有除权日，算不了因子，留给下次。
			continue
		}
		if day := (*row.ExDate)[:10]; day <= through {
			out = append(out, allotment{exDate: day, perShare: *row.Ratio / 10, issuePrice: *row.Price})
		}
	}
	return out, nil
}

// merge 按除权日合并：配股条款挂到同日事件上；扶摇没有这天的行（配股与分红同日以外的漏记）就新增一条。
func merge(code, through string, rows []market.FuyaoAdjustmentEvent, rights []allotment, rightsChecked bool) Events {
	byDay := make(map[string]*Event, len(rows)+len(rights))
	for _, row := range rows {
		byDay[row.ExDate] = &Event{ExDate: row.ExDate, CashPerShare: row.CashPerShare, BonusPerShare: row.BonusPerShare}
	}
	for _, r := range rights {
		event := byDay[r.exDate]
		if event == nil {
			event = &Event{ExDate: r.exDate}
			byDay[r.exDate] = event
		}
		event.RightsPerShare += r.perShare
		event.RightsPrice = r.issuePrice
	}
	out := Events{Code: code, Through: through, Events: make([]Event, 0, len(byDay)), RightsChecked: rightsChecked}
	for _, event := range byDay {
		event.Unpriced = event.CashPerShare == 0 && event.BonusPerShare == 0 && event.RightsPerShare == 0
		out.Events = append(out.Events, *event)
	}
	slices.SortFunc(out.Events, func(a, b Event) int { return strings.Compare(a.ExDate, b.ExDate) })
	return out
}

var (
	mu      sync.Mutex
	current *resolve.Resolver[Events]
)

// NewResolver 组装除权事件来源。传入 Store 时收盘日结果落进该库（独立产品的 market.db）；不传则只在进程内定稿。
func NewResolver(clock resolve.Clock, stores ...resolve.Store) *resolve.Resolver[Events] {
	r := newResolver(clock, func() string { return market.ProviderAPIKey(market.ProviderKeyFuyao) },
		market.FetchFuyaoAdjustmentEvents, market.SourceJSONGet, readGBBQ)
	if len(stores) > 0 {
		r.Store = stores[0]
	}
	return r
}

func newResolver(clock resolve.Clock, key func() string, fuyao fuyaoFetch, get market.JSONGetter, read gbbqFetch) *resolve.Resolver[Events] {
	var providers []resolve.Provider[Events]
	if read != nil {
		providers = append(providers, gbbqProvider{read: read, get: get})
	}
	providers = append(providers, provider{clock: clock, key: key, fuyao: fuyao, get: get})
	return resolve.New(Spec(), clock, nil, 0, providers...)
}

func defaultResolver() *resolve.Resolver[Events] {
	mu.Lock()
	defer mu.Unlock()
	if current == nil {
		current = NewResolver(resolve.SystemClock())
	}
	return current
}

// Use 替换解析器，返回还原函数（测试用）。
func Use(r *resolve.Resolver[Events]) func() {
	mu.Lock()
	old := current
	current = r
	mu.Unlock()
	return func() { mu.Lock(); current = old; mu.Unlock() }
}

// Through 某只股票截至交易日 day（含）的除权除息事件。day 必须是交易日。
func Through(ctx context.Context, code, day string) resolve.Envelope[Events] {
	return defaultResolver().Resolve(ctx, resolve.Key{Subject: code, Date: day})
}

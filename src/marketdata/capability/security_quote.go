package capability

import (
	"context"
	"strings"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
)

type StockQuoteInput struct {
	View string `json:"view,omitempty" jsonschema:"quote (default) or context (quote, pools, LHB, anomalies, and adjusted daily path)"`
	Code string `json:"code" jsonschema:"Exact mainland-market security identifier sh/sz/bj plus six digits, or format 600519.SH; view=context also accepts bare 6-digit A-share stock codes"`
}

type stockQuoteLevel struct {
	Level  int      `json:"level"`
	Price  *float64 `json:"price"`
	Volume *float64 `json:"orderbook_volume"`
}

type stockQuoteState struct {
	Code         string            `json:"code"`
	Name         string            `json:"name"`
	Currency     *string           `json:"currency"`
	Price        *float64          `json:"price"`
	PreClose     *float64          `json:"pre_close"`
	Open         *float64          `json:"open"`
	High         *float64          `json:"high"`
	Low          *float64          `json:"low"`
	Amount       *float64          `json:"amount"`
	Volume       *float64          `json:"volume"`
	VWAP         *float64          `json:"vwap,omitempty"`
	VolumeRatio  *float64          `json:"volume_ratio"`
	ChangeAmount *float64          `json:"change_amount"`
	ChangePct    *float64          `json:"change_pct"`
	Bids         []stockQuoteLevel `json:"bids"`
	Asks         []stockQuoteLevel `json:"asks"`
}

func StockQuote(ctx context.Context, in StockQuoteInput) Packet {
	return (AnomalySource{}).StockQuote(ctx, in)
}

func (s AnomalySource) StockQuote(ctx context.Context, in StockQuoteInput) Packet {
	p := Packet{Layer: "live", Projection: "stock_quote", Params: map[string]any{}, Errors: map[string]string{}, Note: text("尚未选择报价来源。")}
	view := strings.ToLower(strings.TrimSpace(in.View))
	raw := strings.TrimSpace(in.Code)
	code, ok := contract.NormalizeCode(raw)
	if !ok || (len(raw) == 6 && view != "context") {
		p.Status, p.Errors["code"] = "unavailable", "请输入沪深北证券代码，指数请明确市场，例如 sh000001"
		p.Note = text("尚未选择报价来源。")
		return p
	}
	p.Params["code"] = code
	switch view {
	case "", "quote":
		packet, _ := stockReplay(ctx, p, StockQuoteInput{Code: code, View: "quote"}, true, func() (Packet, error) {
			return stockQuotePacket(p, code, market.ReadSecurityQuotes(ctx, nil, []string{code})), nil
		})
		return packet
	case "context":
		p.Params["view"] = "context"
		return s.stockContext(ctx, p, code)
	default:
		p.Status, p.Errors["view"] = contract.StatusUnavailable, "view 须为 quote 或 context"
		return p
	}
}

func stockQuotePacket(p Packet, code string, batch market.SecurityQuoteBatch) Packet {
	provider := market.QuoteProvider(code)
	p.Provider = &provider
	p.Note = text("报价为源最新响应，休市期间可能是上个交易日的观察。证券按报价币种计价，指数价格为点。")
	evidence := map[string]any{"endpoint": market.SecurityQuoteEndpoint(provider)}
	if err := batch.Errors[code]; err != nil {
		p.Status, p.Errors["quote"] = "unavailable", err.Error()
		return p
	}
	if at, ok := batch.Empty[code]; ok {
		if actual := strings.TrimSpace(batch.EmptyProviders[code]); actual != "" {
			provider = actual
			p.Provider = &provider
			evidence["endpoint"] = market.SecurityQuoteEndpoint(provider)
		}
		p.Status, p.FetchedAt = "empty", text(at.Format(contract.AsOfDateTimeLayout))
		p.Data = &Result{CurrentState: []stockQuoteState{}, Evidence: evidence, Gaps: []string{}}
		return p
	}
	if len(batch.Rows) != 1 || batch.Rows[0].Code != code {
		p.Status, p.Errors["quote"] = "unavailable", "报价未确认指定证券"
		return p
	}
	row := batch.Rows[0]
	if actual := strings.TrimSpace(row.Provider); actual != "" {
		provider = actual
		p.Provider = &provider
		evidence["endpoint"] = market.SecurityQuoteEndpoint(provider)
	}
	fields := row.Fields
	p.FetchedAt = text(row.FetchedAt.Format(contract.AsOfDateTimeLayout))
	clock := strings.TrimSpace(fields["时间"])
	if clock == "" {
		clock = fields["日期"]
	}
	asOf, why, ok := contract.NormalizeAsOfDetail(clock, fields["日期"], *p.FetchedAt)
	p.Status = "ok"
	if ok {
		p.AsOf = &asOf
	} else {
		p.Errors["as_of"] = "来源没有可验证的行情时点"
		p.Note = text(contract.AsOfNote(*p.Note, clock, why))
	}
	state := stockQuoteState{
		Code: code, Name: fields["股票名称"], Currency: text(row.Currency),
		Price: quoteNumber(fields, "当前价格", true), PreClose: quoteNumber(fields, "昨日收盘价", true),
		Open: quoteNumber(fields, "今日开盘价", true), High: quoteNumber(fields, "今日最高价", true), Low: quoteNumber(fields, "今日最低价", true),
		Amount: quoteNumber(fields, "成交金额", false), Volume: quoteHands(quoteNumber(fields, "成交的股票数", false), 100),
		VolumeRatio: quoteNumber(fields, "量比", false),
		Bids:        []stockQuoteLevel{}, Asks: []stockQuoteLevel{},
	}
	suspended := !row.Index && market.SnapshotRowSuspended(state.Open, state.High, state.Low, state.PreClose, state.Volume, asOf)
	derived, _ := contract.DeriveQuoteRow(code, suspended, state.Price, state.Open, state.PreClose, state.High, state.Low, nil)
	state.ChangeAmount, state.ChangePct = derived.ChangeAmount, derived.ChangePct
	if state.Price == nil {
		p.Errors["price"] = "来源未确认最新价格"
	}
	if state.Currency == nil {
		p.Errors["currency"] = "来源未给出可识别的计价货币"
	}
	if !row.Index {
		if !suspended {
			state.VWAP = dailyVWAP(state.Amount, state.Volume, state.Low, state.High)
		}
		for i, n := range []string{"一", "二", "三", "四", "五"} {
			for _, book := range []struct {
				kind   string
				levels *[]stockQuoteLevel
			}{{"买", &state.Bids}, {"卖", &state.Asks}} {
				price := quoteNumber(fields, book.kind+n+"报价", true)
				volume := quoteNumber(fields, book.kind+n+"申报", false)
				if price == nil && volume == nil {
					continue
				}
				if volume != nil {
					hands := market.SecurityLevelVolumeHands(*volume, row.Provider)
					volume = &hands
				}
				*book.levels = append(*book.levels, stockQuoteLevel{Level: i + 1, Price: price, Volume: volume})
			}
		}
	}
	p.Units = map[string]string{
		"price": "元", "pre_close": "元", "open": "元", "high": "元", "low": "元", "amount": "元",
		"volume": "手", "orderbook_volume": "手", "volume_ratio": "倍", "change_amount": "元", "change_pct": "百分数（3.5 表示 3.5%）",
	}
	if row.Index {
		for _, key := range []string{"price", "pre_close", "open", "high", "low", "change_amount"} {
			p.Units[key] = "点"
		}
	} else {
		p.Units["vwap"] = "元（当日成交额/成交股数，成本均价）"
	}
	gaps := []string{}
	for _, key := range []string{"as_of", "price", "currency"} {
		if detail := p.Errors[key]; detail != "" {
			gaps = append(gaps, detail)
		}
	}
	if len(gaps) > 0 {
		p.Status = "partial"
	}
	p.Data = &Result{CurrentState: state, Evidence: evidence, Gaps: gaps}
	return p
}

func quoteNumber(fields map[string]string, name string, positive bool) *float64 {
	value, ok := contract.Num(fields[name])
	if !ok || (positive && value <= 0) {
		return nil
	}
	return &value
}

func quoteHands(value *float64, scale float64) *float64 {
	if value == nil {
		return nil
	}
	hands := *value / scale
	return &hands
}

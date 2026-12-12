package capability

import (
	"bytes"
	"errors"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
)

func TestResearchToolRequiresDatesAndReturnsExactContinuation(t *testing.T) {
	input := StockResearchReportsInput{StockDisclosuresInput: StockDisclosuresInput{Code: "600519.SH"}}
	packet := StockResearchReports(t.Context(), input)
	if packet.Status != "unavailable" || packet.Errors["window"] == "" {
		t.Fatalf("omitted dates must stop before contacting the source: %+v", packet)
	}
	at := time.Date(2026, 11, 15, 12, 0, 0, 0, market.TradingLocation)
	window, err := reportQueryDates(at, "2026-11-10", "2026-11-13", 0)
	if err != nil || window.StartDate != "2026-11-10" || window.EndDate != "2026-11-13" {
		t.Fatalf("explicit dates = %+v, %v", window, err)
	}
	if got, err := reportQueryDates(at, "", "", 1); err != nil || got.StartDate != "2026-11-15" || got.EndDate != got.StartDate {
		t.Fatalf("explicit duration = %+v, %v", got, err)
	}
	p, query := prepareDisclosures("stock_research_reports", StockDisclosuresInput{Code: "600519.SH", Limit: 1})
	coverage := &queryWindow{Requested: queryDates{window.StartDate, window.EndDate}}
	coverage.Page = &coverage.Requested
	p.Params["window"] = coverage
	page := market.DisclosurePage{Rows: []map[string]any{{"stockCode": "600519", "title": "研报", "publishDate": "2026-11-12"}}, Total: 4, FetchedAt: at}
	packet = disclosurePacket(p, query, page, nil, true)
	if coverage.Actual == nil || coverage.Actual.StartDate != "2026-11-12" || coverage.Rows != 1 || coverage.Complete ||
		coverage.MissingDates != nil || coverage.ContinueWith["page"] != 2 || coverage.ContinueWith["start_date"] != "2026-11-10" {
		t.Fatalf("bad disclosure window: %+v (packet status %q)", coverage, packet.Status)
	}
}

func TestStockDisclosurePacket(t *testing.T) {
	p, in := prepareDisclosures("stock_research_reports", StockDisclosuresInput{Code: "600519.SH", Limit: 2})
	at := time.Date(2026, 11, 15, 7, 51, 2, 0, market.TradingLocation)
	result := market.DisclosurePage{
		Rows: []map[string]any{
			{"stockCode": "600519", "title": "研报", "infoCode": "AP2026111322", "publishDate": "2026-11-13 00:00:00.000", "ratingChange": float64(3), "predictThisYearEps": "0.000", "indvAimPriceT": ""},
			{"stockCode": "000001", "title": "错股不可归给茅台", "publishDate": "2026-11-15 00:00:00.000"},
		},
		Total: 4, FetchedAt: at, Endpoint: "fixture", OutsideWindow: 1,
	}
	packet := disclosurePacket(p, in, result, nil, true)
	raw, err := packet.JSON()
	if err != nil || packet.Status != "partial" || *packet.AsOf != "2026-11-13" || *packet.FetchedAt != "2026-11-15 07:51:02" ||
		!bytes.Contains(raw, []byte(`"code":"sh600519"`)) || !bytes.Contains(raw, []byte(`"next_page":2`)) || len(packet.Data.Gaps) != 2 || packet.Errors["window_rows"] == "" {
		t.Fatalf("unexpected partial packet %s, %v", raw, err)
	}
	if !bytes.Contains(raw, []byte(`"rating_change":3`)) || !bytes.Contains(raw, []byte(`"eps_this_year":"0.000"`)) || !bytes.Contains(raw, []byte(`"target_high":null`)) {
		t.Fatalf("research source fields changed: %s", raw)
	}
	empty := disclosurePacket(p, in, market.DisclosurePage{Rows: []map[string]any{}, FetchedAt: at}, nil, true)
	emptyRaw, err := empty.JSON()
	if err != nil || empty.Status != "empty" || empty.AsOf != nil || empty.FetchedAt == nil || !bytes.Contains(emptyRaw, []byte(`"current_state":[]`)) {
		t.Fatalf("unexpected empty packet: %s, %v", emptyRaw, err)
	}
	outside := disclosurePacket(p, in, market.DisclosurePage{Rows: []map[string]any{}, FetchedAt: at, OutsideWindow: 1}, nil, true)
	if outside.Status != "unavailable" || outside.Data != nil || outside.Errors["window_rows"] == "" {
		t.Fatalf("wrong-date rows appeared empty: %+v", outside)
	}
	failed := disclosurePacket(p, in, market.DisclosurePage{}, errors.New("HTTP 429"), true)
	if failed.Status != "unavailable" || failed.Data != nil || failed.FetchedAt != nil || failed.Errors["eastmoney"] != "HTTP 429" {
		t.Fatalf("unexpected failed packet: %+v", failed)
	}
}

func TestNoticePacketChecksAllLinkedSecurities(t *testing.T) {
	p, in := prepareDisclosures("stock_notices", StockDisclosuresInput{Code: "sz000001"})
	result := market.DisclosurePage{
		Rows: []map[string]any{{
			"codes": []any{map[string]any{"stock_code": "600519"}, map[string]any{"stock_code": "000001"}},
			"title": "共同公告", "art_code": "AN20261113123", "notice_date": "2026-11-13 00:00:00",
		}},
		Total: 1, FetchedAt: time.Now().In(market.TradingLocation),
	}
	packet := disclosurePacket(p, in, result, nil, false)
	if packet.Status != "ok" || *packet.AsOf != "2026-11-13" || packet.Data.CurrentState.([]disclosureRow)[0].Code != "sz000001" {
		t.Fatalf("unexpected notice: %+v", packet)
	}
}

func TestNoticeUnknownDateIsPartial(t *testing.T) {
	p, in := prepareDisclosures("stock_notices", StockDisclosuresInput{Code: "sh600519"})
	result := market.DisclosurePage{
		Rows: []map[string]any{{
			"codes": []any{map[string]any{"stock_code": "600519"}},
			"title": "公告", "notice_date": "无法确认",
		}},
		Total: 1, FetchedAt: time.Now().In(market.TradingLocation),
	}
	packet := disclosurePacket(p, in, result, nil, false)
	if packet.Status != "partial" || packet.AsOf != nil || len(packet.Data.Gaps) != 1 || packet.Errors["published_date"] == "" {
		t.Fatalf("missing date appeared complete: %+v", packet)
	}
}

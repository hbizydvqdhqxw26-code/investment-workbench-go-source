package securitycatalog

import "testing"

func TestFundCodeSuffixUsesSecurityMarket(t *testing.T) {
	for raw, want := range map[string]string{
		"510300": "510300.SH", "159915": "159915.SZ", "184801": "184801.SZ",
		"920001": "920001.BJ", "sh510300": "510300.SH", "159915.SZ": "159915.SZ",
		"": "", "204001": "", "invalid": "",
	} {
		if got := fundCodeToTsCode(raw); got != want {
			t.Errorf("fundCodeToTsCode(%q) = %q, want %q", raw, got, want)
		}
	}
}

// A malformed persisted fund can pass the coarse fund-prefix filter; rejecting
// it during normalization must not panic or hide the remaining valid funds.
func TestAddFundsSkipsUnnormalizableCodes(t *testing.T) {
	rows := AddFunds(nil, []FundBasic{
		{Code: "16000", Name: "short"},
		{Code: "16abc", Name: "nondigit"},
		{Code: "50", Name: "prefix-only"},
		{Code: "510300", Name: "沪深300ETF"},
		{Code: "159915", Name: "创业板ETF"},
		{Code: "510300", Name: "duplicate"},
	}, "funds")
	if len(rows) != 2 {
		t.Fatalf("rows=%+v, want two valid unique funds", rows)
	}
	for i, want := range []struct{ code, market string }{{"510300.SH", "SH"}, {"159915.SZ", "SZ"}} {
		if rows[i].TsCode != want.code || rows[i].Market != want.market || rows[i].Source != "funds" {
			t.Errorf("row %d=%+v, want %s/%s from funds", i, rows[i], want.code, want.market)
		}
	}
}

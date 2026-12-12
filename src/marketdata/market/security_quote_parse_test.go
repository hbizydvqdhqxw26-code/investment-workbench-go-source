package market

import (
	"math"
	"strings"
	"testing"
)

func TestTencentQuoteCapturedValuationFields(t *testing.T) {
	// a-stock-data-pro endpoint: tencent_quote. Captured from
	// https://qt.gtimg.cn/q=sz000001 on 2026-11-24 (source clock 16:15).
	const payload = `v_sz000001="51~平安银行~000001~12.30~12.34~12.28~1675812~826354~849459~12.30~1794~12.29~1408~12.28~1347~12.27~2470~12.26~411~12.31~660~12.32~1908~12.33~548~12.34~4009~12.35~5339~~20261124161500~-0.04~-0.32~12.34~12.16~12.30/1675812/2053290903~1675812~205329~0.86~5.49~~12.34~12.16~1.46~2386.90~2386.93~0.50~13.57~11.11~0.91~-5034~12.25~4.57~5.60~~~0.08~205329.0903~30.3810~247~ A~GP-A~13.88~0.41~4.95~7.81~0.73~12.51~9.74~3.71~7.24~8.74~19405684991~19405918198~-25.30~20.11~19405684991~~~11.91~-0.16~~CNY~0~~12.39~-4356~";`
	quote, err := ParseTencentSecurityQuote(payload)
	if err != nil {
		t.Fatal(err)
	}
	for field, want := range map[string]string{
		"市盈率TTM": "5.49", "振幅": "1.46", "市净率": "0.50", "跌停价": "11.11", "市盈率静": "5.60", "市盈率动": "4.57",
		"换手率": "0.86", "流通市值": "238690000000", "总市值": "238693000000", "涨停价": "13.57", "量比": "0.91",
	} {
		if got := quote.Fields[field]; got != want {
			t.Errorf("%s = %q, want %q", field, got, want)
		}
	}
	row := tencentMarketSnapshotRow(quote)
	for field, want := range map[string]float64{"pe_ttm": 5.49, "amplitude": 1.4586709887, "pb": 0.5, "pe_static": 5.60} {
		if got := msFieldValue(&row, field); got == nil || math.Abs(*got-want) > 1e-9 {
			t.Errorf("snapshot %s = %v, want %v", field, got, want)
		}
	}
	if row.LimitDown == nil || *row.LimitDown != 11.11 || row.Suspended || row.AsOf != "2026-11-24 16:15:00" {
		t.Fatalf("captured snapshot: %+v", row)
	}
}

func TestTencentQuoteW1ObservedFields(t *testing.T) {
	// W1 用户提供的 qt.gtimg.cn 实测字段；只重建解析所需列，不冒充完整抓包。
	for _, tc := range []struct{ code, name, dynamic, static, volume, shares string }{
		{"sh603580", "艾艾精工", "801.96", "175.18", "100", "10000"},
		{"sz000001", "平安银行", "4.57", "5.60", "1675812", "167581200"},
		// 科创板量沿用 tencent_daily_test.go 的来源单位样本。
		{"sh688981", "中芯国际", "", "", "60681953", "60681953"},
		{"sh689009", "九号公司", "", "", "5329091", "5329091"},
	} {
		t.Run(tc.code, func(t *testing.T) {
			parts := make([]string, 54)
			parts[1], parts[2], parts[6] = tc.name, tc.code[2:], tc.volume
			parts[52], parts[53] = tc.dynamic, tc.static
			q, err := ParseTencentSecurityQuote(`v_` + tc.code + `="` + strings.Join(parts, "~") + `";`)
			if err != nil || q.Fields["市盈率静"] != tc.static || q.Fields["市盈率动"] != tc.dynamic || q.Fields["成交的股票数"] != tc.shares {
				t.Fatalf("quote=%+v err=%v", q, err)
			}
			row := tencentMarketSnapshotRow(q)
			if tc.code == "sh603580" && (row.PEStatic == nil || *row.PEStatic != 175.18) {
				t.Fatalf("static PE was replaced by dynamic PE: %+v", row)
			}
			if tc.code == "sh688981" && (row.Volume == nil || *row.Volume != 606819.53) {
				t.Fatalf("STAR volume is not in hands: %+v", row)
			}
		})
	}
}

func TestSecurityQuoteSourceSuspensionWins(t *testing.T) {
	// 新浪 hq 的 33 列协议（W1 实测状态 03）；状态变体保留同一价格载荷。
	const sina = "停牌样本,10,10,10,10,10,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,2026-11-30,15:00:00,03"
	for _, state := range []string{"03", "02", "-1", "00", ""} {
		parts := strings.Split(sina, ",")
		parts[32] = state
		q, err := parseSecurityQuote("sz000001", QuoteProviderSina, strings.Join(parts, ","))
		if err != nil || q.Fields["交易状态"] != state {
			t.Fatalf("sina state=%q: %+v %v", state, q, err)
		}
		row := tencentMarketSnapshotRow(q)
		if row.Suspended != (state != "" && state != "00") || (row.Suspended && (row.ChangePct != nil || row.Amplitude != nil || row.OpenPct != nil)) {
			t.Fatalf("sina state=%q: %+v", state, row)
		}
	}
	for _, state := range []string{"S", "D", "U", "Z", ""} {
		parts := make([]string, 54)
		parts[1], parts[2], parts[3], parts[4], parts[5] = "样本", "000001", "10", "10", "10"
		parts[30], parts[33], parts[34], parts[40] = "20261130090000", "10", "10", state
		q, err := parseSecurityQuote("sz000001", QuoteProviderTencent, strings.Join(parts, "~"))
		if err != nil || q.Fields["交易状态"] != state {
			t.Fatalf("tencent state=%q: %+v %v", state, q, err)
		}
		if row := tencentMarketSnapshotRow(q); row.Suspended != (state != "") {
			t.Fatalf("tencent state=%q: %+v", state, row)
		}
	}
	for _, state := range []string{"00", ""} {
		q := SecurityQuote{Fields: map[string]string{"股票代码": "sz000001", "昨日收盘价": "10", "成交的股票数": "0", "日期": "2026-11-30", "时间": "15:00:00", "交易状态": state}}
		if row := tencentMarketSnapshotRow(q); row.Suspended != (state == "") {
			t.Fatalf("explicit normal must override fallback: state=%q row=%+v", state, row)
		}
	}
}

func TestTencentQuoteCapturedW1Packet(t *testing.T) {
	// qt.gtimg.cn/q=sh603580, 2026-12-01; retained in output/diagnosis-screener-unknown-20261201/tencent-status.txt.
	const payload = `v_sh603580="1~艾艾精工~603580~58.77~59.67~59.85~17558~9370~8188~58.77~5~58.75~9~58.74~2~58.73~55~58.72~34~58.78~1~58.96~1~58.98~1~59.00~6~59.06~19~~20261201161443~-0.90~-1.51~59.98~58.32~58.77/17558/103859794~17558~10386~1.34~203.57~~59.98~58.32~2.78~76.80~76.80~17.09~65.64~53.70~0.49~77~59.15~801.96~175.18~~~0.59~10385.9794~7.0524~12~   A~GP-A~262.82~-7.93~0.14~8.39~3.89~88.55~13.40~-10.32~6.58~-31.53~130673200~130673200~57.89~271.07~130673200~~~268.74~0.07~~CNY~0~___D__F__N~58.71~172~";`
	q, err := ParseTencentSecurityQuote(payload)
	if err != nil {
		t.Fatal(err)
	}
	row := tencentMarketSnapshotRow(q)
	if row.PEStatic == nil || *row.PEStatic != 175.18 || row.PE == nil || *row.PE != 203.57 || row.Volume == nil || *row.Volume != 17558 || row.Suspended {
		t.Fatalf("captured W1 quote: %+v", row)
	}
}

func TestSecurityQuoteCapturedW1Suspension(t *testing.T) {
	// Raw upstream packets retained on 2026-12-01, tencent-status.txt and sina-status.txt.
	const qt = `v_sh603030="1~全筑股份~603030~3.48~3.48~0.00~0~0~0~0.00~0~0.00~0~0.00~0~0.00~0~0.00~0~0.00~0~0.00~0~0.00~0~0.00~0~0.00~0~~20261201161455~0.00~0.00~0.00~0.00~3.48/0/0~0~0~0.00~-21.49~S~0.00~0.00~0.00~45.83~45.83~6.69~3.83~3.13~0.00~0~0.00~-262.47~-15.80~~~1.50~0.0000~0.0000~0~   A~GP-A~17.57~46.84~0.00~-31.12~-9.97~3.48~1.65~79.38~100.00~61.86~1316933520~1316933520~~30.34~1316933520~~~10.48~0.00~~CNY~0~___D__F__N~0.00~0~";`
	q, err := ParseTencentSecurityQuote(qt)
	if err != nil {
		t.Fatal(err)
	}
	if r := tencentMarketSnapshotRow(q); !r.Suspended || r.ChangePct != nil || r.OpenPct != nil || r.Amplitude != nil {
		t.Fatalf("Tencent suspension lost: %+v", r)
	}
	const sina = `全筑股份,0.000,3.480,3.480,0.000,0.000,0.000,0.000,0,0.000,0,0.000,0,0.000,0,0.000,0,0.000,0,0.000,0,0.000,0,0.000,0,0.000,0,0.000,0,0.000,2026-12-01,15:35:55,03,`
	q, err = parseSecurityQuote("sh603030", QuoteProviderSina, sina)
	if err != nil {
		t.Fatal(err)
	}
	if r := tencentMarketSnapshotRow(q); !r.Suspended || r.ChangePct != nil || r.OpenPct != nil || r.Amplitude != nil {
		t.Fatalf("Sina suspension lost: %+v", r)
	}
}

func TestTencentQuoteCapturedSTARVolume(t *testing.T) {
	// Actual 2026-11-30 raw.quotes Tencent packet; stored source volume is shares.
	const raw = `v_sh688981="1~中芯国际~688981~135.68~134.42~133.08~89472585~46151611~43320974~135.67~30~135.66~30~135.65~13~135.64~10~135.63~8~135.68~720~135.69~14~135.70~63~135.71~23~135.72~2~~20261130153057~1.26~0.94~139.98~131.63~135.68/89472585/12111028696~89472585~1211103~4.47~136.09~~139.98~131.63~6.21~2714.41~11617.52~6.72~161.30~107.54~1.34~-731~135.36~119.13~230.47~~~2.06~1211102.8696~889.6809~65572~A RA~GP-A-KCB~10.46~11.58~0.00~4.94~3.07~176.34~91.20~27.47~35.68~7.79~2000593909~8562439270~-80.07~27.40~2000593909~~~19.44~-0.20~~CNY~0~___D__F__NY~135.60~54~100";`
	q, err := ParseTencentSecurityQuote(raw)
	if err != nil {
		t.Fatal(err)
	}
	row := tencentMarketSnapshotRow(q)
	if row.Volume == nil || *row.Volume != 894725.85 || row.Amount == nil || *row.Amount != 12111030000 {
		t.Fatalf("STAR volume multiplied by 100: %+v", row)
	}
}

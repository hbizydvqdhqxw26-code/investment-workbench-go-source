package market

import (
	"context"
	"math"
	"strconv"
	"strings"
	"testing"
)

// Captured 2026-12-01, output/diagnosis-screener-unknown-20261201:
// tencent-status.txt and 603580-direct-valuation.json (RPT_VALUEANALYSIS_DET).
func TestF11CrossSourceStaticPE(t *testing.T) {
	const payload = `v_sh603580="1~艾艾精工~603580~58.77~59.67~59.85~17558~9370~8188~58.77~5~58.75~9~58.74~2~58.73~55~58.72~34~58.78~1~58.96~1~58.98~1~59.00~6~59.06~19~~20261201161443~-0.90~-1.51~59.98~58.32~58.77/17558/103859794~17558~10386~1.34~203.57~~59.98~58.32~2.78~76.80~76.80~17.09~65.64~53.70~0.49~77~59.15~801.96~175.18~~~0.59~10385.9794~7.0524~12~   A~GP-A~262.82~-7.93~0.14~8.39~3.89~88.55~13.40~-10.32~6.58~-31.53~130673200~130673200~57.89~271.07~130673200~~~268.74~0.07~~CNY~0~___D__F__N~58.71~172~";`
	q, err := ParseTencentSecurityQuote(payload)
	if err != nil {
		t.Fatal(err)
	}
	r := tencentMarketSnapshotRow(q)
	const eastmoneyPE = 175.17538022
	if r.PEStatic == nil || math.Abs(*r.PEStatic/eastmoneyPE-1) >= 0.01 {
		t.Fatalf("cross-source PE: %+v", r)
	}
	parts := strings.Split(strings.Split(payload, "\"")[1], "~")
	wrong, err := strconv.ParseFloat(parts[52], 64)
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(wrong/eastmoneyPE-1) <= 3 {
		t.Fatal("parts[52] must differ by >300%")
	}
}
func TestF11STARPhysicalUnits(t *testing.T) {
	const raw = `v_sh688981="1~中芯国际~688981~135.68~134.42~133.08~89472585~46151611~43320974~135.67~30~135.66~30~135.65~13~135.64~10~135.63~8~135.68~720~135.69~14~135.70~63~135.71~23~135.72~2~~20261130153057~1.26~0.94~139.98~131.63~135.68/89472585/12111028696~89472585~1211103~4.47~136.09~~139.98~131.63~6.21~2714.41~11617.52~6.72~161.30~107.54~1.34~-731~135.36~119.13~230.47~~~2.06~1211102.8696~889.6809~65572~A RA~GP-A-KCB~10.46~11.58~0.00~4.94~3.07~176.34~91.20~27.47~35.68~7.79~2000593909~8562439270~-80.07~27.40~2000593909~~~19.44~-0.20~~CNY~0~___D__F__NY~135.60~54~100";`
	q, err := ParseTencentSecurityQuote(raw)
	if err != nil {
		t.Fatal(err)
	}
	r := tencentMarketSnapshotRow(q)
	if r.Amount == nil || r.Volume == nil || r.Low == nil || r.High == nil {
		t.Fatal("missing inputs")
	}
	vwap := *r.Amount / (*r.Volume * 100)
	if vwap < *r.Low*0.95 || vwap > *r.High*1.05 {
		t.Fatalf("VWAP %v", vwap)
	}
}
func TestF11SuspensionFacts(t *testing.T) {
	const sina = `全筑股份,0.000,3.480,3.480,0.000,0.000,0.000,0.000,0,0.000,0,0.000,0,0.000,0,0.000,0,0.000,0,0.000,0,0.000,0,0.000,0,0.000,0,0.000,0,0.000,2026-12-01,15:35:55,03,`
	q, err := parseSecurityQuote("sh603030", QuoteProviderSina, sina)
	if err != nil {
		t.Fatal(err)
	}
	rows := tdxSnapshotRows("2026-11-23", []TDXDailyRow{{Date: "2026-11-23", Market: "sh", Code: "603580", Close: 59.01, PrevClose: 59.01}}, nil)
	rows = append(rows, tencentMarketSnapshotRow(q))
	if len(rows) != 2 {
		t.Fatal("missing suspension")
	}
	for _, r := range rows {
		if !r.Suspended || r.Price == nil || *r.Price <= 0 {
			t.Fatalf("lost suspension/price: %+v", r)
		}
	}
}
func TestF11EastmoneyIndependentValuation(t *testing.T) {
	old := msOnlineGet
	t.Cleanup(func() { msOnlineGet = old })
	for _, values := range []string{`"f9":999,"f115":12.5,"f114":17.5`, `"f9":999,"f115":null,"f114":null`} {
		msOnlineGet = func(context.Context, string) ([]byte, error) {
			return []byte(`{"data":{"diff":[{"f12":"000001","f2":10,` + values + `}]}}`), nil
		}
		rows, err := fetchQuoteChunk(t.Context(), map[string]msUniverseRow{"000001": {code: "000001", market: "sz"}}, []string{"000001"})
		if err != nil {
			t.Fatal(err)
		}
		r := rows["000001"]
		if strings.Contains(values, "null") {
			if r.PE != nil || r.PEStatic != nil {
				t.Fatal("f9 leaked")
			}
		} else if r.PE == nil || *r.PE != 12.5 || r.PEStatic == nil || *r.PEStatic != 17.5 {
			t.Fatalf("mixed PE: %+v", r)
		}
	}
}

package market

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"encoding/csv"
	"io"
	"math"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

const tdxSampleDay = "2026-11-20"

func TestTDXBreadthElevenBinsConserveCounts(t *testing.T) {
	var rows []TDXDailyRow
	for i, close := range []float64{11, 10.8, 10.6, 10.3, 10.1, 10, 9.9, 9.7, 9.4, 9.2, 9} {
		rows = append(rows, TDXDailyRow{Date: tdxSampleDay, Market: "sh", Code: strconv.Itoa(600000 + i), Close: close, PrevClose: 10, Volume: 100})
	}
	got := BreadthFromTDXRows(tdxSampleDay, rows)
	if len(got.BinCounts) != len(msBreadthBinDefs) || got.Up != 5 || got.Flat != 1 || got.Down != 5 || got.Sample != 11 {
		t.Fatalf("breadth=%+v", got)
	}
	for i, count := range got.BinCounts {
		if count != 1 {
			t.Fatalf("bin %s=%d want=1", msBreadthBinDefs[i].key, count)
		}
	}
}

func TestTDXPackageParsesRealSample(t *testing.T) {
	rows, err := parseTDXDailyPackage(tdxSample(t), tdxSampleDay, [3]int{2, 3, 1})
	if err != nil {
		t.Fatal(err)
	}
	wantFile, err := os.Open("testdata/tdx-20261120-tencent.csv")
	if err != nil {
		t.Fatal(err)
	}
	defer wantFile.Close()
	want, err := csv.NewReader(wantFile).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	byCode := make(map[string]TDXDailyRow)
	for _, row := range rows {
		byCode[row.Market+row.Code] = row
	}
	if len(byCode) != 6 {
		t.Fatalf("sample contains %d securities, want 6", len(byCode))
	}
	for _, expected := range want[1:] {
		row := byCode[expected[0]]
		round := func(v float64) float64 { return math.Round(v*100) / 100 }
		for i, got := range []float64{
			row.Close, row.PrevClose, row.AmountYuan, round(row.Close), round(row.PrevClose),
		} {
			value, err := strconv.ParseFloat(expected[i+1], 64)
			if err != nil {
				t.Fatal(err)
			}
			if math.Abs(got-value) > 0.00005 {
				t.Errorf("%s field %s: got %.8f, want %.8f", expected[0], want[0][i+1], got, value)
			}
		}
	}
}

func TestTDXPackageRejectsTruncated(t *testing.T) {
	tests := []struct {
		name, member string
		change       func([]byte) []byte
	}{
		{"missing market", "bj261120.cod", func([]byte) []byte { return nil }},
		{"short code", "sh261120.cod", func(b []byte) []byte { return b[:len(b)-1] }},
		{"short quote", "sh261120.md1", func(b []byte) []byte { return b[:len(b)-1] }},
		{"different counts", "sh261120.md1", func(b []byte) []byte { return b[:512] }},
		{"invalid code", "sh261120.cod", func(b []byte) []byte { b[0] = 'a'; return b }},
		{"duplicate code", "sh261120.cod", func(b []byte) []byte { copy(b[150:156], b[:6]); return b }},
		{"duplicate sequence", "sh261120.cod", func(b []byte) []byte { copy(b[182:184], b[32:34]); return b }},
		{"sequence outside file", "sh261120.cod", func(b []byte) []byte { binary.LittleEndian.PutUint16(b[32:], 99); return b }},
		{"non-finite close", "sh261120.md1", func(b []byte) []byte { binary.LittleEndian.PutUint64(b[36:], math.Float64bits(math.NaN())); return b }},
		{"too few priced", "sh261120.md1", func(b []byte) []byte { clear(b[36:44]); return b }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body := tdxSampleRewrite(t, tt.member, tt.change)
			if _, err := parseTDXDailyPackage(body, tdxSampleDay, [3]int{2, 3, 1}); err == nil {
				t.Fatal("invalid package accepted")
			}
		})
	}

	body := tdxSampleRewrite(t, "", nil)
	if _, err := parseTDXDailyPackage(body, "2022-05-05", [3]int{2, 3, 1}); err != nil {
		t.Fatalf("pre-Beijing package: %v", err)
	}
}

func TestTDXPackageKeepsPricesWhenOptionalFieldsAreInvalid(t *testing.T) {
	name := tdxSampleRewrite(t, "sh261120.cod", func(b []byte) []byte {
		clear(b[40:72])
		return b
	})
	amount := tdxSampleRewrite(t, "sh261120.md1", func(b []byte) []byte {
		binary.LittleEndian.PutUint64(b[72:], math.Float64bits(math.NaN()))
		return b
	})
	for field, body := range map[string][]byte{"name": name, "amount": amount} {
		t.Run(field, func(t *testing.T) {
			rows, err := parseTDXDailyPackage(body, tdxSampleDay, [3]int{2, 3, 1})
			if err != nil || len(rows) != 6 {
				t.Fatalf("valid price rows=%d, err=%v", len(rows), err)
			}
			i := slices.IndexFunc(rows, func(row TDXDailyRow) bool { return row.Market+row.Code == "sh000001" })
			if i < 0 || rows[i].Close <= 0 || rows[i].Volume == 0 {
				t.Fatalf("index price/volume disappeared: %v", rows)
			}
			row := rows[i]
			if field == "name" && row.Name != "" {
				t.Fatalf("invalid name = %q, want empty", row.Name)
			}
			if field == "amount" {
				quotes := QuotesFromTDX(tdxSampleDay, nil, rows, nil)
				if row.TradeAmount() != nil || !strings.Contains(quotes.IndexError, "盘后包指数缺成交额：sh000001") {
					t.Fatalf("amount must stay unknown: row=%+v, issues=%s", row, quotes.IndexError)
				}
			}
		})
	}
}

func TestAShareCodeRule(t *testing.T) {
	for _, tt := range []struct {
		symbol string
		want   bool
	}{
		{"sh600519", true}, {"sh689009", true}, {"sz000001", true}, {"sz301001", true},
		{"bj920000", true}, {"sh000001", false}, {"sz399106", false}, {"sz200002", false},
		{"sh900901", false}, {"sh510300", false}, {"sh113053", false}, {"bj821001", false},
		{"bj430047", true}, {"bj830799", true}, {"bj872808", true},
		{"sh004001", false}, {"sz004001", true},
		{"bj899050", false}, {"sh880001", false}, {"sh60051x", false},
	} {
		if got := tdxAShare(tt.symbol[:2], tt.symbol[2:]); got != tt.want {
			t.Errorf("%s: got %v, want %v", tt.symbol, got, tt.want)
		}
	}
}

func tdxSample(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/tdx-20261120-sample.zip")
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func tdxSampleRewrite(t *testing.T, member string, edit func([]byte) []byte) []byte {
	t.Helper()
	data := tdxSample(t)
	r, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	w := zip.NewWriter(&out)
	for _, f := range r.File {
		name := f.Name
		if member == "" {
			if name[:2] == "bj" {
				continue
			}
			name = name[:2] + "220505" + name[8:]
		}
		src, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(src)
		src.Close()
		if err != nil {
			t.Fatal(err)
		}
		if f.Name == member {
			body = edit(body)
			if body == nil {
				continue
			}
		}
		dst, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = dst.Write(body); err != nil {
			t.Fatal(err)
		}
	}
	if err = w.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// The index and breadth providers both call FetchTDXDailyPackage. Concurrent and
// subsequent requests for the same day must share the same archive.
func TestTDXPackageSharedByBreadthAndIndex(t *testing.T) {
	body := tdxSample(t)
	priced := tdxMinPriced
	tdxMinPriced = [3]int{2, 3, 1}
	var requests atomic.Int32
	restore := UseSourceTransport(tdxTestTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.String() != tdxDailyURL+"20261120.zip" {
			t.Errorf("unexpected archive URL %s", req.URL)
		}
		requests.Add(1)
		return &http.Response{
			StatusCode: http.StatusOK, Header: make(http.Header),
			Body: io.NopCloser(bytes.NewReader(body)),
		}, nil
	}))
	t.Cleanup(func() {
		restore()
		tdxMinPriced = priced
		tdxCacheMu.Lock()
		delete(tdxCache, tdxSampleDay)
		tdxCacheDays = slices.DeleteFunc(tdxCacheDays, func(day string) bool { return day == tdxSampleDay })
		tdxCacheMu.Unlock()
	})
	var wg sync.WaitGroup
	for range 3 {
		wg.Go(func() {
			rows, err := FetchTDXDailyPackage(t.Context(), tdxSampleDay)
			if err != nil || len(rows) != 6 {
				t.Errorf("rows=%d error=%v", len(rows), err)
			}
		})
	}
	wg.Wait()
	if _, err := FetchTDXDailyPackage(t.Context(), tdxSampleDay); err != nil {
		t.Fatal(err)
	}
	if got := requests.Load(); got != 1 {
		t.Fatalf("ZIP downloads = %d, want 1", got)
	}
}

type tdxTestTransport func(*http.Request) (*http.Response, error)

func (f tdxTestTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

// 真实盘后包样本（2026-11-20）：成交量是股（成交额 ÷ 成交量 ≈ 股价），行情行换成手；换手率、市值按当天股本算；缺股本的计入 Warning。
func TestQuotesFromTDXSampleUsesShareCapital(t *testing.T) {
	rows, err := parseTDXDailyPackage(tdxSample(t), "2026-11-20", [3]int{})
	if err != nil {
		t.Fatal(err)
	}
	shares := map[string]ShareCapital{"sh600519": {Float: 1_252_270_215, Total: 1_252_270_215}}
	q := QuotesFromTDX("2026-11-20", rows, rows, shares)
	var moutai *MarketSnapshotRow
	for i := range q.Rows {
		if q.Rows[i].Code == "sh600519" {
			moutai = &q.Rows[i]
		}
	}
	if moutai == nil || q.AsOf != "2026-11-20 15:00:00" || !SnapshotIsPostClose(q.AsOf) {
		t.Fatalf("asOf=%s row=%+v", q.AsOf, moutai)
	}
	if *moutai.Volume != 67229.4 || moutai.Turnover == nil || math.Abs(*moutai.Turnover-6722940.0/1_252_270_215*100) > 1e-9 ||
		math.Abs(*moutai.FloatMV-1485.75*1_252_270_215) > 1 || moutai.Board != "主板" {
		t.Fatalf("moutai: vol=%v turnover=%v floatMV=%v", *moutai.Volume, moutai.Turnover, moutai.FloatMV)
	}
	if q.Warning == "" || !strings.Contains(q.Warning, "股本档案缺") {
		t.Fatalf("other stocks have no share capital in this fixture: warning=%q", q.Warning)
	}
	if len(q.Indices) == 0 || q.Indices[0].Code != "sh000001" || *q.Indices[0].Price != 3533.7929 {
		t.Fatalf("indices=%+v err=%s", q.Indices, q.IndexError)
	}
}

func TestTDXCapturedSuspensionSnapshot(t *testing.T) {
	// Actual TDX rows retained in raw-probe-input.json, sh603580 2026-11-23/24.
	suspended := TDXDailyRow{Date: "2026-11-23", Market: "sh", Code: "603580", Close: 59.01, PrevClose: 59.01}
	rows := tdxSnapshotRows(suspended.Date, []TDXDailyRow{suspended}, nil)
	if len(rows) != 1 {
		t.Fatalf("lost suspended row: %+v", rows)
	}
	row := rows[0]
	if !row.Suspended || row.Open != nil || row.High != nil || row.Low != nil || row.ChangePct != nil || row.OpenPct != nil || row.Amplitude != nil || row.Volume == nil || *row.Volume != 0 {
		t.Fatalf("poisonous suspended quote: %+v", row)
	}
	resumed := TDXDailyRow{Date: "2026-11-24", Market: "sh", Code: "603580", Open: 58.89, High: 64.91, Low: 58.89, Close: 63.83, PrevClose: 59.01, Volume: 5425460, AmountYuan: 342423859}
	rows = tdxSnapshotRows(resumed.Date, []TDXDailyRow{resumed}, nil)
	if len(rows) != 1 || rows[0].Suspended || rows[0].High == nil || *rows[0].High != 64.91 || rows[0].ChangePct == nil || rows[0].Amplitude == nil || rows[0].Volume == nil || *rows[0].Volume != 54254.6 {
		t.Fatalf("resumption lost: %+v", rows)
	}
}

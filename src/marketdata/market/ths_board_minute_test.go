package market

import (
	"context"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/go-resty/resty/v2"
)

// 2026-11-23 公开 886042.TI 回包，保留原回调、日期、昨收和前三个分钟原值。
const nativeTHSConceptMinutes = `quotebridge_v6_time_bk_886042_last({"bk_886042":{"pre":"1795.250","date":"20261123","data":"0930,1758.889,2270319000,40.418,56171724;0931,1753.232,6397110700,38.670,167966190;0932,1755.106,5094630300,39.302,126025160"}})`

const nativeTHSConceptMinuteURL = "https://d.10jqka.com.cn/v6/time/bk_886042/last.js"

func TestTHSBoardMinutesUseNativeIdentityAndPrice(t *testing.T) {
	restore := UseSourceGetter(sourceJSONGet, marketTestTransport(func(req *http.Request) (*http.Response, error) {
		if got := req.URL.String(); got != nativeTHSConceptMinuteURL {
			t.Fatalf("分时 URL = %s", got)
		}
		if got := req.Header.Get("Referer"); got != "https://stockpage.10jqka.com.cn/886042/" {
			t.Fatalf("Referer = %s", got)
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(nativeTHSConceptMinutes)),
		}, nil
	}))
	t.Cleanup(restore)
	series, err := FetchTHSBoardMinutes(context.Background(), " 886042.ti ", 1)
	if err != nil {
		t.Fatal(err)
	}
	if series.Code != "886042.TI" || series.PreClose != 1795.250 || len(series.Rows) != 3 {
		t.Fatalf("分时 = %+v", series)
	}
	for i, want := range []float64{1758.889, 1753.232, 1755.106} {
		row := series.Rows[i]
		if row.Date != "2026-11-23" || row.Time != []string{"09:30", "09:31", "09:32"}[i] ||
			row.Price != want || row.Amount == nil || *row.Amount != []float64{2270319000, 6397110700, 5094630300}[i] || row.Volume == nil || *row.Volume != []float64{561717.24, 1679661.9, 1260251.6}[i] {
			t.Fatalf("第 %d 个原始分钟 = %+v", i, row)
		}
	}
}

func TestTHSBoardMinutesRejectInvalidNativeData(t *testing.T) {
	for _, tc := range []struct {
		name, before, after string
	}{
		{"错误板块", `{"bk_886042":`, `{"bk_881121":`},
		{"无昨收", `"1795.250"`, `"0"`},
		{"错误日期", `"20261123"`, `"20261131"`},
		{"午休时点", "0932,", "1230,"},
		{"错误时点", "0932,", "+932,"},
		{"重复时点", "0932,", "0931,"},
		{"非法价格", "1755.106,", "NaN,"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := strings.Replace(nativeTHSConceptMinutes, tc.before, tc.after, 1)
			if series, err := parseTHSBoardMinutes([]byte(body), "886042.TI", "bk_886042"); err == nil {
				t.Fatalf("接受了无效数据 %+v", series)
			}
		})
	}
	for _, code := range []string{"BK1036", "sh000001", "88112.TI", "88112A.TI"} {
		if _, ok := contract.ParseTHSBoardCode(code); ok {
			t.Errorf("接受了非同花顺板块代码 %q", code)
		}
	}
}

func TestTHSBoardMinutesJSONPOnlyForExactEndpointAndCallback(t *testing.T) {
	for _, tc := range []struct {
		name, endpoint, body string
	}{
		{"错误来源", strings.Replace(nativeTHSConceptMinuteURL, "d.10jqka.com.cn", "other.invalid", 1), nativeTHSConceptMinutes},
		{"错误路径", strings.Replace(nativeTHSConceptMinuteURL, "/last.js", "/20261120.js", 1), nativeTHSConceptMinutes},
		{"错误回调", nativeTHSConceptMinuteURL, strings.Replace(nativeTHSConceptMinutes, "886042", "881121", 1)},
		{"额外脚本", nativeTHSConceptMinuteURL, nativeTHSConceptMinutes + "; doSomethingElse()"},
		{"空回包", nativeTHSConceptMinuteURL, "quotebridge_v6_time_bk_886042_last()"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := resty.NewWithClient(&http.Client{Transport: marketTestTransport(func(*http.Request) (*http.Response, error) {
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(strings.NewReader(tc.body)),
				}, nil
			})})
			endpoint, err := url.Parse(tc.endpoint)
			if err != nil {
				t.Fatal(err)
			}
			if _, _, err := ReadMarketJSON(context.Background(), client, endpoint, ""); err == nil {
				t.Fatal("共享 HTTP 入口接受了未经验证的 JSONP")
			}
		})
	}
}

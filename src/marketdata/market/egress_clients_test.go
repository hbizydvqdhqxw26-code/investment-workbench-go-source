package market

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market/egress"
)

type egressTestTransport func(*http.Request) (*http.Response, error)

func (fn egressTestTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return fn(req)
}

func TestEgressCoversAllOnlineClients(t *testing.T) {
	seen := map[string]int{}
	restore := egress.UseTransport(egressTestTransport(func(req *http.Request) (*http.Response, error) {
		path := req.URL.Path
		if req.URL.Hostname() == "hq.sinajs.cn" {
			path = "/"
		}
		seen[req.URL.Hostname()+path]++
		headers := make(http.Header)
		status := http.StatusForbidden
		if req.Header.Get("X-API-Key") != "" {
			headers.Set("Location", "https://would-follow.invalid/")
			status = http.StatusFound
		}
		return &http.Response{StatusCode: status, Header: headers, Body: io.NopCloser(strings.NewReader(""))}, nil
	}))
	t.Cleanup(restore)
	refuse := egressTestTransport(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("test forbids direct requests")
	})
	oldDefault := http.DefaultTransport
	http.DefaultTransport = refuse
	t.Cleanup(func() { http.DefaultTransport = oldDefault })
	oldMarket := marketSourceClient.GetClient().Transport
	route := oldMarket.(eastmoneyTransport)
	route.direct = refuse
	marketSourceClient.SetTransport(route)
	t.Cleanup(func() { marketSourceClient.SetTransport(oldMarket) })
	t.Setenv("FUYAO_API_KEY", "test-placeholder")

	ctx := t.Context()
	_, _ = FetchFuyaoSnapshot(ctx)
	_, _ = fetchFuyaoTradingCalendarLive(ctx, "test-placeholder")
	_, _ = FetchFuyaoAdjustmentEvents(ctx, "sh600519", time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC))
	ReadSecurityQuotes(ctx, nil, []string{"sh600519", "gb_aapl"})
	for _, url := range []string{fuyaoSnapshotEndpoint, fuyaoTradingCalendarURL, fuyaoAdjustmentURL, TencentSecurityQuoteURL, SinaSecurityQuoteURL} {
		hostPath, _, _ := strings.Cut(strings.TrimPrefix(url, "https://"), "?")
		if seen[hostPath] == 0 {
			t.Errorf("%s bypassed shared egress", hostPath)
		}
	}
	if seen["would-follow.invalid/"] != 0 {
		t.Fatal("a keyed request followed a redirect")
	}
}

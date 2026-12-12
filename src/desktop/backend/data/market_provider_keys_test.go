package data

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
)

func TestSaveAndClearMarketProviderKeyProbeBeforeSave(t *testing.T) {
	file := filepath.Join(t.TempDir(), "market-api-keys.json")
	market.ConfigureProviderKeysFile(file)
	t.Cleanup(func() { market.ConfigureProviderKeysFile("") })
	t.Setenv("FUYAO_API_KEY", "")
	t.Setenv("TICKFLOW_API_KEY", "")

	oldProbe := marketProviderKeyProbeFunc
	t.Cleanup(func() { marketProviderKeyProbeFunc = oldProbe })

	// 1. Invalid key must NOT be saved.
	marketProviderKeyProbeFunc = func(_ context.Context, provider, key string) (string, error) {
		return "invalid", fmt.Errorf("扶摇 API Key 无效（HTTP 401），未保存")
	}
	bad := SaveMarketProviderKey(context.Background(), "fuyao", "fy_bad_key_1234")
	if bad.Ok || bad.Reason != "invalid" || bad.Status.Configured {
		t.Fatalf("invalid key should be rejected without saving: %+v", bad)
	}

	// 2. Valid key succeeds, saves masked status, and persists.
	marketProviderKeyProbeFunc = func(_ context.Context, provider, key string) (string, error) {
		if provider != "fuyao" || key != "fy_valid_key_9876" {
			t.Fatalf("unexpected probe input %s %q", provider, key)
		}
		return "", nil
	}
	good := SaveMarketProviderKey(context.Background(), "fuyao", "  fy_valid_key_9876  ")
	if !good.Ok || !good.Status.Configured || good.Status.Source != "local" || !good.Status.HasLocal ||
		good.Status.Masked != "fy_v••••9876" {
		t.Fatalf("valid key save failed: %+v", good)
	}
	if market.ProviderAPIKey(market.ProviderKeyFuyao) != "fy_valid_key_9876" {
		t.Fatalf("saved key did not activate immediately")
	}

	// 3. Clearing local key restores fallback state.
	t.Setenv("FUYAO_API_KEY", "env_fallback_5566")
	cleared := ClearMarketProviderKey("fuyao")
	if !cleared.Ok || cleared.Status.HasLocal || !cleared.Status.HasEnv || cleared.Status.Source != "env" {
		t.Fatalf("clear should fall back to env: %+v", cleared)
	}
}

func TestProbeMarketProviderKeyWithClientContracts(t *testing.T) {
	fuyaoOK := newMarketProviderProbeClient(onlineProviderTestTransport(func(req *http.Request) (int, string) {
		if req.URL.Path != "/api/a-share/calendar/trading-days" || req.Header.Get("X-API-Key") != "fy-key" {
			t.Fatalf("unexpected fuyao probe request: %s header=%q", req.URL, req.Header.Get("X-API-Key"))
		}
		return http.StatusOK, `{"code":0,"data":{"item":[{"date":"20261120","date_ms":1795104000000}]}}`
	}))
	if reason, err := probeMarketProviderKeyWithClient(context.Background(), fuyaoOK, "fuyao", "fy-key"); err != nil || reason != "" {
		t.Fatalf("fuyao probe should succeed: reason=%q err=%v", reason, err)
	}

	fuyao401 := newMarketProviderProbeClient(onlineProviderTestTransport(func(*http.Request) (int, string) {
		return http.StatusUnauthorized, `{"code":401,"message":"invalid key"}`
	}))
	if reason, err := probeMarketProviderKeyWithClient(context.Background(), fuyao401, "fuyao", "bad"); err == nil || reason != "invalid" {
		t.Fatalf("fuyao 401 should fail as invalid: reason=%q err=%v", reason, err)
	}

	tfOK := newMarketProviderProbeClient(onlineProviderTestTransport(func(req *http.Request) (int, string) {
		if req.URL.Host != "api.tickflow.org" || req.Header.Get("X-API-Key") != "tf-key" {
			t.Fatalf("unexpected tickflow probe request: %s", req.URL)
		}
		return http.StatusOK, `{"data":{"000001.SH":{"timestamp":[1795104000000],"open":[3580],"high":[3590],"low":[3550],"close":[3577],"volume":[100]}}}`
	}))
	if reason, err := probeMarketProviderKeyWithClient(context.Background(), tfOK, "tickflow", "tf-key"); err != nil || reason != "" {
		t.Fatalf("tickflow probe should succeed: reason=%q err=%v", reason, err)
	}
}

type onlineProviderTestTransport func(*http.Request) (int, string)

func (f onlineProviderTestTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	status, body := f(req)
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
}

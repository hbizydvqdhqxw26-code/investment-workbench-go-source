//go:build live

package tdx

import (
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market/egress"
	"os"
	"strings"
	"testing"

	gotdx "github.com/bensema/gotdx"
)

func TestTDXPhysicalEgressLive(t *testing.T) {
	if os.Getenv("WB_LIVE_EGRESS_TEST") != "1" {
		t.Skip("set WB_LIVE_EGRESS_TEST=1 to run live physical TDX egress verification")
	}
	dialer, err := egress.PhysicalDialer()
	if err != nil {
		t.Fatalf("physical dialer: %v", err)
	}
	physical := usesPhysicalTDXRoute()
	t.Logf("physical local=%v usesPhysicalTDX=%v", dialer.LocalAddr, physical)

	// Clear cache to force fresh physical probe.
	tdxProbeMu.Lock()
	delete(tdxProbeCache, "live-main")
	delete(tdxProbeCache, "live-macEx")
	tdxProbeMu.Unlock()

	addr, pool, viaPhysical := reachableAddressesWithRoute("live-main", gotdx.MainHosts())
	t.Logf("main probe: addr=%s pool=%d viaPhysical=%v", addr, len(pool), viaPhysical)
	if physical && !viaPhysical {
		t.Fatalf("expected viaPhysical=true while the physical route is active")
	}

	dialAddr, dialPool := tdxBindDialAddresses(addr, pool, viaPhysical)
	if viaPhysical && !strings.HasPrefix(dialAddr, "127.0.0.1:") {
		t.Fatalf("expected loopback bridge address under TUN, got %q", dialAddr)
	}
	client := gotdx.New(ClientOptions(dialAddr, dialPool)...)
	if _, err := client.Connect(); err != nil {
		t.Fatalf("TDX main Connect via %s (real %s) failed: %v", dialAddr, addr, err)
	}
	defer client.Disconnect()
	cnt, err := client.GetSecurityCount(0)
	if err != nil || cnt == nil || cnt.Count == 0 {
		t.Fatalf("TDX GetSecurityCount(SZ) failed: cnt=%+v err=%v", cnt, err)
	}
	t.Logf("TDX main SZ security count=%d via physical NIC (real %s)", cnt.Count, addr)

	exAddr, exPool, exVia := reachableAddressesWithRoute("live-ex", gotdx.ExHosts())
	t.Logf("ex probe: addr=%s pool=%d viaPhysical=%v", exAddr, len(exPool), exVia)
	exDialAddr, exDialPool := tdxBindDialAddresses(exAddr, exPool, exVia)
	exOpts := []gotdx.Option{
		gotdx.WithTimeoutSec(TimeoutSec()),
		gotdx.WithExTCPAddress(exDialAddr),
		gotdx.WithExTCPAddressPool(exDialPool...),
	}
	exClient := gotdx.NewMACEx(exOpts...)
	defer exClient.Disconnect()
	exCnt, err := exClient.ExCount()
	if err != nil || exCnt == 0 {
		t.Fatalf("TDX ex ExCount via %s (real %s) failed: cnt=%d err=%v", exDialAddr, exAddr, exCnt, err)
	}
	t.Logf("TDX ex ExCount=%d via physical NIC (real %s)", exCnt, exAddr)
}

//go:build !windows

package tdx

import (
	"time"

	gotdx "github.com/bensema/gotdx"
)

const tdxMaxReachableHosts = 8

func usesPhysicalTDXRoute() bool { return false }

func tdxProbeHosts(hosts []gotdx.HostInfo, timeout time.Duration) ([]gotdx.HostProbeResult, bool) {
	return gotdx.ProbeHosts(hosts, timeout), false
}

func tdxBindDialAddresses(addr string, pool []string, _ bool) (string, []string) {
	return addr, pool
}

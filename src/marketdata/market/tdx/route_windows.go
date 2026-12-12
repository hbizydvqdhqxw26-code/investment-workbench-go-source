//go:build windows

package tdx

import (
	"context"
	"io"
	"net"
	"sort"
	"sync"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market/egress"

	gotdx "github.com/bensema/gotdx"
)

const tdxMaxReachableHosts = 8

func usesPhysicalTDXRoute() bool { return egress.PhysicalRouteActive() }

func isPhysicalTDXTarget(addr string) bool {
	host, port, err := net.SplitHostPort(addr)
	if err != nil || port == "" {
		return false
	}
	ip := net.ParseIP(host).To4()
	return ip != nil && ip.IsGlobalUnicast() && !ip.IsPrivate() && !egress.IsFakeIP(ip)
}

func tdxProbeHosts(hosts []gotdx.HostInfo, timeout time.Duration) ([]gotdx.HostProbeResult, bool) {
	if !usesPhysicalTDXRoute() {
		return gotdx.ProbeHosts(hosts, timeout), false
	}
	hasRemote := false
	for _, h := range hosts {
		if isPhysicalTDXTarget(h.Address()) {
			hasRemote = true
			break
		}
	}
	if !hasRemote {
		return gotdx.ProbeHosts(hosts, timeout), false
	}
	dialer, err := egress.PhysicalDialer()
	if err != nil {
		return gotdx.ProbeHosts(hosts, timeout), false
	}
	return probeTDXHostsWithDial(hosts, timeout, func(ctx context.Context, addr string) (net.Conn, error) {
		return dialer.DialContext(ctx, "tcp4", addr)
	}), true
}

func probeTDXHostsWithDial(hosts []gotdx.HostInfo, timeout time.Duration, dial func(ctx context.Context, addr string) (net.Conn, error)) []gotdx.HostProbeResult {
	results := make([]gotdx.HostProbeResult, len(hosts))
	var wg sync.WaitGroup
	for i, h := range hosts {
		addr := h.Address()
		results[i] = gotdx.HostProbeResult{Name: h.Name, IP: h.IP, Port: h.Port, Address: addr}
		wg.Go(func() {
			ctx, cancel := context.WithTimeout(context.Background(), timeout)
			defer cancel()
			start := time.Now()
			conn, err := dial(ctx, addr)
			if err != nil {
				results[i].Error = err.Error()
				return
			}
			_ = conn.Close()
			results[i].Reachable = true
			results[i].Latency = time.Since(start)
		})
	}
	wg.Wait()
	sort.Slice(results, func(i, j int) bool {
		if results[i].Reachable != results[j].Reachable {
			return results[i].Reachable
		}
		if results[i].Reachable && results[i].Latency != results[j].Latency {
			return results[i].Latency < results[j].Latency
		}
		return results[i].Address < results[j].Address
	})
	return results
}

type tdxPhysicalBridge struct {
	mu        sync.Mutex
	listeners map[string]net.Listener
	dial      func(ctx context.Context, realAddr string) (net.Conn, error)
}

func newTDXPhysicalBridge(dial func(ctx context.Context, realAddr string) (net.Conn, error)) *tdxPhysicalBridge {
	return &tdxPhysicalBridge{
		listeners: map[string]net.Listener{},
		dial:      dial,
	}
}

func dialPhysicalTDX(ctx context.Context, realAddr string) (net.Conn, error) {
	dialer, err := egress.PhysicalDialer()
	if err != nil {
		return nil, err
	}
	return dialer.DialContext(ctx, "tcp4", realAddr)
}

var sharedTDXBridge = newTDXPhysicalBridge(dialPhysicalTDX)

func (b *tdxPhysicalBridge) Endpoint(realAddr string) (string, error) {
	if !isPhysicalTDXTarget(realAddr) {
		return realAddr, nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if ln, ok := b.listeners[realAddr]; ok {
		return ln.Addr().String(), nil
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	b.listeners[realAddr] = ln
	go b.serve(ln, realAddr)
	return ln.Addr().String(), nil
}

func (b *tdxPhysicalBridge) Close() {
	b.mu.Lock()
	listeners := b.listeners
	b.listeners = map[string]net.Listener{}
	b.mu.Unlock()
	for _, ln := range listeners {
		_ = ln.Close()
	}
}

func (b *tdxPhysicalBridge) serve(ln net.Listener, realAddr string) {
	for {
		local, err := ln.Accept()
		if err != nil {
			return
		}
		go b.forward(local, realAddr)
	}
}

func (b *tdxPhysicalBridge) forward(local net.Conn, realAddr string) {
	defer func() { _ = local.Close() }()
	dialCtx, cancel := context.WithTimeout(context.Background(), time.Duration(TimeoutSec())*time.Second)
	remote, err := b.dial(dialCtx, realAddr)
	cancel()
	if err != nil {
		return
	}
	defer func() { _ = remote.Close() }()

	// TDX binary RPC is framed request/response without TCP half-close; closing
	// both ends as soon as either side finishes prevents stalled remote sockets
	// from leaking goroutines when gotdx times out and closes the local conn.
	var closeBoth sync.Once
	teardown := func() {
		closeBoth.Do(func() {
			_ = local.Close()
			_ = remote.Close()
		})
	}
	done := make(chan struct{}, 1)
	go func() {
		_, _ = io.Copy(remote, local)
		teardown()
		done <- struct{}{}
	}()
	_, _ = io.Copy(local, remote)
	teardown()
	<-done
}

func tdxBindDialAddresses(addr string, pool []string, viaPhysical bool) (string, []string) {
	if !viaPhysical {
		return addr, pool
	}
	mapped := func(raw string) string {
		if raw == "" {
			return ""
		}
		local, err := sharedTDXBridge.Endpoint(raw)
		if err != nil {
			return raw
		}
		return local
	}
	outAddr := mapped(addr)
	if len(pool) == 0 {
		return outAddr, nil
	}
	outPool := make([]string, 0, len(pool))
	for _, item := range pool {
		outPool = append(outPool, mapped(item))
	}
	return outAddr, outPool
}

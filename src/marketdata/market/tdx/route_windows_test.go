//go:build windows

package tdx

import (
	"context"
	"errors"
	"io"
	"net"
	"sync/atomic"
	"testing"
	"time"

	gotdx "github.com/bensema/gotdx"
)

func TestIsPhysicalTDXTarget(t *testing.T) {
	cases := []struct {
		addr string
		want bool
	}{
		{"124.71.9.153:7709", true},
		{"118.89.69.202:7727", true},
		{"127.0.0.1:7709", false},
		{"192.168.3.24:7709", false},
		{"10.0.0.1:7709", false},
		{"198.18.0.1:7709", false},
		{"198.19.1.2:7709", false},
		{"[::1]:7709", false},
		{"localhost:7709", false},
		{"invalid", false},
	}
	for _, tc := range cases {
		if got := isPhysicalTDXTarget(tc.addr); got != tc.want {
			t.Errorf("isPhysicalTDXTarget(%q) = %v, want %v", tc.addr, got, tc.want)
		}
	}
}

func TestProbeTDXHostsWithDialSortsByLatency(t *testing.T) {
	hosts := []gotdx.HostInfo{
		{Name: "slow", IP: "124.71.9.153", Port: 7709},
		{Name: "dead", IP: "124.71.9.154", Port: 7709},
		{Name: "fast", IP: "124.71.9.155", Port: 7709},
	}
	results := probeTDXHostsWithDial(hosts, 500*time.Millisecond, func(_ context.Context, addr string) (net.Conn, error) {
		switch addr {
		case "124.71.9.153:7709":
			time.Sleep(40 * time.Millisecond)
			c1, c2 := net.Pipe()
			_ = c2.Close()
			return c1, nil
		case "124.71.9.155:7709":
			time.Sleep(5 * time.Millisecond)
			c1, c2 := net.Pipe()
			_ = c2.Close()
			return c1, nil
		default:
			return nil, errors.New("unreachable")
		}
	})
	if len(results) != 3 {
		t.Fatalf("len(results) = %d, want 3", len(results))
	}
	if !results[0].Reachable || results[0].Address != "124.71.9.155:7709" {
		t.Fatalf("fastest host = %+v, want 124.71.9.155:7709", results[0])
	}
	if !results[1].Reachable || results[1].Address != "124.71.9.153:7709" {
		t.Fatalf("second host = %+v, want 124.71.9.153:7709", results[1])
	}
	if results[2].Reachable || results[2].Address != "124.71.9.154:7709" {
		t.Fatalf("dead host = %+v, want unreachable 124.71.9.154:7709", results[2])
	}
}

func TestTDXPhysicalBridgeForwardsAndReusesListener(t *testing.T) {
	echoLn, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer echoLn.Close()
	go func() {
		for {
			conn, err := echoLn.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				_, _ = io.Copy(c, c)
			}(conn)
		}
	}()

	var dialed atomic.Int32
	bridge := newTDXPhysicalBridge(func(ctx context.Context, realAddr string) (net.Conn, error) {
		if realAddr != "124.71.9.153:7709" {
			return nil, errors.New("unexpected realAddr: " + realAddr)
		}
		dialed.Add(1)
		var d net.Dialer
		return d.DialContext(ctx, "tcp4", echoLn.Addr().String())
	})
	defer bridge.Close()

	// Loopback addresses are never wrapped.
	if same, err := bridge.Endpoint("127.0.0.1:7709"); err != nil || same != "127.0.0.1:7709" {
		t.Fatalf("loopback endpoint = %q err=%v, want unchanged", same, err)
	}

	ep1, err := bridge.Endpoint("124.71.9.153:7709")
	if err != nil {
		t.Fatal(err)
	}
	ep2, err := bridge.Endpoint("124.71.9.153:7709")
	if err != nil || ep1 != ep2 {
		t.Fatalf("expected reused listener: ep1=%q ep2=%q err=%v", ep1, ep2, err)
	}

	conn, err := net.DialTimeout("tcp4", ep1, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	const payload = "tdx-physical-bridge-ok"
	if _, err := conn.Write([]byte(payload)); err != nil {
		t.Fatal(err)
	}
	got := make([]byte, len(payload))
	if _, err := io.ReadFull(conn, got); err != nil {
		t.Fatal(err)
	}
	if string(got) != payload {
		t.Fatalf("echoed payload = %q, want %q", string(got), payload)
	}
	if dialed.Load() != 1 {
		t.Fatalf("dialed count = %d, want 1", dialed.Load())
	}
}

func TestTDXPhysicalBridgeClosesHungRemoteWhenClientDisconnects(t *testing.T) {
	stalledLn, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer stalledLn.Close()

	remoteClosed := make(chan struct{}, 1)
	go func() {
		conn, err := stalledLn.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		// Never write a response; wait until the bridge tears down our socket.
		_, _ = io.Copy(io.Discard, conn)
		remoteClosed <- struct{}{}
	}()

	bridge := newTDXPhysicalBridge(func(ctx context.Context, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "tcp4", stalledLn.Addr().String())
	})
	defer bridge.Close()

	ep, err := bridge.Endpoint("124.71.9.153:7709")
	if err != nil {
		t.Fatal(err)
	}
	client, err := net.DialTimeout("tcp4", ep, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Write([]byte("ping")); err != nil {
		t.Fatal(err)
	}
	// Simulate gotdx request timeout closing the local connection while remote hangs.
	_ = client.Close()

	select {
	case <-remoteClosed:
	case <-time.After(time.Second):
		t.Fatal("bridge leaked stalled remote connection after local client disconnected")
	}
}

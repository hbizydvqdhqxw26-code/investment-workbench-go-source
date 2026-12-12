package egress

import (
	"encoding/binary"
	"net"
	"syscall"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestMarketInterfaceNetworkOrder(t *testing.T) {
	for _, tc := range []struct {
		index uint32
		want  uint32
	}{{1, 0x01000000}, {7, 0x07000000}, {256, 0x00010000}, {0x12345678, 0x78563412}} {
		got := uint32(marketInterfaceNetworkOrder(tc.index))
		if got != tc.want {
			t.Fatalf("index=%x socket value=%x want=%x", tc.index, got, tc.want)
		}
		var wire [4]byte
		binary.NativeEndian.PutUint32(wire[:], got)
		if binary.BigEndian.Uint32(wire[:]) != tc.index {
			t.Fatal("socket memory is not network byte order")
		}
	}
	dialer := physicalMarketDialer(net.ParseIP("192.168.10.4"), 7)
	if !dialer.LocalAddr.(*net.TCPAddr).IP.Equal(net.ParseIP("192.168.10.4")) || dialer.Control == nil {
		t.Fatal("dialer lost physical address or interface control")
	}
	if err := dialer.Control("tcp6", "[::1]:443", nil); err == nil {
		t.Fatal("IPv6 must never silently escape the IPv4 interface")
	}
}

func marketAdapterFixture(index, metric uint32, ip string) *windows.IpAdapterAddresses {
	socket := func(value string) windows.SocketAddress {
		storage := new(syscall.RawSockaddrAny)
		raw := (*windows.RawSockaddrInet4)(unsafe.Pointer(storage))
		raw.Family = windows.AF_INET
		copy(raw.Addr[:], net.ParseIP(value).To4())
		return windows.SocketAddress{Sockaddr: storage, SockaddrLength: int32(unsafe.Sizeof(*raw))}
	}
	return &windows.IpAdapterAddresses{IfIndex: index, Ipv4Metric: metric, OperStatus: windows.IfOperStatusUp, IfType: windows.IF_TYPE_ETHERNET_CSMACD,
		FirstUnicastAddress: &windows.IpAdapterUnicastAddress{DadState: windows.IpDadStatePreferred, Address: socket(ip)},
		FirstGatewayAddress: &windows.IpAdapterGatewayAddress{Address: socket("192.168.10.1")}}
}

func TestSelectPhysicalMarketIPv4(t *testing.T) {
	ethernet := marketAdapterFixture(7, 25, "192.168.10.4")
	wifi := marketAdapterFixture(12, 15, "10.1.2.3")
	wifi.IfType = windows.IF_TYPE_IEEE80211
	tun := marketAdapterFixture(23, 0, "198.18.0.1")
	ethernet.Next = wifi
	wifi.Next = tun
	hardware := func(index uint32) bool { return index != 23 }
	ip, index := selectPhysicalMarketIPv4(ethernet, hardware)
	if index != 12 || ip.String() != "10.1.2.3" {
		t.Fatalf("selected %s/%d", ip, index)
	}
	wifi.FirstUnicastAddress.DadState = windows.IpDadStateTentative
	ip, index = selectPhysicalMarketIPv4(ethernet, hardware)
	if index != 7 || ip.String() != "192.168.10.4" {
		t.Fatalf("selected non-preferred address %s/%d", ip, index)
	}
	ethernet.FirstGatewayAddress = nil
	if ip, _ = selectPhysicalMarketIPv4(ethernet, hardware); ip != nil {
		t.Fatal("adapter without gateway accepted")
	}
	wifi.FirstUnicastAddress.DadState = windows.IpDadStatePreferred
	wifi.OperStatus = windows.IfOperStatusDown
	if ip, _ = selectPhysicalMarketIPv4(ethernet, hardware); ip != nil {
		t.Fatal("down adapter accepted")
	}
}

func TestWindowsMarketTUNDetection(t *testing.T) {
	physical := marketAdapterFixture(7, 25, "192.168.10.4")
	virtual := marketAdapterFixture(23, 0, "198.19.0.1")
	physical.Next = virtual
	hardware := func(index uint32) bool { return index == 7 }
	if !windowsMarketTUNPresent(physical, nil, hardware) {
		t.Fatal("Fake-IP on active virtual adapter missed")
	}
	virtual.OperStatus = windows.IfOperStatusDown
	if windowsMarketTUNPresent(physical, nil, hardware) {
		t.Fatal("down TUN detected")
	}
	virtual = marketAdapterFixture(23, 1, "10.8.0.2")
	physical.Next = virtual
	routes := []windows.MibIpForwardRow2{
		{InterfaceIndex: 7, Metric: 5, DestinationPrefix: windows.IpAddressPrefix{Prefix: windows.RawSockaddrInet{Family: windows.AF_INET}}},
		{InterfaceIndex: 23, Metric: 0, DestinationPrefix: windows.IpAddressPrefix{Prefix: windows.RawSockaddrInet{Family: windows.AF_INET}}},
	}
	if !windowsMarketTUNPresent(physical, routes, hardware) {
		t.Fatal("lower-cost virtual default missed")
	}
	routes[1].Metric = 100
	if windowsMarketTUNPresent(physical, routes, hardware) {
		t.Fatal("higher-cost virtual route treated as interception")
	}
	routes[1].Metric = 29 // total cost 30, tied with physical
	if windowsMarketTUNPresent(physical, routes, hardware) {
		t.Fatal("equal-cost virtual route treated as preferred")
	}
	routes[1].Metric = 0
	routes[1].DestinationPrefix.PrefixLength = 24
	if windowsMarketTUNPresent(physical, routes, hardware) {
		t.Fatal("non-default virtual route detected")
	}
	if windowsMarketTUNPresent(physical, nil, hardware) {
		t.Fatal("ordinary Ethernet falsely detected")
	}
}

package egress

import (
	"context"
	"encoding/binary"
	"fmt"
	"net"
	"net/http"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// IP_UNICAST_IF from Windows ws2ipdef.h. x/sys/windows v0.48.0 does not
// export this constant. Unlike IPV6_UNICAST_IF, its value is network byte order.
const marketIPUnicastIF = 31

func marketInterfaceNetworkOrder(index uint32) int {
	var b [4]byte
	binary.BigEndian.PutUint32(b[:], index)
	return int(binary.NativeEndian.Uint32(b[:]))
}

func physicalMarketDialer(ip net.IP, index uint32) *net.Dialer {
	return &net.Dialer{
		LocalAddr: &net.TCPAddr{IP: ip}, Timeout: marketDialTimeout, KeepAlive: marketKeepAlive,
		Control: func(network, _ string, raw syscall.RawConn) error {
			if network != "tcp4" {
				return fmt.Errorf("物理行情出口仅支持 IPv4")
			}
			var optionErr error
			if err := raw.Control(func(fd uintptr) {
				optionErr = windows.SetsockoptInt(windows.Handle(fd), windows.IPPROTO_IP, marketIPUnicastIF, marketInterfaceNetworkOrder(index))
			}); err != nil {
				return err
			}
			return optionErr
		},
	}
}

// DialPhysical 经当前物理网卡拨号（通达信 TCP 行情在 TUN 下走它）。
// PhysicalRouteActive 报告国内源当前是否应走物理网卡（供通达信等非 HTTP 行情连接与 HTTP 出口同判）。
func PhysicalRouteActive() bool { return physicalMarketHTTPClient != nil && physicalRouteAllowed("") }

// IsFakeIP 报告 ip 是否为 TUN 代理分配的假地址。
func IsFakeIP(ip net.IP) bool { return isMarketFakeIP(ip) }

// PhysicalDialer 返回绑定物理网卡的拨号器（供通达信等非 HTTP 行情连接绕开 TUN）；没有可用物理网卡时返回错误。
func PhysicalDialer() (*net.Dialer, error) {
	ip, index, err := physicalMarketIPv4()
	if err != nil {
		return nil, err
	}
	return physicalMarketDialer(ip, index), nil
}

func newPhysicalMarketTransport(shared *http.Transport) *http.Transport {
	transport := shared.Clone()
	transport.Proxy = nil
	dns := newPhysicalDNSResolver()
	transport.DialContext = func(ctx context.Context, _, addr string) (net.Conn, error) {
		ip, index, err := physicalMarketIPv4()
		if err != nil {
			return nil, err
		}
		// Both DoH and the destination use the same current physical interface,
		// including after DHCP renewals or switching between Ethernet and Wi-Fi.
		return dialPhysicalMarket(ctx, addr, physicalMarketDialer(ip, index).DialContext, dns)
	}
	return transport
}

func physicalMarketIPv4() (net.IP, uint32, error) {
	first, err := marketWindowsAdapters()
	if err != nil {
		return nil, 0, err
	}
	ip, index := selectPhysicalMarketIPv4(first, marketHardwareInterface)
	if ip == nil {
		return nil, 0, fmt.Errorf("未找到有默认网关的物理 IPv4 网卡")
	}
	return ip, index, nil
}

func marketWindowsAdapters() (*windows.IpAdapterAddresses, error) {
	const flags = windows.GAA_FLAG_INCLUDE_GATEWAYS | windows.GAA_FLAG_SKIP_ANYCAST |
		windows.GAA_FLAG_SKIP_MULTICAST | windows.GAA_FLAG_SKIP_DNS_SERVER
	size := uint32(15 * 1024)
	for attempt := 0; attempt < 3; attempt++ {
		if size == 0 || size > 4*1024*1024 {
			return nil, fmt.Errorf("Windows 网卡列表大小超限")
		}
		buffer := make([]byte, size)
		first := (*windows.IpAdapterAddresses)(unsafe.Pointer(&buffer[0]))
		switch err := windows.GetAdaptersAddresses(windows.AF_INET, flags, 0, first, &size); err {
		case windows.ERROR_BUFFER_OVERFLOW:
			continue
		case nil:
			return first, nil
		default:
			return nil, fmt.Errorf("查询 Windows 网卡地址: %w", err)
		}
	}
	return nil, fmt.Errorf("Windows 网卡列表正在变化")
}

func marketHardwareInterface(index uint32) bool {
	const hardwareInterface = 1 << 0 // MIB_IF_ROW2.InterfaceAndOperStatusFlags.HardwareInterface
	row := windows.MibIfRow2{InterfaceIndex: index}
	return windows.GetIfEntry2Ex(windows.MibIfEntryNormalWithoutStatistics, &row) == nil &&
		row.InterfaceAndOperStatusFlags&hardwareInterface != 0
}

func selectPhysicalMarketIPv4(first *windows.IpAdapterAddresses, hardware func(uint32) bool) (net.IP, uint32) {
	var selected net.IP
	var index, metric uint32
	for a := first; a != nil; a = a.Next {
		if a.IfIndex == 0 || a.OperStatus != windows.IfOperStatusUp ||
			(a.IfType != windows.IF_TYPE_ETHERNET_CSMACD && a.IfType != windows.IF_TYPE_IEEE80211) ||
			(selected != nil && a.Ipv4Metric >= metric) ||
			!hasMarketIPv4Gateway(a.FirstGatewayAddress) || !hardware(a.IfIndex) {
			continue
		}
		for addr := a.FirstUnicastAddress; addr != nil; addr = addr.Next {
			if ip := addr.Address.IP().To4(); addr.DadState == windows.IpDadStatePreferred && ip.IsGlobalUnicast() && !isMarketFakeIP(ip) {
				selected, index, metric = append(net.IP(nil), ip...), a.IfIndex, a.Ipv4Metric
				break
			}
		}
	}
	return selected, index
}

func hasMarketIPv4Gateway(gateway *windows.IpAdapterGatewayAddress) bool {
	for ; gateway != nil; gateway = gateway.Next {
		if ip := gateway.Address.IP().To4(); ip.IsGlobalUnicast() {
			return true
		}
	}
	return false
}

var marketTUNCache struct {
	sync.Mutex
	until   time.Time
	present bool
}

func detectWindowsTUNPresent() bool {
	marketTUNCache.Lock()
	defer marketTUNCache.Unlock()
	now := time.Now()
	if now.Before(marketTUNCache.until) {
		return marketTUNCache.present
	}
	marketTUNCache.until = now.Add(marketDialTimeout)
	marketTUNCache.present = false
	first, err := marketWindowsAdapters()
	if err != nil {
		return false
	}
	var routes []windows.MibIpForwardRow2
	var table *windows.MibIpForwardTable2
	if windows.GetIpForwardTable2(windows.AF_INET, &table) == nil {
		defer windows.FreeMibTable(unsafe.Pointer(table))
		routes = table.Rows()
	}
	marketTUNCache.present = windowsMarketTUNPresent(first, routes, marketHardwareInterface)
	return marketTUNCache.present
}

func windowsMarketTUNPresent(first *windows.IpAdapterAddresses, routes []windows.MibIpForwardRow2, hardware func(uint32) bool) bool {
	adapters := make(map[uint32]*windows.IpAdapterAddresses)
	physical := make(map[uint32]bool)
	for a := first; a != nil; a = a.Next {
		if a.OperStatus != windows.IfOperStatusUp {
			continue
		}
		adapters[a.IfIndex], physical[a.IfIndex] = a, hardware(a.IfIndex)
		if !physical[a.IfIndex] {
			for addr := a.FirstUnicastAddress; addr != nil; addr = addr.Next {
				if isMarketFakeIP(addr.Address.IP()) {
					return true
				}
			}
		}
	}
	// Windows route cost is the route metric PLUS the interface metric.
	// Do not mistake disconnected adapters or non-default routes for a TUN.
	physicalMetric, virtualMetric := ^uint64(0), ^uint64(0)
	for _, route := range routes {
		a := adapters[route.InterfaceIndex]
		if a == nil || route.Loopback != 0 || route.DestinationPrefix.PrefixLength != 0 ||
			route.DestinationPrefix.Prefix.Family != windows.AF_INET {
			continue
		}
		metric := uint64(route.Metric) + uint64(a.Ipv4Metric)
		if physical[a.IfIndex] {
			if metric < physicalMetric {
				physicalMetric = metric
			}
		} else if metric < virtualMetric {
			virtualMetric = metric
		}
	}
	return virtualMetric < physicalMetric
}

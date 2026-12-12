// Package tdx 通达信 TCP 行情（7709）的连接选择与代码表：主站拨测及其缓存、
// Windows TUN 下经物理网卡的本地桥、客户端选项。桌面 data 层与 datasets 共用这一份。
package tdx

import (
	"sync"
	"time"

	gotdx "github.com/bensema/gotdx"
)

// TimeoutSec 返回 TDX 客户端的连接与读写超时（秒）。
// TDX 是 TCP 二进制行情协议，正常 RTT 亚秒级，8 秒已足够宽裕。
// 注意：不能沿用 CrawlTimeOut（默认 60s，为 HTTP 爬虫设计）——
// 配合逐地址重试会导致网络不佳时单次工具调用卡数分钟（用户反馈"AI 分析卡住"的根因）。
func TimeoutSec() int {
	return 8
}

const (
	// tdxProbeTimeout 拨测单个行情主站的 TCP 超时
	tdxProbeTimeout = 3 * time.Second
	// tdxProbeCacheTTL 拨测结果缓存时长：主站可达性分钟级稳定，避免每次重连都全量拨测
	tdxProbeCacheTTL = 10 * time.Minute
	// tdxAllDownFallbackCount 全部主站不可达时保留的原始地址数（仅用于让连接快速失败返回错误）
	tdxAllDownFallbackCount = 3
)

type tdxProbeResult struct {
	addresses    []string // 可达地址（按延迟升序）；全挂时为截断的原始地址
	allDown      bool
	routeChecked bool
	viaPhysical  bool
	expireAt     time.Time
}

var (
	tdxProbeMu    sync.Mutex
	tdxProbeCache = map[string]*tdxProbeResult{}
)

// reachableAddresses 拨测主站列表，返回「首地址 + 备用地址池」（只含可达节点，按延迟升序）。
// 结果缓存 tdxProbeCacheTTL；全部不可达时只保留前 tdxAllDownFallbackCount 个原始地址，
// 让 gotdx 的逐地址连接快速失败，而不是遍历 38 个地址各等满超时。
func reachableAddresses(kind string, hosts []gotdx.HostInfo) (string, []string) {
	addr, pool, _ := reachableAddressesWithRoute(kind, hosts)
	return addr, pool
}

func reachableAddressesWithRoute(kind string, hosts []gotdx.HostInfo) (string, []string, bool) {
	wantPhysical := usesPhysicalTDXRoute()
	tdxProbeMu.Lock()
	if entry, ok := tdxProbeCache[kind]; ok && time.Now().Before(entry.expireAt) {
		if !entry.routeChecked || entry.viaPhysical == wantPhysical {
			tdxProbeMu.Unlock()
			return entry.addresses[0], entry.addresses[1:], entry.viaPhysical
		}
	}
	tdxProbeMu.Unlock()

	// 锁外拨测（最多 tdxProbeTimeout，内部并发），避免持锁做网络等待；
	// Windows 活跃 TUN 环境下改走物理网卡 IP_UNICAST_IF 拨测，避免 TUN 假 SYN 放行死节点。
	results, viaPhysical := tdxProbeHosts(hosts, tdxProbeTimeout)
	addresses := make([]string, 0, min(len(hosts), tdxMaxReachableHosts))
	for _, r := range results {
		if r.Reachable {
			addresses = append(addresses, r.Address)
			if viaPhysical && len(addresses) >= tdxMaxReachableHosts {
				break
			}
		}
	}
	entry := &tdxProbeResult{
		routeChecked: true,
		viaPhysical:  viaPhysical,
		expireAt:     time.Now().Add(tdxProbeCacheTTL),
	}
	if len(addresses) == 0 {
		// 全部不可达（断网/防火墙）：保留少量原始地址让连接快速报错
		entry.allDown = true
		for _, h := range hosts {
			if len(addresses) >= tdxAllDownFallbackCount {
				break
			}
			addresses = append(addresses, h.Address())
		}
	}
	entry.addresses = addresses

	tdxProbeMu.Lock()
	tdxProbeCache[kind] = entry
	tdxProbeMu.Unlock()
	return addresses[0], addresses[1:], viaPhysical
}

func DialAddresses(kind string, hosts []gotdx.HostInfo) (string, []string) {
	addr, pool, viaPhysical := reachableAddressesWithRoute(kind, hosts)
	return tdxBindDialAddresses(addr, pool, viaPhysical)
}

// ClientOptions 组装主行情客户端的基础选项：
// 短超时 + 只传可达地址（显式覆盖 pool，即使为空也清空 gotdx 默认内置地址池，避免回退到未拨测节点）。
func ClientOptions(addr string, pool []string) []gotdx.Option {
	return []gotdx.Option{
		gotdx.WithTimeoutSec(TimeoutSec()),
		gotdx.WithTCPAddress(addr),
		gotdx.WithTCPAddressPool(pool...),
	}
}

// PresetAddresses 测试用，生产代码不调用：让 kinds 的拨测缓存直接返回 addresses（到恢复为止不过期），不做网络拨测；返回恢复函数。
func PresetAddresses(addresses []string, kinds ...string) (restore func()) {
	tdxProbeMu.Lock()
	defer tdxProbeMu.Unlock()
	old := make(map[string]*tdxProbeResult, len(kinds))
	for _, kind := range kinds {
		old[kind] = tdxProbeCache[kind]
		tdxProbeCache[kind] = &tdxProbeResult{addresses: addresses, expireAt: time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC)}
	}
	return func() {
		tdxProbeMu.Lock()
		defer tdxProbeMu.Unlock()
		for kind, entry := range old {
			if entry == nil {
				delete(tdxProbeCache, kind)
			} else {
				tdxProbeCache[kind] = entry
			}
		}
	}
}

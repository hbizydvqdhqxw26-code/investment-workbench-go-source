//go:build !windows

package egress

import "net/http"

func newPhysicalMarketTransport(*http.Transport) *http.Transport {
	return nil
}

func detectWindowsTUNPresent() bool { return false }

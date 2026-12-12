//go:build live

package capability

import (
	"strconv"
	"testing"
	"time"
)

// 联网验收：11 项指标一屏的真实装配。盘中运行时，至少成交额与短线情绪应能给出前一交易日值。
//
//	go test -tags live ./backend/data -run TestGetPrevMetricsPacketLive -count=1 -v
func TestGetPrevMetricsPacketLive(t *testing.T) {
	packet := GetPrevMetricsPacket(time.Now(), nil)
	if len(packet.Metrics) != 11 {
		t.Fatalf("指标包应有 11 项，实际 %d 项（errors=%v）", len(packet.Metrics), packet.Errors)
	}
	okCount := 0
	for _, m := range packet.Metrics {
		t.Logf("%-13s value=%s prev=%s status=%s prev_as_of=%q reason=%q",
			m.ID, liveFloat(m.Value), liveFloat(m.PrevValue), m.PrevStatus, m.PrevAsOf, m.PrevReason)
		if m.PrevStatus == PrevStatusOK {
			okCount++
		}
	}
	if packet.TradeDate == "" || packet.PrevDate == "" {
		t.Fatalf("基准日/前一交易日为空：%+v", packet)
	}
	if okCount == 0 {
		t.Fatalf("盘中没有任何指标取到前一交易日值：%+v", packet.Errors)
	}
}

func liveFloat(v *float64) string {
	if v == nil {
		return "null"
	}
	return strconv.FormatFloat(*v, 'f', 2, 64)
}

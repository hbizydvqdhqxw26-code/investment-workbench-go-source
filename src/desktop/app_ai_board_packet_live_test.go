//go:build live

package main

import (
	"encoding/json"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
)

// TestBKConstituentsPacketLive 真实抓一次板块成分，打一份完整的 C06 包并过 schema。
func TestBKConstituentsPacketLive(t *testing.T) {
	packet := (&App{}).GetBKConstituentsPacket("BK0475")
	raw, err := json.Marshal(packet)
	if err != nil {
		t.Fatalf("包不是合法 JSON：%v", err)
	}
	if err := contract.ValidatePacket(raw); err != nil {
		t.Fatalf("真实包没过 C06 schema：%v", err)
	}
	data, _ := packet["data"].(map[string]any)
	rows, _ := data["rows"].([]map[string]any)
	t.Logf("status=%v source_total=%v fetched=%v failed_pages=%v rows=%d",
		packet["status"], data["source_total"], data["fetched"], data["failed_pages"], len(rows))
	if len(rows) > 0 {
		first, _ := json.Marshal(rows[0])
		t.Logf("首行：%s", first)
	}
	if packet["status"] != "ok" {
		t.Fatalf("真实抓取状态 %v：errors=%v note=%v", packet["status"], packet["errors"], packet["note"])
	}
}

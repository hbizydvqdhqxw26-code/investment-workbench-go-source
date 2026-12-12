package main

import (
	"encoding/json"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"go-stock/backend/data"
)

// 本文件守 C10 的出口侧：新绑定 GetBKConstituentsPacket 的外壳按 C06 齐全且过 schema；
// wb_board_detail 的状态取自抓取过程（ok/empty/partial/unavailable），不按已取行数反推。

func bkPacketFixture(state string, rows ...market.BKConstituentStock) data.BKConstituentsFetch {
	return data.BKConstituentsFetch{
		Code: "BK0475", Total: len(rows), Rows: rows, State: state, Errors: map[string]string{},
	}
}

func TestBKConstituentsPacketShell(t *testing.T) {
	cases := []struct {
		name      string
		fetch     data.BKConstituentsFetch
		wantData  bool
		wantError string
	}{
		{"ok", bkPacketFixture(data.BKConstituentsOK, market.BKConstituentStock{Code: "sh601398", Name: "工商银行", PERatio: 6.8, PBRatio: 0.7}), true, ""},
		{"empty", bkPacketFixture(data.BKConstituentsEmpty), true, ""},
		{
			"partial",
			data.BKConstituentsFetch{
				Code: "BK0475", Total: 150, State: data.BKConstituentsPartial,
				Rows:        []market.BKConstituentStock{{Code: "sh601398"}},
				FailedPages: []int{2},
				Errors:      map[string]string{"page_2": "timeout"},
			},
			true, "page_2",
		},
		{
			"unavailable",
			data.BKConstituentsFetch{Code: "BK0475", State: data.BKConstituentsUnavailable, Errors: map[string]string{"page_1": "EOF"}},
			false, "page_1",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			packet := bkConstituentsPacket(c.fetch)
			for _, key := range []string{"layer", "provider", "projection", "params", "as_of", "fetched_at", "status", "errors", "note", "units", "data"} {
				if _, ok := packet[key]; !ok {
					t.Errorf("外壳缺字段 %s", key)
				}
			}
			if packet["status"] != c.fetch.State {
				t.Errorf("status = %v，期望 %s", packet["status"], c.fetch.State)
			}
			_, hasData := packet["data"].(map[string]any)
			if hasData != c.wantData {
				t.Errorf("data 有值 = %v，期望 %v（unavailable 时 data 必须为 null）", hasData, c.wantData)
			}
			if c.wantError != "" {
				errs, _ := packet["errors"].(map[string]string)
				if errs[c.wantError] == "" {
					t.Errorf("errors 缺 %s：%v", c.wantError, errs)
				}
			}
			raw, err := json.Marshal(packet)
			if err != nil {
				t.Fatalf("包不是合法 JSON：%v", err)
			}
			if err := contract.ValidatePacket(raw); err != nil {
				t.Fatalf("包没过 C06 schema：%v\n%s", err, raw)
			}
			t.Logf("%s：%s", c.name, raw)
		})
	}
}

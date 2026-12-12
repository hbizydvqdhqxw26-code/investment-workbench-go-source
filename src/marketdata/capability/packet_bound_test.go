package capability

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
)

func TestBoundPacketRows(t *testing.T) {
	t.Run("under budget stays untouched", func(t *testing.T) {
		p := Packet{
			Layer:      "frozen",
			Provider:   text("fixture"),
			Projection: "test_rows",
			Params:     map[string]any{},
			Status:     contract.StatusOK,
			Errors:     map[string]string{},
			Units:      map[string]string{"amount": "元"},
			Data: &Result{
				CurrentState: map[string]any{
					"rows": []map[string]any{{"code": "sh600519", "amount": int64(9007199254740993)}},
				},
				Gaps: []string{},
			},
		}
		if err := BoundPacketRows(&p, "rows", DefaultPacketMaxBytes, "use --limit"); err != nil {
			t.Fatal(err)
		}
		if p.Truncated != nil || p.TotalRows != nil || p.ReturnedRows != nil {
			t.Fatalf("unexpected truncation metadata: %+v", p)
		}
	})

	t.Run("500 chinese rows with big int trimmed to complete rows within 24KB", func(t *testing.T) {
		rows := make([]map[string]any, 500)
		for i := range rows {
			rows[i] = map[string]any{
				"code":   fmt.Sprintf("sh60%04d", i),
				"name":   "中文长名称样本测试数据",
				"big_id": int64(9007199254740993),
				"desc":   strings.Repeat("甲乙丙丁", 20),
			}
		}
		p := Packet{
			Layer:      "frozen",
			Provider:   text("fixture"),
			Projection: "test_rows",
			Params:     map[string]any{"date": "2026-12-03"},
			AsOf:       text("2026-12-03"),
			Status:     contract.StatusOK,
			Errors:     map[string]string{},
			Units:      map[string]string{"big_id": "原值"},
			Data: &Result{
				CurrentState: map[string]any{"rows": rows},
				Gaps:         []string{},
			},
		}
		if err := BoundPacketRows(&p, "rows", DefaultPacketMaxBytes, "请加 --code 钻取"); err != nil {
			t.Fatal(err)
		}
		raw, err := p.JSON()
		if err != nil {
			t.Fatal(err)
		}
		if len(raw) > DefaultPacketMaxBytes {
			t.Fatalf("len=%d > %d", len(raw), DefaultPacketMaxBytes)
		}
		if p.Truncated == nil || !*p.Truncated || p.TotalRows == nil || *p.TotalRows != 500 || p.ReturnedRows == nil || *p.ReturnedRows <= 0 || *p.ReturnedRows >= 500 {
			t.Fatalf("bad counts: truncated=%v total=%v returned=%v", p.Truncated, p.TotalRows, p.ReturnedRows)
		}
		if !strings.Contains(string(raw), "9007199254740993") {
			t.Fatalf("big integer precision lost: %s", raw[:min(400, len(raw))])
		}
		if strings.Contains(string(raw), "--- TRUNCATED ---") {
			t.Fatal("must not inject non-schema truncation markers")
		}
	})

	t.Run("skeleton larger than budget keeps 0 rows and valid C06 packet", func(t *testing.T) {
		p := Packet{
			Layer:      "frozen",
			Provider:   text("fixture"),
			Projection: "test_rows",
			Params:     map[string]any{"huge": strings.Repeat("x", 500)},
			Status:     contract.StatusOK,
			Errors:     map[string]string{},
			Data: &Result{
				CurrentState: map[string]any{
					"rows": []map[string]any{{"code": "sh600519"}},
				},
				Gaps: []string{},
			},
		}
		if err := BoundPacketRows(&p, "rows", 200, "缩小范围"); err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		if err := contract.ValidatePacket(raw); err != nil {
			t.Fatal(err)
		}
		if p.Truncated == nil || !*p.Truncated || p.ReturnedRows == nil || *p.ReturnedRows != 0 || len(p.Data.Gaps) == 0 {
			t.Fatalf("expected 0-row bounded fallback with gap, got %+v", p)
		}
	})
}

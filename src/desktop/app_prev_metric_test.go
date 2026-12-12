package main

// app_prev_metric_test.go — 阶段 1 绑定层的离线用例：认不出的时点必须回明确原因，
// 不猜日期、不发起请求。跨周末/长假的日期语义由 backend/data 的固定日程用例覆盖。

import (
	"testing"
)

func TestAppGetPrevMetricsRejectsUnknownTime(t *testing.T) {
	app := &App{}
	packet := app.GetPrevMetrics("10点半")
	if packet.Errors["as_of"] == "" {
		t.Fatalf("认不出的时点应写 errors.as_of，实际 %#v", packet.Errors)
	}
	if len(packet.Metrics) != 0 {
		t.Fatalf("认不出时点时不组装指标，实际 %d 项", len(packet.Metrics))
	}
}

//go:build live

package data

// 联网探针 WB-049：日出K 各数据源给的 volume 到底是股还是手。
//
// 判据不靠文档、靠成交额自洽：同一根 K 线的
//   amount / volume / close
// 若 ≈ 1 → volume 是股；若 ≈ 100 → volume 是手。
// （成交额=元、收盘价=元，量的单位决定这个比值。）
//
//	go test -tags live ./backend/data -run TestKLineSourceVolumeUnits -v

import (
	"context"
	"fmt"
	"strconv"
	"testing"
	"time"

	"go-stock/backend/testsupport"
)

func ratioOfLast(t *testing.T, label string, res *KLineSourceResult) {
	t.Helper()
	if res == nil || res.Data == nil || len(*res.Data) == 0 {
		t.Logf("%-12s 取不到（源=%q）", label, srcOf(res))
		return
	}
	list := *res.Data
	k := list[len(list)-1]
	vol, _ := strconv.ParseFloat(k.Volume, 64)
	amt, _ := strconv.ParseFloat(k.Amount, 64)
	closeP, _ := strconv.ParseFloat(k.Close, 64)
	if vol <= 0 || amt <= 0 || closeP <= 0 {
		t.Logf("%-12s 源=%q day=%s volume=%q amount=%q close=%q（缺量或额，判不了）",
			label, res.Source, k.Day, k.Volume, k.Amount, k.Close)
		return
	}
	// amount/close = 股数；再除以 volume 得到「volume 一根相当于多少股」
	shares := amt / closeP
	r := shares / vol
	unit := "无法判断"
	switch {
	case r > 50:
		unit = fmt.Sprintf("手（volume×100≈股数，实测 %.3f）", r)
	case r > 0.5:
		unit = fmt.Sprintf("股（volume≈股数，实测 %.4f）", r)
	}
	t.Logf("%-12s 源=%q day=%s volume=%s amount=%.0f close=%s → 比值 %.4f ⇒ %s",
		label, res.Source, k.Day, k.Volume, amt, k.Close, r, unit)
}

func srcOf(r *KLineSourceResult) string {
	if r == nil {
		return "<nil>"
	}
	return r.Source
}

func TestKLineSourceVolumeUnits(t *testing.T) {
	if err := testsupport.TempDB(t).AutoMigrate(&Settings{}, &AIConfig{}); err != nil {
		t.Fatalf("初始化日 K 探针设置：%v", err)
	}

	const probeTimeout = 5 * time.Second
	code := "sz300750" // 创业板，价格量级适中，比值判读清楚

	mac := fetchFromMACWithTimeout(code, "101", 10, "", probeTimeout, "qfq")
	if mac != nil {
		mac.Source = "tdx-mac"
	}
	ratioOfLast(t, "tdx-mac", mac)

	em := fetchFromEastMoneyContext(t.Context(), code, "101", 10, "", "qfq", false)
	ratioOfLast(t, "eastmoney", em)

	sina := fetchFromSina(code, "101", 10)
	if sina != nil {
		sina.Source = "sina"
	}
	ratioOfLast(t, "sina", sina)

	tencent := fetchFromTencent(code, "101", 10)
	if tencent != nil {
		tencent.Source = "tencent"
	}
	ratioOfLast(t, "tencent", tencent)

	macHK := fetchFromMACWithTimeout("hk00700", "101", 10, "", probeTimeout, "qfq")
	if macHK != nil {
		macHK.Source = "tdx-mac-ex"
	}
	ratioOfLast(t, "tdx-mac-hk", macHK)

	tdxCtx, cancel := context.WithTimeout(t.Context(), probeTimeout)
	defer cancel()
	// The TDX SDK can hang during the handshake, even after the context expires.
	tdx := guardedMinuteSDK(tdxCtx, make(chan struct{}, 1), func() *KLineSourceResult {
		return fetchFromTdxContext(tdxCtx, code, "101", 10, "qfq")
	})
	if err := tdxCtx.Err(); err != nil {
		t.Logf("tdx: %v", err)
	}
	ratioOfLast(t, "tdx", tdx)
}

package market

import (
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"math"
	"strings"
	"unicode"
	"unicode/utf8"
)

// 涨停口径的唯一实现（R-WB-357）：涨跌幅限制按板块与 ST 状态取，涨停价按分取整。
// 判定涨停一律比「现价 ≥ 涨停价」，不按涨幅阈值反推——ST（5% 或 2026-07-06 起的 10%）、
// 北交所以及上市初期无涨跌幅限制的日子，用百分比算都会错。

// LimitSTSwitch 沪深主板 ST 涨跌幅 5% → 10% 的切换日。
const LimitSTSwitch = "2026-07-06"

// 主板注册制首批股票上市后启用 N/C 无涨跌幅限制标记。更早的主板交易日保留原有口径。
const mainBoardIPORegistrationStart = "2023-04-10"

// IsIPOWithoutPriceLimit 用行情当日的证券简称识别新股无固定涨跌幅限制的交易日。
// 沪深新股以 N 标首日，以 C 标次日至第五日；北交所只有 N 首日。
func IsIPOWithoutPriceLimit(code, name, date string) bool {
	name = strings.TrimSpace(name)
	if len(name) < 2 || (name[0] != 'N' && name[0] != 'C') {
		return false
	}
	normalized, kind, ok := contract.ClassifyCode(code)
	if !ok || kind != contract.KindStock {
		return false
	}
	// 避免把正常证券简称中的英文字母误认作行情标记。
	first, _ := utf8.DecodeRuneInString(name[1:])
	if !unicode.Is(unicode.Han, first) {
		return false
	}
	switch contract.BoardForCode(normalized) {
	case "北交所":
		return name[0] == 'N'
	case "创业板", "科创板":
		return true
	default:
		return date == "" || date >= mainBoardIPORegistrationStart
	}
}

// LimitPctFor 涨跌幅限制（百分数）。date 为业务日（YYYY-MM-DD），空串按当前规则。
// 创业板/科创板 20%，北交所 30%；沪深主板 ST 在切换日前为 5%，切换日起为 10%，其余 10%。
func LimitPctFor(code, name, date string) int {
	switch contract.BoardForCode(code) {
	case "创业板", "科创板":
		return 20
	case "北交所":
		return 30
	}
	if strings.Contains(strings.ToUpper(name), "ST") && (date == "" || date < LimitSTSwitch) {
		return 5
	}
	return 10
}

// LimitPriceFor 涨停价（元，两位小数）：北交所向下取整到分，其余四舍五入到分。
// 用整数分运算，避免浮点 round 在 x.xx5 上抖动；preClose ≤ 0 时返回 0（未知）。
func LimitPriceFor(preClose float64, code, name, date string) float64 {
	if IsIPOWithoutPriceLimit(code, name, date) {
		return 0
	}
	pct := LimitPctFor(code, name, date)
	return limitPriceFromPct(preClose, pct)
}

// LimitDownPriceFor 跌停价：与涨停价同一套规则（北交所向下取整，其余四舍五入）。
func LimitDownPriceFor(preClose float64, code, name, date string) float64 {
	if IsIPOWithoutPriceLimit(code, name, date) {
		return 0
	}
	pct := LimitPctFor(code, name, date)
	return limitDownPriceFromPct(preClose, pct)
}

// AtLimitUp 现价是否涨停：与涨停价比，容差半个最小价位（0.005 元）。
func AtLimitUp(price, preClose float64, code, name, date string) bool {
	limit := LimitPriceFor(preClose, code, name, date)
	return limit > 0 && price > 0 && price >= limit-0.005
}

// AtLimitDown 现价是否跌停。
func AtLimitDown(price, preClose float64, code, name, date string) bool {
	limit := LimitDownPriceFor(preClose, code, name, date)
	return limit > 0 && price > 0 && price <= limit+0.005
}

// LimitPriceFromPct 已知涨跌幅限制（百分数）时直接算涨停价；给已经拿到口径的调用方复用。
func LimitPriceFromPct(preClose float64, pct int) float64 { return limitPriceFromPct(preClose, pct) }

func limitPriceFromPct(preClose float64, pct int) float64 {
	if preClose <= 0 || pct <= 0 {
		return 0
	}
	pc := int64(math.Round(preClose * 100))
	var cents int64
	if pct == 30 {
		cents = pc * int64(100+pct) / 100
	} else {
		cents = (pc*int64(100+pct) + 50) / 100
	}
	return float64(cents) / 100
}

func limitDownPriceFromPct(preClose float64, pct int) float64 {
	if preClose <= 0 || pct <= 0 {
		return 0
	}
	pc := int64(math.Round(preClose * 100))
	var cents int64
	if pct == 30 {
		cents = pc * int64(100-pct) / 100
	} else {
		cents = (pc*int64(100-pct) + 50) / 100
	}
	if cents < 0 {
		cents = 0
	}
	return float64(cents) / 100
}

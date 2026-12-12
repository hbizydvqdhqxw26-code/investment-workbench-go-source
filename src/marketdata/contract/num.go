package contract

import (
	"math"
	"strconv"
	"strings"
)

// Num 按 C03 解析一个数值，第二个返回值 false 表示 null（未知）。
//
// 有限数原样；字符串去空白和千分位逗号后按数解析；空串、-、--、—、null、NaN、Infinity 返回 false；
// 带 % 或中文单位的字符串（3.5%、12.3亿）返回 false，由投影显式换算。0 永远是 0，不并进 null。
func Num(v any) (float64, bool) {
	switch x := v.(type) {
	case nil:
		return 0, false
	case float64:
		return finiteOrFalse(x)
	case float32:
		return finiteOrFalse(float64(x))
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case string:
		s := strings.TrimSpace(x)
		if s == "" || s == "-" || s == "--" || s == "—" {
			return 0, false
		}
		f, err := strconv.ParseFloat(strings.ReplaceAll(s, ",", ""), 64)
		if err != nil {
			return 0, false
		}
		return finiteOrFalse(f)
	}
	return 0, false
}

func finiteOrFalse(f float64) (float64, bool) {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}
	return f, true
}

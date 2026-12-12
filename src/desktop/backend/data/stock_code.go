package data

import "strings"

func IsHKStockCode(code string) bool {
	upper := strings.ToUpper(code)
	return strings.HasSuffix(upper, ".HK") || strings.HasPrefix(upper, "HK")
}

func IsUSStockCode(code string) bool {
	upper := strings.ToUpper(code)
	return strings.HasSuffix(upper, ".US") || strings.HasPrefix(upper, "US") || strings.HasPrefix(upper, "GB_")
}

func IsCSIIndexCode(code string) bool {
	return strings.HasSuffix(strings.ToUpper(code), ".CSI")
}

func IsGlobalIndexCode(code string) bool {
	upper := strings.ToUpper(strings.TrimSpace(code))
	if !strings.HasPrefix(upper, "100.") {
		return false
	}
	suffix := upper[len("100."):]
	// 海外指数代码为字母（如 DJIA/SPX/NDX/HSI），排除纯数字后缀
	if suffix == "" {
		return false
	}
	for _, c := range suffix {
		if c >= '0' && c <= '9' {
			return false
		}
	}
	return true
}

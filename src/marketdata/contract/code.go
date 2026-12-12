package contract

import "strings"

// NormalizeCode 按 C02 归一证券代码：输出 sh|sz|bj 加 6 位，第二个返回值 false 表示 null。
//
// 已带前缀（sh600000、SZ399001）的保持前缀、只做小写化，不按号段改判；
// 指数的市场必须由源给出，裸 6 位只按 tradeCodeSegments 判个股/场内基金/可转债。
func NormalizeCode(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", false
	}
	if i := strings.IndexByte(s, '.'); i > 0 {
		left, right := s[:i], s[i+1:]
		// 东财 secid：1.600000 是沪，0.000001 是深/北（0. 仅代表深/北，若裸码落入沪市号段则冲突返回 false）。
		if (left == "1" || left == "0") && isSixDigits(right) {
			if left == "1" {
				return "sh" + right, true
			}
			code, ok := marketOfBareCode(right)
			if !ok || strings.HasPrefix(code, "sh") {
				return "", false
			}
			return code, true
		}
		// 后缀形态：000001.SZ、600000.SH、920001.BJ。
		if m := marketOfSuffix(right); m != "" && isSixDigits(left) {
			return m + left, true
		}
		return "", false
	}
	low := strings.ToLower(s)
	for _, m := range []string{"sh", "sz", "bj"} {
		if strings.HasPrefix(low, m) {
			digits := low[len(m):]
			if isSixDigits(digits) {
				return m + digits, true
			}
			return "", false
		}
	}
	if !isSixDigits(s) {
		return "", false
	}
	return marketOfBareCode(s)
}

// tradeCodeSegments 是裸 6 位的号段表，逐条对应 contracts/vectors/code.json。
// prefix 前缀归 market；指数（000001 要 sh000001 时由源给）、债券回购（204001）不在表内，返回 null。
var tradeCodeSegments = []struct {
	prefix string
	market string
	note   string
}{
	{"6", "sh", "沪主板 600-605、科创板 688/689"},
	{"5", "sh", "沪基金 501/502 LOF、51x ETF、588 科创 ETF"},
	{"900", "sh", "沪 B"},
	{"11", "sh", "沪可转债 110/111/113、科创可转债 118"},
	{"000", "sz", "深主板"},
	{"001", "sz", "深主板"},
	{"002", "sz", "深主板（中小板并入）"},
	{"003", "sz", "深主板"},
	{"30", "sz", "创业板 300/301"},
	{"200", "sz", "深 B"},
	{"12", "sz", "深可转债 123/127/128"},
	{"15", "sz", "深 ETF"},
	{"16", "sz", "深 LOF"},
	{"18", "sz", "深基金"},
	{"92", "bj", "北交所新号段 920"},
	{"4", "bj", "北交所老号段 430"},
	{"8", "bj", "北交所 830/872"},
}

// marketOfBareCode 按号段表判裸 6 位；900 必须先于 92 判，否则沪 B 会被北交所号段吃掉。
func marketOfBareCode(code string) (string, bool) {
	for _, seg := range tradeCodeSegments {
		if strings.HasPrefix(code, seg.prefix) {
			return seg.market + code, true
		}
	}
	return "", false
}

func marketOfSuffix(suffix string) string {
	switch strings.ToLower(suffix) {
	case "sh":
		return "sh"
	case "sz":
		return "sz"
	case "bj":
		return "bj"
	}
	return ""
}

func isSixDigits(s string) bool {
	if len(s) != 6 {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

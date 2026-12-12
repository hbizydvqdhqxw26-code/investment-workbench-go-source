package contract

import (
	"regexp"
	"strings"
)

var (
	hongKongDigits = regexp.MustCompile(`^[0-9]{1,5}$`)
	usQuoteTicker  = regexp.MustCompile(`^[a-z][a-z0-9_]{0,15}$`)
	eastmoneyBoard = regexp.MustCompile(`^BK[0-9]{4}$`)
)

// NormalizeQuoteCode uses C02 for mainland securities and accepts explicit Hong
// Kong and US symbols in the desktop quote providers' wire format.
func NormalizeQuoteCode(raw string) (string, bool) {
	if code, ok := NormalizeCode(raw); ok {
		return code, true
	}
	raw = strings.ToLower(strings.TrimSpace(raw))
	if strings.HasSuffix(raw, ".hk") || strings.HasPrefix(raw, "hk") {
		digits := strings.TrimSuffix(strings.TrimPrefix(raw, "hk"), ".hk")
		if hongKongDigits.MatchString(digits) {
			return "hk" + strings.Repeat("0", 5-len(digits)) + digits, true
		}
	}
	var ticker string
	switch {
	case strings.HasPrefix(raw, "gb_"):
		ticker = raw[3:]
	case strings.HasPrefix(raw, "us_") || strings.HasPrefix(raw, "us:"):
		ticker = raw[3:]
	case strings.HasSuffix(raw, ".us"):
		ticker = strings.TrimSuffix(raw, ".us")
	case strings.HasPrefix(raw, "us"):
		ticker = raw[2:]
	}
	if usQuoteTicker.MatchString(ticker) {
		return "gb_" + ticker, true
	}
	return "", false
}

// NormalizeQuoteInput keeps unrecognized input available for callers that
// accept text alongside quote symbols.
func NormalizeQuoteInput(raw string) string {
	if code, ok := NormalizeQuoteCode(raw); ok {
		return code
	}
	return strings.ToLower(strings.TrimSpace(raw))
}

// NormalizeBoardCode validates an Eastmoney board identifier.
func NormalizeBoardCode(raw string) (string, bool) {
	code := strings.ToUpper(strings.TrimSpace(raw))
	if !eastmoneyBoard.MatchString(code) {
		return "", false
	}
	return code, true
}

// ParseTHSBoardCode validates a native Tonghuashun industry or concept code.
func ParseTHSBoardCode(raw string) (string, bool) {
	code := strings.ToUpper(strings.TrimSpace(raw))
	digits, ok := strings.CutSuffix(code, ".TI")
	if !ok || !isSixDigits(digits) {
		return "", false
	}
	return code, true
}

// CodeKind is the serialized security classification used by the K-line dataset.
type CodeKind string

const (
	KindStock CodeKind = "stock"
	KindIndex CodeKind = "index"
	KindETF   CodeKind = "etf"
	KindBoard CodeKind = "ths_board"
)

// IsOnExchangeFund 裸码前两位落在场内基金号段（15/16 深，50–53/56/58 沪：ETF、LOF、封基）。
// 比 ClassifyCode 的 KindETF 宽：KindETF 只认交易型 ETF，这里给代码表、名单过滤放行所有场内基金。
func IsOnExchangeFund(code string) bool {
	if len(code) < 2 {
		return false
	}
	switch code[:2] {
	case "15", "16", "50", "51", "52", "53", "56", "58":
		return true
	default:
		return false
	}
}

// ClassifyCode recognizes mainland stocks, indexes, ETFs and native THS boards.
func ClassifyCode(raw string) (string, CodeKind, bool) {
	if board, ok := ParseTHSBoardCode(raw); ok {
		return board, KindBoard, true
	}
	code, ok := NormalizeCode(raw)
	if !ok {
		return "", "", false
	}
	if strings.HasPrefix(code, "sh000") || strings.HasPrefix(code, "sz399") || strings.HasPrefix(code, "bj899") {
		return code, KindIndex, true
	}
	if strings.HasPrefix(code, "sh51") || strings.HasPrefix(code, "sh56") || strings.HasPrefix(code, "sh58") || strings.HasPrefix(code, "sz15") {
		return code, KindETF, true
	}
	digits := code[2:]
	switch code[:2] {
	case "sh":
		if strings.HasPrefix(digits, "60") || strings.HasPrefix(digits, "68") {
			return code, KindStock, true
		}
	case "sz":
		if strings.HasPrefix(digits, "00") || strings.HasPrefix(digits, "30") {
			return code, KindStock, true
		}
	case "bj":
		if strings.HasPrefix(digits, "92") || strings.HasPrefix(digits, "43") || strings.HasPrefix(digits, "83") ||
			strings.HasPrefix(digits, "87") || strings.HasPrefix(digits, "88") {
			return code, KindStock, true
		}
	}
	return "", "", false
}

// BareCode returns the digits or uppercase US ticker without the market marker.
func BareCode(raw string) string {
	code, ok := NormalizeQuoteCode(raw)
	if !ok {
		return ""
	}
	if ticker, us := strings.CutPrefix(code, "gb_"); us {
		return strings.ToUpper(ticker)
	}
	return code[2:]
}

// SuffixCode formats a normalized quote as a symbol with an uppercase market suffix.
func SuffixCode(raw string) string {
	code, ok := NormalizeQuoteCode(raw)
	if !ok {
		return ""
	}
	if ticker, us := strings.CutPrefix(code, "gb_"); us {
		return strings.ToUpper(ticker) + ".US"
	}
	return code[2:] + "." + strings.ToUpper(code[:2])
}

// EastmoneySecID formats a mainland or Hong Kong security, or an Eastmoney board.
func EastmoneySecID(raw string) string {
	if board, ok := NormalizeBoardCode(raw); ok {
		return "90." + board
	}
	code, ok := NormalizeQuoteCode(raw)
	if !ok {
		return ""
	}
	switch code[:2] {
	case "sh":
		return "1." + code[2:]
	case "sz", "bj":
		return "0." + code[2:]
	case "hk":
		return "128." + code[2:]
	}
	return ""
}

// TDXMarket returns the main-market ID for a mainland quote.
func TDXMarket(raw string) (byte, bool) {
	code, ok := NormalizeQuoteCode(raw)
	if !ok {
		return 0, false
	}
	switch code[:2] {
	case "sz":
		return 0, true
	case "sh":
		return 1, true
	case "bj":
		return 2, true
	}
	return 0, false
}

// BoardForCode normalizes raw using C02 and returns its mainland A-share board.
// An explicit source market is preserved; non-stock and invalid codes return empty.
func BoardForCode(raw string) string {
	normalized, kind, ok := ClassifyCode(raw)
	if !ok || kind != KindStock {
		return ""
	}
	switch normalized[:2] {
	case "sh":
		if strings.HasPrefix(normalized[2:], "68") {
			return "科创板"
		}
		return "主板"
	case "sz":
		if strings.HasPrefix(normalized[2:], "30") {
			return "创业板"
		}
		return "主板"
	case "bj":
		return "北交所"
	}
	return ""
}

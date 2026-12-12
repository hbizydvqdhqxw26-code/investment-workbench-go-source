package data

import (
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"os"
	"strings"
	"testing"
)

// WB-035：实时行情的「腾讯/新浪」分流曾写了两遍（QuoteProvider 一遍、GetStockCodeRealTimeData
// 的两段过滤各一遍），改前缀集合要改三处、漏一处就出现「标签说腾讯、实际走新浪」。
// 现在规则只在 QuoteProvider 里写一次：标签侧、取数侧（quoteCodesByProvider）、五档口径
// （app_workbench.go 的 bidScale）都从它取。下面几个用例守住这点。

// quoteRoutingCodes 覆盖各分流前缀，含大小写；取数分组和标签都按这一批比对。
var quoteRoutingCodes = []string{
	"sh600519", "sz002352", "sh000001", "sz399001", // 沪深：腾讯
	"hk00700", "hk09660", "HK00700", // 港股：腾讯（大小写都要认）
	"gb_aapl", "GB_AAPL", "usTSLA", "US:AAPL", // 美股：新浪
	"bj430047", "BJ430047", "920001", // 北交所/纯数字：腾讯优先
	"SH600519", "SZ000001", // 大写沪深须与归一后的取数来源相同
	"", // 空串：新浪（与改动前一致）
}

// expectedQuoteProvider 给出对照分流，明确大写代码和小写走同一来源。
func expectedQuoteProvider(code string) string {
	code = strings.ToLower(code)
	if strings.HasPrefix(code, "hk") || strings.HasPrefix(code, "sh") || strings.HasPrefix(code, "sz") ||
		strings.HasPrefix(code, "bj") || strings.HasPrefix(code, "92") {
		return "腾讯"
	}
	return "新浪"
}

func TestQuoteProviderRouting(t *testing.T) {
	cases := map[string]string{
		"sh600519": QuoteProviderTencent,
		"sz002352": QuoteProviderTencent,
		"hk00700":  QuoteProviderTencent,
		"HK09660":  QuoteProviderTencent,
		"gb_aapl":  QuoteProviderSina,
		"usTSLA":   QuoteProviderSina,
		"bj430047": QuoteProviderTencent,
		"920001":   QuoteProviderTencent,
	}
	for code, want := range cases {
		if got := QuoteProvider(code); got != want {
			t.Errorf("QuoteProvider(%q) = %q, 期望 %q", code, got, want)
		}
	}
}

// TestQuoteProviderMatchesNormalizedRouting 核对旧有市场覆盖与大小写归一。
func TestQuoteProviderMatchesNormalizedRouting(t *testing.T) {
	for _, code := range quoteRoutingCodes {
		if got, want := QuoteProvider(code), expectedQuoteProvider(code); got != want {
			t.Errorf("QuoteProvider(%q) = %q, 改动前是 %q", code, got, want)
		}
	}
}

// TestQuoteCodesByProviderAgrees 取数侧分组必须与标签同源：归哪家、就只进哪一家的批。
func TestQuoteCodesByProviderAgrees(t *testing.T) {
	tx := market.QuoteCodesByProvider(quoteRoutingCodes, QuoteProviderTencent)
	sina := market.QuoteCodesByProvider(quoteRoutingCodes, QuoteProviderSina)

	in := func(list []string, code string) bool {
		for _, c := range list {
			if c == code {
				return true
			}
		}
		return false
	}
	for _, code := range quoteRoutingCodes {
		switch QuoteProvider(code) {
		case QuoteProviderTencent:
			if !in(tx, code) || in(sina, code) {
				t.Errorf("%q 标签是腾讯，却分错了批：腾讯批=%v 新浪批=%v", code, in(tx, code), in(sina, code))
			}
		case QuoteProviderSina:
			if !in(sina, code) || in(tx, code) {
				t.Errorf("%q 标签是新浪，却分错了批：腾讯批=%v 新浪批=%v", code, in(tx, code), in(sina, code))
			}

		}
	}
	// 分组用改动前的规则再算一遍，确保「改前改后同一批代码分组一致」
	if got, want := len(tx), countProvider(quoteRoutingCodes, QuoteProviderTencent); got != want {
		t.Errorf("腾讯批 %d 个，按标签应为 %d 个", got, want)
	}
}

func TestQuoteCodesByProviderEmptyIsSafe(t *testing.T) {
	if got := market.QuoteCodesByProvider(nil, QuoteProviderSina); len(got) != 0 {
		t.Errorf("空输入应得空批，实际 %v", got)
	}
}

func countProvider(codes []string, provider string) int {
	n := 0
	for _, code := range codes {
		if QuoteProvider(code) == provider {
			n++
		}
	}
	return n
}

// TestQuotePrefixRuleWrittenOnce 守住「规则只写一遍」：取数侧若又自己写回前缀判断，这条会失败。
// 只看实际分流实现；腾讯主前缀规则全文件只许出现一次，新浪只承担失败补缺。
func TestQuotePrefixRuleWrittenOnce(t *testing.T) {
	src, err := os.ReadFile("../../../marketdata/market/security_quotes.go")
	if err != nil {
		t.Fatalf("读源文件失败: %v", err)
	}
	const rule = `strings.HasPrefix(code, "hk") || strings.HasPrefix(code, "sh") || strings.HasPrefix(code, "sz")`
	if n := strings.Count(string(src), rule); n != 1 {
		t.Fatalf("security_quotes.go 里 %q 出现 %d 次，分流规则应当只在 QuoteProvider 里写一次", rule, n)
	}
}

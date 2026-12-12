package data

import (
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/logger"
	"testing"
)

// TestRemoveNonPrintable tests the RemoveAllBlankChar function.
func TestRemoveNonPrintable(t *testing.T) {
	//tests := []struct {
	//	input    string
	//	expected string
	//}{
	//	{"新 希 望", "新希望"},
	//	{"", ""},
	//	{"Hello, World!", "Hello, World!"},
	//	{"\x00\x01\x02", ""},
	//	{"Hello\x00World", "HelloWorld"},
	//	{"\x1F\x20\x7E\x7F", " \x7E"},
	//}

	//for _, test := range tests {
	//	actual := RemoveAllBlankChar(test.input)
	//	if actual != test.expected {
	//		t.Errorf("RemoveAllBlankChar(%q) = %q; expected %q", test.input, actual, test.expected)
	//	}
	//}
	txt := "新 希 望"
	txt2 := RemoveAllBlankChar(txt)
	logger.SugaredLogger.Infof("RemoveAllBlankChar(%s)", txt2)
	logger.SugaredLogger.Infof("RemoveAllBlankChar(%s)", txt)

}

func TestConvertStockCodeToTushareCode(t *testing.T) {
	if got := contract.SuffixCode("sz000802"); got != "000802.SZ" {
		t.Fatalf("suffix: %q", got)
	}
	if got, ok := contract.NormalizeQuoteCode("000802.SZ"); !ok || got != "sz000802" {
		t.Fatalf("quote: %q, %v", got, ok)
	}
}

func TestConvertTushareCodeToStockCodes(t *testing.T) {
	for i, raw := range []string{"000802.SZ", "000803.SZ"} {
		got, ok := contract.NormalizeQuoteCode(raw)
		want := []string{"sz000802", "sz000803"}[i]
		if !ok || got != want {
			t.Fatalf("quote %s: %q, %v", raw, got, ok)
		}
	}
}

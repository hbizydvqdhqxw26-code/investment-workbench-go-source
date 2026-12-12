package market

import (
	"testing"

	"github.com/tidwall/gjson"
)

func TestQuoteNumberPreservesUnknownAndZero(t *testing.T) {
	result := gjson.Parse(`{"zero":0,"textZero":"0","amount":"1,200.5","unknown":"--","invalid":"NaN","boolean":false}`)
	for _, key := range []string{"zero", "textZero"} {
		if got := QuoteNumber(result.Get(key)); got == nil || *got != 0 {
			t.Fatalf("%s = %v", key, got)
		}
	}
	if got := QuoteNumber(result.Get("amount")); got == nil || *got != 1200.5 {
		t.Fatalf("amount = %v", got)
	}
	for _, key := range []string{"missing", "unknown", "invalid", "boolean"} {
		if got := QuoteNumber(result.Get(key)); got != nil {
			t.Fatalf("%s = %v, want nil", key, *got)
		}
	}
}

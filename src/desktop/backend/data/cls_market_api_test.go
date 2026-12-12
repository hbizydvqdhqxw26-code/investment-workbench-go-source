package data

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestClsMarketEmotionAndIndexRejectNon200Code(t *testing.T) {
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })
	http.DefaultTransport = marketTestTransport(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: 200,
			Body:       io.NopCloser(strings.NewReader(`{"code":500,"msg":"upstream err","data":{}}`)),
		}, nil
	})
	api := NewClsMarketApi()
	if got, err := api.GetMarketEmotion(); err == nil || got != nil {
		t.Fatalf("GetMarketEmotion expected error on code=500, got %+v, %v", got, err)
	}
	if got, err := api.GetIndexQuotes(); err == nil || got != nil {
		t.Fatalf("GetIndexQuotes expected error on code=500, got %+v, %v", got, err)
	}
}

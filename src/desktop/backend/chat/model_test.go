package chat

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestRetryEOFTransportRetriesReplayablePost(t *testing.T) {
	calls := 0
	var seenBodies []string
	var seenClose []bool
	rt := retryEOFTransport{
		next: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			calls++
			seenClose = append(seenClose, req.Close)
			b, _ := io.ReadAll(req.Body)
			seenBodies = append(seenBodies, string(b))
			if calls == 1 {
				return nil, io.ErrUnexpectedEOF
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(`{"ok":true}`)),
				Header:     make(http.Header),
			}, nil
		}),
	}
	req, err := http.NewRequest(http.MethodPost, "https://api.deepseek.com/v1/chat/completions", bytes.NewReader([]byte(`{"hello":"world"}`)))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := rt.RoundTrip(req)
	if err != nil {
		t.Fatalf("expected retry success, got err: %v", err)
	}
	defer resp.Body.Close()
	if calls != 2 || len(seenBodies) != 2 || seenBodies[1] != `{"hello":"world"}` {
		t.Fatalf("expected 2 calls with replayed body, got calls=%d bodies=%v", calls, seenBodies)
	}
	if len(seenClose) != 2 || seenClose[0] || !seenClose[1] {
		t.Fatalf("expected retry to disable keep-alive (Close=true), got seenClose=%v", seenClose)
	}
}

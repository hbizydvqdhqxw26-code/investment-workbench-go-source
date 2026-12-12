package chat

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/capability"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/schema"
)

// writeTruncatedChunkedSSE writes an HTTP/1.1 chunked SSE response with the given data
// events and then abruptly closes the raw TCP socket without the terminating 0-chunk,
// reproducing DeepSeek's mid-stream `error reading stream: unexpected EOF`.
func writeTruncatedChunkedSSE(t *testing.T, w http.ResponseWriter, r *http.Request, chunks ...string) {
	t.Helper()
	// Drain request body before hijacking so Windows closes the socket with FIN (unexpected EOF) rather than RST.
	_, _ = io.Copy(io.Discard, r.Body)
	hj, ok := w.(http.Hijacker)
	if !ok {
		t.Fatal("ResponseWriter does not support hijacking")
	}
	conn, buf, err := hj.Hijack()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_, _ = buf.WriteString("HTTP/1.1 200 OK\r\nContent-Type: text/event-stream\r\nTransfer-Encoding: chunked\r\n\r\n")
	for _, chunk := range chunks {
		frame := fmt.Sprintf("data: %s\n\n", chunk)
		_, _ = fmt.Fprintf(buf, "%x\r\n%s\r\n", len(frame), frame)
	}
	_ = buf.Flush()
	// Close TCP immediately without writing `0\r\n\r\n` so Go's chunkedReader returns io.ErrUnexpectedEOF.
}

func sseDeltaJSON(t *testing.T, delta map[string]any, finish any) string {
	t.Helper()
	raw, err := json.Marshal(map[string]any{
		"id":      "fixture",
		"object":  "chat.completion.chunk",
		"created": 1,
		"model":   "deepseek-flash",
		"choices": []any{map[string]any{
			"index":         0,
			"delta":         delta,
			"finish_reason": finish,
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestRunRetriesMidStreamEOFWithoutReplayingTools(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := requests.Add(1)
		switch n {
		case 1:
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprintf(w, "data: %s\n\n", sseDeltaJSON(t, map[string]any{
				"role":              "assistant",
				"reasoning_content": "step1-reason",
				"content":           "先查时间。",
				"tool_calls": []any{map[string]any{
					"index": 0,
					"id":    "call_time_1",
					"type":  "function",
					"function": map[string]string{
						"name":      "get_current_time",
						"arguments": "{}",
					},
				}},
			}, "tool_calls"))
			fmt.Fprint(w, "data: [DONE]\n\n")
		case 2:
			// Simulate mid-stream disconnect right after reasoning and partial content.
			writeTruncatedChunkedSSE(t, w, r,
				sseDeltaJSON(t, map[string]any{"role": "assistant", "reasoning_content": "partial-thinking-before-drop"}, nil),
				sseDeltaJSON(t, map[string]any{"content": "half-answer"}, nil),
			)
		case 3:
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprintf(w, "data: %s\n\n", sseDeltaJSON(t, map[string]any{
				"role":              "assistant",
				"reasoning_content": "clean-thinking",
			}, nil))
			fmt.Fprintf(w, "data: %s\n\n", sseDeltaJSON(t, map[string]any{
				"content": "FINAL_REPORT",
			}, "stop"))
			fmt.Fprint(w, "data: [DONE]\n\n")
		default:
			t.Errorf("unexpected extra request %d", n)
			http.Error(w, "too many requests", http.StatusInternalServerError)
		}
	}))
	defer server.Close()

	cfg := Config{
		AgentConfigPath: filepath.Join(t.TempDir(), "missing-agent.json"),
		BaseURL:         server.URL,
		APIKey:          "fixture-key",
		Model:           "deepseek-flash",
		Thinking:        true,
		Timeout:         15 * time.Second,
	}

	var mu sync.Mutex
	var events []Event
	stopOpt, _ := adk.WithCancel()
	err := Run(t.Context(), cfg, capability.AnomalySource{}, "", []Turn{{Role: "user", Content: "分析"}}, stopOpt, func(ev Event) {
		mu.Lock()
		defer mu.Unlock()
		events = append(events, ev)
	})
	if err != nil {
		t.Fatalf("expected mid-stream EOF retry to succeed, got err: %v", err)
	}
	if got := requests.Load(); got != 3 {
		t.Fatalf("expected 3 HTTP requests (tool step + dropped attempt + retry), got %d", got)
	}

	// Replay events using the same suffix-rollback contract as chatClient.ts.
	var text, reasoning string
	var toolDone, retryResets int
	var transcript []*schema.Message
	for _, ev := range events {
		switch ev.Type {
		case "delta":
			text += ev.Text
		case "reasoning":
			reasoning += ev.Text
		case "retry_reset":
			retryResets++
			if ev.Attempt != 1 {
				t.Fatalf("expected retry_reset attempt=1, got %d", ev.Attempt)
			}
			if ev.Text != "half-answer" || ev.Reasoning != "partial-thinking-before-drop" {
				t.Fatalf("unexpected retry_reset payload: text=%q reasoning=%q", ev.Text, ev.Reasoning)
			}
			text = strings.TrimSuffix(text, ev.Text)
			reasoning = strings.TrimSuffix(reasoning, ev.Reasoning)
		case "tool":
			if ev.Status != "running" {
				toolDone++
			}
		case "history":
			transcript = ev.Messages
		}
	}
	if retryResets != 1 {
		t.Fatalf("expected 1 retry_reset event, got %d", retryResets)
	}
	if toolDone != 1 {
		t.Fatalf("expected tool to execute exactly once (no replay), got %d", toolDone)
	}
	if text != "先查时间。FINAL_REPORT" {
		t.Fatalf("expected rolled-back text %q, got %q", "先查时间。FINAL_REPORT", text)
	}
	if reasoning != "step1-reasonclean-thinking" {
		t.Fatalf("expected rolled-back reasoning %q, got %q", "step1-reasonclean-thinking", reasoning)
	}
	if len(transcript) != 3 || transcript[2].Content != "FINAL_REPORT" || transcript[2].ReasoningContent != "clean-thinking" {
		t.Fatalf("unexpected clean transcript: %+v", transcript)
	}
}

func TestRunDoesNotRetryNonRetryableHTTP400(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":{"type":"invalid_request_error","message":"bad param"}}`))
	}))
	defer server.Close()

	cfg := Config{
		AgentConfigPath: filepath.Join(t.TempDir(), "missing-agent.json"),
		BaseURL:         server.URL,
		APIKey:          "fixture-key",
		Model:           "deepseek-flash",
		Timeout:         15 * time.Second,
	}
	var resets int
	stopOpt, _ := adk.WithCancel()
	err := Run(t.Context(), cfg, capability.AnomalySource{}, "", []Turn{{Role: "user", Content: "hi"}}, stopOpt, func(ev Event) {
		if ev.Type == "retry_reset" {
			resets++
		}
	})
	if err == nil {
		t.Fatal("expected HTTP 400 error")
	}
	if got := requests.Load(); got != 1 {
		t.Fatalf("HTTP 400 must not be retried, got %d requests", got)
	}
	if resets != 0 {
		t.Fatalf("expected 0 retry_reset events on HTTP 400, got %d", resets)
	}
}

func TestRunMidStreamEOFExhaustsMaxRetriesWithoutFalseReset(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := requests.Add(1)
		writeTruncatedChunkedSSE(t, w, r,
			sseDeltaJSON(t, map[string]any{"role": "assistant", "reasoning_content": fmt.Sprintf("drop-%d", n)}, nil),
		)
	}))
	defer server.Close()

	cfg := Config{
		AgentConfigPath: filepath.Join(t.TempDir(), "missing-agent.json"),
		BaseURL:         server.URL,
		APIKey:          "fixture-key",
		Model:           "deepseek-flash",
		Thinking:        true,
		Timeout:         15 * time.Second,
	}
	var resets []int
	stopOpt, _ := adk.WithCancel()
	err := Run(t.Context(), cfg, capability.AnomalySource{}, "", []Turn{{Role: "user", Content: "hi"}}, stopOpt, func(ev Event) {
		if ev.Type == "retry_reset" {
			resets = append(resets, ev.Attempt)
		}
	})
	if err == nil || !strings.Contains(strings.ToLower(err.Error()), "unexpected eof") {
		t.Fatalf("expected unexpected EOF error after retries exhausted, got %v", err)
	}
	if got := requests.Load(); got != 3 {
		t.Fatalf("expected 3 total attempts (1 initial + 2 retries), got %d", got)
	}
	if len(resets) != 2 || resets[0] != 1 || resets[1] != 2 {
		t.Fatalf("expected retry_reset only for retries 1 and 2 (not final failure), got %v", resets)
	}
}

func TestPrepareFrozenRetriesBeforeContentOnly(t *testing.T) {
	t.Run("retries mid-reasoning EOF before any content", func(t *testing.T) {
		var requests atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if requests.Add(1) == 1 {
				writeTruncatedChunkedSSE(t, w, r,
					sseDeltaJSON(t, map[string]any{"role": "assistant", "reasoning_content": "thinking"}, nil),
				)
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprintf(w, "data: %s\n\n", sseDeltaJSON(t, map[string]any{"role": "assistant", "content": "REPORT_OK"}, "stop"))
			fmt.Fprint(w, "data: [DONE]\n\n")
		}))
		defer server.Close()

		run, err := PrepareFrozen(t.Context(), Config{
			BaseURL:  server.URL,
			APIKey:   "fixture-key",
			Model:    "deepseek-flash",
			Thinking: true,
			Timeout:  15 * time.Second,
		})
		if err != nil {
			t.Fatal(err)
		}
		var out strings.Builder
		stopOpt, _ := adk.WithCancel()
		if err := run(context.Background(), "写复盘", `{"ok":true}`, stopOpt, func(ev Event) {
			if ev.Type == "delta" {
				out.WriteString(ev.Text)
			}
		}); err != nil {
			t.Fatalf("expected frozen retry before content to succeed, got %v", err)
		}
		if out.String() != "REPORT_OK" || requests.Load() != 2 {
			t.Fatalf("got out=%q requests=%d", out.String(), requests.Load())
		}
	})

	t.Run("does not retry once content already streamed", func(t *testing.T) {
		var requests atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			requests.Add(1)
			writeTruncatedChunkedSSE(t, w, r,
				sseDeltaJSON(t, map[string]any{"role": "assistant", "content": "already-streamed"}, nil),
			)
		}))
		defer server.Close()

		run, err := PrepareFrozen(t.Context(), Config{
			BaseURL: server.URL,
			APIKey:  "fixture-key",
			Model:   "deepseek-flash",
			Timeout: 15 * time.Second,
		})
		if err != nil {
			t.Fatal(err)
		}
		stopOpt, _ := adk.WithCancel()
		err = run(context.Background(), "写复盘", `{"ok":true}`, stopOpt, func(Event) {})
		if err == nil {
			t.Fatal("expected error when frozen stream drops after content started")
		}
		if got := requests.Load(); got != 1 {
			t.Fatalf("frozen review must not duplicate streamed progress chunks, got %d requests", got)
		}
	})
}

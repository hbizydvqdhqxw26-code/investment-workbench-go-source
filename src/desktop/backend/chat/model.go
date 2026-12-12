package chat

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/cloudwego/eino-ext/components/model/deepseek"
	"github.com/cloudwego/eino-ext/components/model/openai"
	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/model"
)

// Config is the selected connection as needed for a single turn.
type Config struct {
	AgentConfigPath string
	BaseURL         string
	APIKey          string
	Model           string
	MaxTokens       int
	Temperature     float64
	Timeout         time.Duration
	Thinking        bool
	Proxy           string
	Headers         func() map[string]string
}

func newModel(ctx context.Context, cfg Config) (model.ToolCallingChatModel, error) {
	base := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	address, err := url.Parse(base)
	if err != nil || address.Host == "" || (address.Scheme != "https" && address.Scheme != "http") || address.User != nil {
		return nil, errors.New("模型接口地址无效，请填写 HTTP 或 HTTPS 地址")
	}
	if cfg.Model == "" {
		return nil, errors.New("模型名不能为空")
	}
	host := strings.ToLower(address.Hostname())
	path := strings.ToLower(address.Path)
	if strings.HasSuffix(path, "/messages") || strings.HasSuffix(path, ":generatecontent") || strings.HasSuffix(path, ":streamgeneratecontent") ||
		(host == "api.anthropic.com" && !strings.Contains(path, "/chat/completions")) ||
		(host == "generativelanguage.googleapis.com" && !strings.Contains(path, "/openai")) {
		return nil, errors.New("侧栏当前支持 DeepSeek 和 OpenAI 兼容的 chat/completions，请填写兼容接口地址")
	}
	client, err := modelHTTPClient(cfg)
	if err != nil {
		return nil, err
	}
	if host == "api.deepseek.com" || strings.HasSuffix(host, ".deepseek.com") || strings.HasPrefix(strings.ToLower(cfg.Model), "deepseek-") {
		if cfg.APIKey == "" {
			return nil, errors.New("DeepSeek 连接需要 API Key")
		}
		thinking := "disabled"
		if cfg.Thinking {
			thinking = "enabled"
		}
		return deepseek.NewChatModel(ctx, &deepseek.ChatModelConfig{
			APIKey: cfg.APIKey, BaseURL: base, Model: cfg.Model, HTTPClient: client,
			Temperature: float32(cfg.Temperature), MaxTokens: cfg.MaxTokens,
			ThinkingConfig: &deepseek.ThinkingConfig{Type: thinking},
		})
	}
	// Ollama's OpenAI-compatible route lives under /v1 on a bare local endpoint.
	if address.Port() == "11434" && address.Path == "" {
		base += "/v1"
	}
	temperature := float32(cfg.Temperature)
	options := &openai.ChatModelConfig{APIKey: cfg.APIKey, BaseURL: base, Model: cfg.Model, HTTPClient: client, Temperature: &temperature}
	if cfg.MaxTokens > 0 {
		options.MaxTokens = &cfg.MaxTokens
	}
	return openai.NewChatModel(ctx, options)
}

func modelHTTPClient(cfg Config) (*http.Client, error) {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.IdleConnTimeout = 30 * time.Second
	if cfg.Proxy != "" {
		proxy, err := url.Parse(cfg.Proxy)
		if err != nil || proxy.Host == "" {
			return nil, errors.New("模型连接的代理地址无效")
		}
		transport.Proxy = http.ProxyURL(proxy)
	}
	var roundTripper http.RoundTripper = retryEOFTransport{next: transport}
	if cfg.Headers != nil {
		roundTripper = headerTransport{next: roundTripper, headers: cfg.Headers}
	}
	return &http.Client{Transport: roundTripper, Timeout: cfg.Timeout}, nil
}

type retryEOFTransport struct {
	next http.RoundTripper
}

func isTransientEOF(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	msg := strings.ToLower(err.Error())
	for _, token := range []string{
		"unexpected eof",
		"connection reset",
		"broken pipe",
		"wsarecv",
		"wsasend",
		"tls handshake timeout",
		"http2: server sent goaway",
		"http2: client connection force closed",
		"stream error:",
		"use of closed network connection",
	} {
		if strings.Contains(msg, token) {
			return true
		}
	}
	return false
}

func isRetryableModelErr(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, adk.ErrStreamCanceled) {
		return false
	}
	if isTransientEOF(err) {
		return true
	}
	msg := strings.ToLower(err.Error())
	for _, nonRetryable := range []string{
		"http 400", "http 401", "http 403", "http 404", "http 422",
		"status code: 400", "status code: 401", "status code: 403", "status code: 404", "status code: 422",
		"invalid_request_error", "authentication_error", "permission_error", "not_found_error", "context_length_exceeded",
	} {
		if strings.Contains(msg, nonRetryable) {
			return false
		}
	}
	for _, transient := range []string{
		"http 429", "http 500", "http 502", "http 503", "http 504", "http 529",
		"status code: 429", "status code: 500", "status code: 502", "status code: 503", "status code: 504", "status code: 529",
		"too many requests", "rate_limit", "overloaded", "service unavailable", "bad gateway", "gateway timeout",
	} {
		if strings.Contains(msg, transient) {
			return true
		}
	}
	return false
}

func (t retryEOFTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.next.RoundTrip(req)
	if err == nil || req.Context().Err() != nil || !isTransientEOF(err) {
		return resp, err
	}
	if req.Body != nil && req.GetBody == nil {
		return nil, err
	}
	retryReq := req.Clone(req.Context())
	// Stale keep-alive connections trigger EOF/reset on reuse; force a fresh connection on retry.
	retryReq.Close = true
	if req.GetBody != nil {
		body, bodyErr := req.GetBody()
		if bodyErr != nil {
			return nil, err
		}
		retryReq.Body = body
	}
	timer := time.NewTimer(250 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-req.Context().Done():
		return nil, req.Context().Err()
	case <-timer.C:
	}
	return t.next.RoundTrip(retryReq)
}

type headerTransport struct {
	next    http.RoundTripper
	headers func() map[string]string
}

func (t headerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	for name, value := range t.headers() {
		req.Header.Set(name, value)
	}
	return t.next.RoundTrip(req)
}

package market

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strings"
	"syscall"
	"time"

	"github.com/go-resty/resty/v2"
)

// isTransientNetworkErr reports dead-socket / single-attempt stall errors where
// retrying an idempotent GET on a fresh connection within the outer budget is safe.
// HTTP responses (4xx/5xx), rate-limiter waits, and outer context cancellation are excluded.
func isTransientNetworkErr(err error, outerCtx, attemptCtx context.Context, skipErr error) bool {
	if err == nil || outerCtx.Err() != nil {
		return false
	}
	if skipErr != nil && errors.Is(err, skipErr) {
		return false
	}
	if attemptCtx.Err() != nil && outerCtx.Err() == nil {
		return true
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.EPIPE) {
		return true
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "connection reset") ||
		strings.Contains(msg, "broken pipe") ||
		strings.Contains(msg, "tls handshake timeout") ||
		strings.Contains(msg, "unexpected eof")
}

// withAttemptRetry bounds each single upstream GET attempt so a stalled TCP/TUN
// connection cannot consume an entire 28s-115s dataset budget, and retries once
// on transient network stalls while the outer context still has budget.
func withAttemptRetry(ctx context.Context, attemptTimeout time.Duration, skipErr error, fn func(context.Context) ([]byte, error)) ([]byte, error) {
	const maxAttempts = 2
	const retryBackoff = time.Second / 5
	const minRetryWindow = time.Second / 2
	var lastErr error
	for attempt := 0; attempt < maxAttempts; attempt++ {
		attemptCtx, cancel := ctx, context.CancelFunc(func() {})
		if attemptTimeout > 0 {
			attemptCtx, cancel = context.WithTimeout(ctx, attemptTimeout)
		}
		body, err := fn(attemptCtx)
		transient := isTransientNetworkErr(err, ctx, attemptCtx, skipErr)
		cancel()
		if err == nil {
			return body, nil
		}
		lastErr = err
		if attempt+1 >= maxAttempts || !transient {
			break
		}
		if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) < minRetryWindow {
			break
		}
		timer := time.NewTimer(retryBackoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, lastErr
		case <-timer.C:
		}
	}
	return nil, lastErr
}

// ReadMarketJSONWithRetry reads a public JSON endpoint with a per-attempt deadline
// and a single retry on transient socket/timeout stalls.
func ReadMarketJSONWithRetry(ctx context.Context, client *resty.Client, u *url.URL, referer string, attemptTimeout time.Duration, skipErr error) ([]byte, error) {
	return withAttemptRetry(ctx, attemptTimeout, skipErr, func(attemptCtx context.Context) ([]byte, error) {
		body, _, err := ReadMarketJSON(attemptCtx, client, u, referer)
		return body, err
	})
}

func ReadMarketJSON(ctx context.Context, client *resty.Client, u *url.URL, referer string) (body []byte, retryRoute bool, err error) {
	source := u.Host + u.EscapedPath()
	resp, err := client.R().SetContext(ctx).
		SetHeader("User-Agent", omUA).
		SetHeader("Referer", referer).
		SetHeader("Accept", "application/json, text/plain, */*").
		Get(u.String())
	if err != nil {
		// Preserve timeout/cancellation identity and avoid including query values.
		if urlErr, ok := err.(*url.Error); ok {
			err = urlErr.Err
		}
		return nil, true, fmt.Errorf("%s: %w", source, err)
	}
	if !resp.IsSuccess() {
		code := resp.StatusCode()
		gatewayErr := code == http.StatusBadGateway || code == http.StatusServiceUnavailable || code == http.StatusGatewayTimeout
		return nil, gatewayErr, fmt.Errorf("%s: HTTP %d", source, code)
	}
	body = bytes.TrimSpace(bytes.TrimPrefix(resp.Body(), []byte{0xef, 0xbb, 0xbf}))
	if len(body) == 0 {
		return nil, false, fmt.Errorf("%s: 响应为空", source)
	}
	if u.Scheme == "https" && u.Host == thsBoardMinuteHost {
		path, prefixOK := strings.CutPrefix(u.EscapedPath(), thsBoardMinutePath)
		digits, suffixOK := strings.CutSuffix(path, thsBoardMinuteSuffix)
		if _, codeOK := contract.ParseTHSBoardCode(digits + ".TI"); prefixOK && suffixOK && codeOK {
			body = unwrapTHSBoardJSONP(body, "bk_"+digits)
		}
	}
	if !json.Valid(body) || (body[0] != '{' && body[0] != '[') {
		contentType, _, _ := mime.ParseMediaType(resp.Header().Get("Content-Type"))
		if contentType == "text/html" || len(body) > 0 && body[0] == '<' {
			return nil, false, fmt.Errorf("%s: HTTP %d 返回 HTML，预期 JSON", source, resp.StatusCode())
		}
		return nil, false, fmt.Errorf("%s: HTTP %d 响应不是有效 JSON", source, resp.StatusCode())
	}
	return body, false, nil
}

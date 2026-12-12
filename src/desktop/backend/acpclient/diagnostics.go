package acpclient

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync/atomic"

	acp "github.com/caelis-labs/acp-go-sdk"
)

type Operation string

const (
	opLaunch          Operation = "launch"
	opInitialize      Operation = "initialize"
	opNew             Operation = "session/new"
	opLoad            Operation = "session/load"
	opResume          Operation = "session/resume"
	opPrompt          Operation = "session/prompt"
	opCancel          Operation = "session/cancel"
	opSetConfig       Operation = "session/set_config_option"
	opSetMode         Operation = "session/set_mode"
	opClose           Operation = "close"
	opDisconnect      Operation = "disconnect"
	opSDKNotification Operation = "sdk_notification_rejected"
)

// Diagnostic contains only locally defined operations, protocol codes and
// counters. Arbitrary stderr bytes, RPC error details, argv and env never
// reach the diagnostic sink.
type Diagnostic struct {
	Operation   Operation
	RPCCode     int
	StderrBytes uint64
}

type safeOperationError struct {
	op    Operation
	code  int
	cause error
}

func (e *safeOperationError) Error() string {
	if e.code != 0 {
		return fmt.Sprintf("ACP %s failed (RPC code %d)", e.op, e.code)
	}
	if e.cause != nil {
		return fmt.Sprintf("ACP %s: %s", e.op, e.cause)
	}
	return fmt.Sprintf("ACP %s failed", e.op)
}

func (e *safeOperationError) Unwrap() error { return e.cause }

func rpcCode(err error) int {
	var request *acp.RequestError
	if errors.As(err, &request) {
		return request.Code
	}
	return 0
}

type stderrCounter struct{ bytes atomic.Uint64 }

func (s *stderrCounter) Write(p []byte) (int, error) {
	s.bytes.Add(uint64(len(p)))
	return len(p), nil
}

type sdkDiagnostics struct{ emit func(Diagnostic) }

func (h sdkDiagnostics) Enabled(_ context.Context, level slog.Level) bool {
	return level >= slog.LevelWarn
}
func (h sdkDiagnostics) WithAttrs(_ []slog.Attr) slog.Handler { return h }
func (h sdkDiagnostics) WithGroup(_ string) slog.Handler      { return h }
func (h sdkDiagnostics) Handle(_ context.Context, record slog.Record) error {
	if record.Message == "notification handler failed" {
		h.emit(Diagnostic{Operation: opSDKNotification})
	}
	return nil
}

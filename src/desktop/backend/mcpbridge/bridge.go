package mcpbridge

import (
	"context"
	"encoding/json"
	"errors"
)

// UIExecutor is supplied by the desktop host. It must dispatch through the
// application's AI command path (validation, confirmation, and auditing).
// Calls may be concurrent. Honor cancellation while waiting for the UI and
// return a bounded result intended for the MCP caller.
type UIExecutor interface {
	ExecUI(ctx context.Context, cmdID string, params json.RawMessage) (json.RawMessage, error)
}

var (
	ErrDesktopUnavailable = errors.New("Guanlan desktop is not running or its UI bridge is unavailable")
	ErrUnauthorized       = errors.New("Guanlan UI bridge rejected the calling credential")
	ErrCommandNotAllowed  = errors.New("Guanlan UI bridge does not allow this command")
	ErrBadArguments       = errors.New("Guanlan UI command requires a valid ID and a JSON object within the size limit")
	ErrCommandFailed      = errors.New("Guanlan desktop rejected the command or could not execute it")
	ErrCallUnconfirmed    = errors.New("Guanlan UI bridge disconnected before confirming the result")
	ErrResultUnavailable  = errors.New("Guanlan desktop returned no usable result; the command may already have executed")
)

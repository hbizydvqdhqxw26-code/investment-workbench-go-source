package mcpbridge

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/Microsoft/go-winio"
)

// CallDesktopUI reads the current Windows-user-protected endpoint on every
// invocation, so a running MCP process can follow desktop restarts.
func CallDesktopUI(ctx context.Context, cmdID string, params json.RawMessage) (json.RawMessage, error) {
	ep, err := readEndpoint()
	if err != nil {
		return nil, err
	}
	return invoke(ctx, ep, cmdID, params)
}

func invoke(parent context.Context, ep endpoint, cmdID string, params json.RawMessage) (json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(parent, callTimeout)
	defer cancel()
	if !commandIDPattern.MatchString(cmdID) {
		return nil, ErrBadArguments
	}
	if len(params) == 0 {
		params = json.RawMessage("{}")
	}
	if !jsonObject(params) {
		return nil, ErrBadArguments
	}
	conn, err := winio.DialPipeContext(ctx, pipePrefix+ep.ID)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		// A stale endpoint in the launcher directory is expected when the
		// desktop is closed. Never attempt to start a desktop here.
		return nil, ErrDesktopUnavailable
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()

	if err := writeFrame(conn, request{Token: ep.Token, CommandID: cmdID, Params: params}); err != nil {
		if errors.Is(err, ErrBadArguments) {
			return nil, err
		}
		return nil, unconfirmed(ctx)
	}
	var response reply
	if err := decodeFrame(conn, &response); err != nil {
		return nil, unconfirmed(ctx)
	}
	switch response.Code {
	case replyOK:
		if len(response.Result) != 0 {
			return response.Result, nil
		}
	case replyUnauthorized:
		return nil, ErrUnauthorized
	case replyNotAllowed:
		return nil, ErrCommandNotAllowed
	case replyBadArguments:
		return nil, ErrBadArguments
	case replyCommandFailed:
		return nil, ErrCommandFailed
	case replyResultUnavailable:
		return nil, ErrResultUnavailable
	}
	return nil, ErrCallUnconfirmed
}

func unconfirmed(ctx context.Context) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return ErrCallUnconfirmed
}

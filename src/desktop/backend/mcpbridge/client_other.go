//go:build !windows

package mcpbridge

import (
	"context"
	"encoding/json"
)

func CallDesktopUI(context.Context, string, json.RawMessage) (json.RawMessage, error) {
	return nil, ErrDesktopUnavailable
}

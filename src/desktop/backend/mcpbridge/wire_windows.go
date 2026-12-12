package mcpbridge

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"regexp"
	"time"
)

const (
	pipePrefix     = `\\.\pipe\guanlan-mcp-`
	maxFrameBytes  = 128 * 1024
	maxConnections = 16
	callTimeout    = 30 * time.Second
)

var commandIDPattern = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9._-]{0,127}$`)

type endpoint struct {
	ID    string `json:"id"`
	Token string `json:"token"`
}

type request struct {
	Token     string          `json:"token"`
	CommandID string          `json:"commandId"`
	Params    json.RawMessage `json:"params"`
}

type replyCode string

const (
	replyOK                replyCode = "ok"
	replyUnauthorized      replyCode = "unauthorized"
	replyNotAllowed        replyCode = "not_allowed"
	replyBadArguments      replyCode = "bad_arguments"
	replyCommandFailed     replyCode = "command_failed"
	replyResultUnavailable replyCode = "result_unavailable"
)

type reply struct {
	Code   replyCode       `json:"code"`
	Result json.RawMessage `json:"result,omitempty"`
}

func decodeFrame(src io.Reader, dst any) error {
	record, err := bufio.NewReaderSize(src, maxFrameBytes+1).ReadSlice('\n')
	if err != nil {
		return err
	}
	return json.Unmarshal(record, dst)
}

func writeFrame(dst io.Writer, value any) error {
	record, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if len(record) > maxFrameBytes {
		return ErrBadArguments
	}
	record = append(record, '\n')
	n, err := dst.Write(record)
	if err == nil && n != len(record) {
		return io.ErrShortWrite
	}
	return err
}

func jsonObject(raw json.RawMessage) bool {
	raw = bytes.TrimSpace(raw)
	return len(raw) > 0 && raw[0] == '{' && json.Valid(raw)
}

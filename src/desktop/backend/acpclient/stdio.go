package acpclient

import (
	"bufio"
	"context"
	"io"

	acp "github.com/caelis-labs/acp-go-sdk"
	"github.com/caelis-labs/acp-go-sdk/transport/stdio"
)

const utf8BOM = "\xef\xbb\xbf"

// Some Windows launchers emit a UTF-8 signature before the first byte of
// protocol output. Strip only that signature, leaving framing to the SDK.
type agentOutput struct {
	io.ReadCloser
	reader  *bufio.Reader
	atStart bool
}

func (r *agentOutput) Read(p []byte) (int, error) {
	if r.atStart && len(p) != 0 {
		r.atStart = false
		if prefix, _ := r.reader.Peek(len(utf8BOM)); string(prefix) == utf8BOM {
			_, _ = r.reader.Discard(len(utf8BOM))
		}
	}
	return r.reader.Read(p)
}

func startClient(ctx context.Context, client acp.Client, command stdio.Command, options acp.ConnectionOptions) (*stdio.ClientProcess, error) {
	process, err := stdio.Start(ctx, command)
	if err != nil {
		return nil, err
	}
	output := process.Output()
	conn, err := acp.NewClientSideConnectionWithOptions(client, process.Input(), &agentOutput{
		ReadCloser: output, reader: bufio.NewReader(output), atStart: true,
	}, options)
	if err != nil {
		_ = process.Close()
		return nil, err
	}
	return &stdio.ClientProcess{Connection: conn, Process: process}, nil
}

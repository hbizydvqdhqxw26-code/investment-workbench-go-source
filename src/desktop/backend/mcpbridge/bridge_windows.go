package mcpbridge

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"
)

// Bridge owns one desktop instance's pipe. Close drains all accepted calls.
// Publish its launcher after the desktop can accept AI command requests.
type Bridge struct {
	publishMu    sync.Mutex
	publishedDir string
	endpoint     endpoint
	executor     UIExecutor
	allowed      []string
	listener     net.Listener
	cancel       context.CancelFunc
	done         chan struct{}
}

// Listen starts a local, Windows-user-scoped pipe. Only explicitly listed
// command IDs can reach the desktop executor.
func Listen(ctx context.Context, executor UIExecutor, allowed []string) (*Bridge, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if executor == nil || len(allowed) == 0 {
		return nil, errors.New("Guanlan UI bridge requires an executor and explicit command IDs")
	}
	for _, id := range allowed {
		if !commandIDPattern.MatchString(id) {
			return nil, ErrBadArguments
		}
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, fmt.Errorf("resolve Windows user for Guanlan UI bridge: %w", err)
	}
	var id [16]byte
	var token [32]byte
	rand.Read(id[:])
	rand.Read(token[:])
	ep := endpoint{ID: hex.EncodeToString(id[:]), Token: hex.EncodeToString(token[:])}
	listener, err := winio.ListenPipe(pipePrefix+ep.ID, &winio.PipeConfig{
		SecurityDescriptor: "D:P(A;;GA;;;" + user.User.Sid.String() + ")",
	})
	if err != nil {
		return nil, fmt.Errorf("listen on Guanlan UI pipe: %w", err)
	}
	ctx, cancel := context.WithCancel(ctx)
	b := &Bridge{
		endpoint: ep,
		executor: executor,
		allowed:  slices.Clone(allowed),
		listener: listener,
		cancel:   cancel,
		done:     make(chan struct{}),
	}
	go b.serve(ctx)
	return b, nil
}

func (b *Bridge) Close() error {
	b.cancel()
	<-b.done
	b.publishMu.Lock()
	defer b.publishMu.Unlock()
	if b.publishedDir != "" {
		ep, err := readEndpointAt(b.publishedDir)
		if err == nil && ep.ID == b.endpoint.ID {
			if err := os.Remove(filepath.Join(b.publishedDir, endpointName)); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
	}
	return nil
}

func (b *Bridge) serve(ctx context.Context) {
	closePipe := sync.OnceFunc(func() { _ = b.listener.Close() })
	stop := context.AfterFunc(ctx, closePipe)
	var active sync.WaitGroup
	slots := make(chan struct{}, maxConnections)
	for ctx.Err() == nil {
		conn, err := b.listener.Accept()
		if err != nil {
			break
		}
		select {
		case slots <- struct{}{}:
			active.Go(func() {
				defer func() { <-slots }()
				b.serveCall(ctx, conn)
			})
		default:
			_ = conn.Close()
		}
	}
	b.cancel()
	closePipe()
	stop()
	active.Wait()
	close(b.done)
}

func (b *Bridge) serveCall(parent context.Context, conn net.Conn) {
	defer conn.Close()
	ctx, cancel := context.WithTimeout(parent, callTimeout)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()

	var req request
	if err := decodeFrame(conn, &req); err != nil {
		return
	}
	if subtle.ConstantTimeCompare([]byte(req.Token), []byte(b.endpoint.Token)) != 1 {
		_ = writeFrame(conn, reply{Code: replyUnauthorized})
		return
	}
	if !slices.Contains(b.allowed, req.CommandID) {
		_ = writeFrame(conn, reply{Code: replyNotAllowed})
		return
	}
	if !jsonObject(req.Params) {
		_ = writeFrame(conn, reply{Code: replyBadArguments})
		return
	}
	if ctx.Err() != nil {
		return
	}

	// The client sends exactly one frame. Its next write or disconnect
	// cancels the executor while it is waiting for UI confirmation.
	disconnected := make(chan struct{})
	go func() {
		defer close(disconnected)
		var extra [1]byte
		_, _ = conn.Read(extra[:])
		cancel()
	}()
	defer func() {
		_ = conn.Close()
		<-disconnected
	}()

	result, err := b.executor.ExecUI(ctx, req.CommandID, req.Params)
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		_ = writeFrame(conn, reply{Code: replyCommandFailed})
		return
	}
	if result == nil {
		result = json.RawMessage("null")
	}
	if !json.Valid(result) || len(result) >= maxFrameBytes {
		_ = writeFrame(conn, reply{Code: replyResultUnavailable})
		return
	}
	if err := writeFrame(conn, reply{Code: replyOK, Result: result}); errors.Is(err, ErrBadArguments) {
		_ = writeFrame(conn, reply{Code: replyResultUnavailable})
	}
}

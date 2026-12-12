// Package client calls the standalone market data tools from Go.
package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"runtime/debug"
	"sync"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/capability"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/capability/mcpserver"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/internal/product"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/tidwall/gjson"
)

type Options struct {
	DataDir   string
	ConfigDir string
	Offline   bool
	Writable  bool
}

type Client struct {
	options Options
	closed  bool
}

// profile 是本进程唯一的产品配置。同一写模式（只读 / 可写）的调用并发执行、共用一个已打开的产品会话；
// 换模式时等在途调用结束再重开。会话一直开到最后一个 Client 关闭（没有行情库时不留，下次调用重新探测）。
var profile = struct {
	sync.Mutex
	cond     *sync.Cond
	options  Options
	open     int
	active   int
	writable bool
	session  *product.Session
	release  func() error
}{}

func init() { profile.cond = sync.NewCond(&profile.Mutex) }

// Open reserves the process profile. The data directory is opened when queried.
func Open(opts Options) (*Client, error) {
	var err error
	opts.DataDir, err = product.CheckedDataDir(opts.DataDir)
	if err != nil {
		return nil, err
	}
	if opts.ConfigDir == "" {
		opts.ConfigDir = product.DefaultConfigDir()
	} else if opts.ConfigDir, err = filepath.Abs(opts.ConfigDir); err != nil {
		return nil, err
	}
	profile.Lock()
	defer profile.Unlock()
	if profile.open > 0 && opts != profile.options {
		return nil, errors.New("guanlan-data 已打开，不能在同一进程打开不同配置")
	}
	profile.options = opts
	profile.open++
	return &Client{options: opts}, nil
}

// Close releases this handle; the last one waits for outstanding tool calls and closes the market store.
func (c *Client) Close() error {
	profile.Lock()
	defer profile.Unlock()
	if c.closed {
		return nil
	}
	c.closed = true
	profile.open--
	if profile.open > 0 {
		return nil
	}
	for profile.active > 0 {
		profile.cond.Wait()
	}
	return releaseSession()
}

// releaseSession 关掉缓存的产品会话；调用方持有 profile 锁且没有在途调用。
func releaseSession() error {
	if profile.release == nil {
		return nil
	}
	err := profile.release()
	profile.session, profile.release = nil, nil
	return err
}

// acquire 取得指定写模式的产品会话，返回调用结束时要执行的释放函数。
func (c *Client) acquire(ctx context.Context, writable bool) (*product.Session, func(), error) {
	profile.Lock()
	defer profile.Unlock()
	for profile.active > 0 && profile.writable != writable {
		profile.cond.Wait()
	}
	if c.closed {
		return nil, nil, errors.New("guanlan-data client is closed")
	}
	if profile.release != nil && (profile.writable != writable || profile.session.Store == nil) {
		if err := releaseSession(); err != nil {
			return nil, nil, err
		}
	}
	if profile.release == nil {
		s, release, err := product.Open(ctx, product.Options{
			DataDir: c.options.DataDir, ConfigDir: c.options.ConfigDir, Writable: writable,
		}, productVersion())
		if err != nil {
			return nil, nil, err
		}
		profile.session, profile.release, profile.writable = s, release, writable
	}
	profile.active++
	return profile.session, func() {
		profile.Lock()
		profile.active--
		profile.cond.Broadcast()
		profile.Unlock()
	}, nil
}

// Query returns the C06 JSON of an MCP tool call, including unavailable packets.
func (c *Client) Query(ctx context.Context, op string, args json.RawMessage) (json.RawMessage, error) {
	return c.call(ctx, op, args, c.options.Offline, c.options.Writable && !c.options.Offline)
}

// Plan runs the tool offline and reports the inputs it could resolve locally.
func (c *Client) Plan(ctx context.Context, op string, args json.RawMessage) (json.RawMessage, error) {
	ctx, recorder := resolve.WithResolutionRecord(ctx)
	if _, err := c.call(ctx, op, args, true, false); err != nil {
		return nil, err
	}
	return capability.DataPlanPacket(map[string]any{"tool": op}, recorder.Report()).JSON()
}

// Prepare returns the tool result and the keys written or still missing.
func (c *Client) Prepare(ctx context.Context, op string, args json.RawMessage) (json.RawMessage, resolve.ResolutionReport, error) {
	if !c.options.Writable || c.options.Offline {
		return nil, resolve.ResolutionReport{}, errors.New("Prepare requires online access and a writable store")
	}
	ctx, recorder := resolve.WithResolutionRecord(resolve.WithPreparation(ctx))
	raw, err := c.call(ctx, op, args, false, true)
	return raw, recorder.Report(), err
}

func (c *Client) call(ctx context.Context, op string, args json.RawMessage, offline, writable bool) (json.RawMessage, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(args) == 0 {
		args = json.RawMessage("{}")
	}
	if !json.Valid(args) {
		return nil, errors.New("tool arguments must be valid JSON")
	}
	s, done, err := c.acquire(ctx, writable)
	if err != nil {
		return nil, err
	}
	defer done()
	if s.Warning != "" && resolve.Preparing(ctx) {
		return nil, fmt.Errorf("Prepare cannot write the market store: %s", s.Warning)
	}
	server := mcpserver.New(capability.AnomalySource{})
	mcpserver.UseProfile(server, offline, s.Warning)
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	ss, err := server.Connect(ctx, serverTransport, nil)
	if err != nil {
		return nil, err
	}
	defer ss.Close()
	peer := mcp.NewClient(&mcp.Implementation{Name: "guanlan-data-client", Version: "1"}, nil)
	cs, err := peer.Connect(ctx, clientTransport, nil)
	if err != nil {
		return nil, err
	}
	defer cs.Close()
	result, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: op, Arguments: args})
	if err != nil {
		return nil, err
	}
	if len(result.Content) == 1 {
		if body, ok := result.Content[0].(*mcp.TextContent); ok {
			raw := json.RawMessage(body.Text)
			if contract.ValidatePacket(raw) == nil {
				resolve.RecordResult(ctx, gjson.GetBytes(raw, "status").String())
				return raw, nil
			}
		}
	}
	return nil, fmt.Errorf("%s did not return a C06 packet", op)
}

func productVersion() string {
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, dep := range info.Deps {
			if dep.Path == "github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata" {
				return dep.Version
			}
		}
	}
	return "dev"
}

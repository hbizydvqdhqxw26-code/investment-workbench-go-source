package chat

import (
	"context"
	"io"
	"strings"
	"time"

	files "github.com/cloudwego/eino/adk/middlewares/filesystem"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"
)

// Local market tools already publish their original C06 receipts. Trace the
// remaining Eino tools separately without treating their results as C06 data.
func otherToolTrace(emit func(Event), marketTools map[string]bool) compose.ToolMiddleware {
	invokable := func(next compose.InvokableToolEndpoint) compose.InvokableToolEndpoint {
		return func(ctx context.Context, input *compose.ToolInput) (*compose.ToolOutput, error) {
			if marketTools[input.Name] {
				return next(ctx, input)
			}
			event, finish := startOtherTool(input, emit)
			out, err := next(ctx, input)
			if err != nil {
				finish(event, "", err)
				return nil, err
			}
			finish(event, out.Result, nil)
			return out, nil
		}
	}
	streamable := func(next compose.StreamableToolEndpoint) compose.StreamableToolEndpoint {
		return func(ctx context.Context, input *compose.ToolInput) (*compose.StreamToolOutput, error) {
			if marketTools[input.Name] {
				return next(ctx, input)
			}
			event, finish := startOtherTool(input, emit)
			out, err := next(ctx, input)
			if err != nil {
				finish(event, "", err)
				return nil, err
			}
			output, sender := schema.Pipe[string](1)
			go func() {
				defer sender.Close()
				defer out.Result.Close()
				var content strings.Builder
				for {
					next, err := out.Result.Recv()
					if err == io.EOF {
						finish(event, content.String(), nil)
						return
					}
					if err != nil {
						finish(event, "", err)
						_ = sender.Send("", err)
						return
					}
					content.WriteString(next)
					if sender.Send(next, nil) {
						return
					}
				}
			}()
			return &compose.StreamToolOutput{Result: output}, nil
		}
	}
	return compose.ToolMiddleware{Invokable: invokable, Streamable: streamable}
}

func startOtherTool(input *compose.ToolInput, emit func(Event)) (Event, func(Event, string, error)) {
	started := time.Now()
	event := Event{Type: "tool", Name: input.Name, CallID: input.CallID, Args: input.Arguments, Status: "running"}
	emit(event)
	return event, func(event Event, result string, err error) {
		ms := time.Since(started).Milliseconds()
		event.MS = &ms
		if err != nil {
			event.Status, event.Error = "error", err.Error()
		} else {
			event.Status, event.Result = "ok", result
			event.ResultRef = toolResultRef(event.Name, event.Args, result)
			// The official shell tool returns a process failure as result text.
			if event.Name == files.ToolNameExecute {
				for _, line := range strings.Split(result, "\n") {
					if strings.HasPrefix(line, "[Command failed with exit code ") {
						event.Status, event.Error = "error", line
						break
					}
				}
			}
		}
		emit(event)
	}
}

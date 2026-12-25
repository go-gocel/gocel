package exec

import (
	"context"
	"errors"
	"github.com/go-gocel/gocel/extension"
	"github.com/go-gocel/gocel/internal/loop/hooks"
	"github.com/go-gocel/gocel/internal/loop/runctx"
	"github.com/go-gocel/gocel/internal/obs"
	"github.com/go-gocel/gocel/internal/toolkit"
	"github.com/go-gocel/gocel/model"
	"io"
	"log/slog"
	"sync/atomic"
	"time"
)

// ── Execution methods ───────────────────────────────────────────────────

// injectTools prepends the runtime's tool list as a GenOption when the caller
// did not already supply one — the single place tools reach the model request.
//
// injectTools 在调用方未自带工具选项时，把 runtime 的工具列表前置为 GenOption
// ——工具进入模型请求的唯一位置。
func (rt *Executor) injectTools(ctx context.Context, opts []model.GenOption) []model.GenOption {
	var cfg model.GenConfig
	cfg.Apply(opts)
	if cfg.Tools == nil && rt.tools != nil {
		if listed := rt.tools.List(ctx); len(listed) > 0 {
			opts = append([]model.GenOption{model.WithTools(toolkit.FromCallables(listed))}, opts...)
		}
	}
	return opts
}

// CallModel calls the model with the given messages and generation options.
// The executor itself performs one attempt and runs the interceptor chain
// (OnInterceptor); retry/breaker/limiter interceptors live there, while the
// React loop owns the outer retryable-ModelError retry budget and its events.
//
// CallModel 用给定消息与生成选项调用模型。执行器自身只尝试一次并运行拦截器链
// （OnInterceptor）；重试/熔断/限流拦截器住在链上，而 React 循环拥有外层可重试
// ModelError 的重试预算与事件。
func (rt *Executor) CallModel(ctx context.Context, runCtx runctx.RunContext, msgs []*model.Message, opts ...model.GenOption) (*model.Message, *model.TokenUsage, error) {
	if rt == nil || rt.model == nil {
		return nil, nil, ErrNilModel
	}
	if runCtx != nil {
		ctx = obs.ContextWithLogger(ctx, runCtx.Logger())
	}

	start := time.Now()
	opts = rt.injectTools(ctx, opts)
	var gen model.GenConfig
	gen.Apply(opts)
	rt.logRun(runCtx, ctx, slog.LevelInfo, "model call started",
		slog.Any(obs.KeyModel, modelName(rt.model)),
		slog.Any(obs.KeyMessageCount, len(msgs)),
		slog.Any("tools", len(gen.Tools)),
		slog.Any("stream", false))
	rt.logMessages(runCtx, ctx, "model_request", msgs)

	call := &extension.Call{Kind: extension.CallKindModel, Messages: msgs, Opts: opts}
	hooks.StampCall(ctx, runCtx, call)
	terminal := func(ctx context.Context, c *extension.Call) (*extension.CallResult, error) {
		if runCtx != nil {
			ctx = obs.ContextWithLogger(ctx, runCtx.Logger())
		}
		t0 := time.Now()
		resp, usage, err := rt.model.Generate(ctx, c.Messages, c.Opts...)
		attrs := []slog.Attr{
			slog.Any(obs.KeyModel, modelName(rt.model)),
			slog.Any("call_kind", "generate"),
			obs.Duration(t0),
		}
		attrs = append(attrs, messageSummary(resp)...)
		attrs = append(attrs, usageAttrs(usage)...)
		attrs = append(attrs, obs.Err(err)...)
		if err != nil {
			rt.logRun(runCtx, ctx, slog.LevelError, "model provider generate failed", attrs...)
			return nil, err
		}
		rt.logRun(runCtx, ctx, slog.LevelInfo, "model provider generate finished", attrs...)
		return &extension.CallResult{Message: resp, Usage: usage}, nil
	}
	res, err := toolkit.DispatchCall(runCtx, rt.hooks.Interceptors(), terminal)(ctx, call)
	if err != nil {
		rt.logRun(runCtx, ctx, slog.LevelError, "model call failed",
			append([]slog.Attr{
				slog.Any(obs.KeyModel, modelName(rt.model)),
				slog.Any(obs.KeyMessageCount, len(msgs)),
				obs.Duration(start),
			}, obs.Err(err)...)...)
		return nil, nil, err
	}
	if res == nil {
		rt.logRun(runCtx, ctx, slog.LevelWarn, "model call returned nil result",
			slog.Any(obs.KeyModel, modelName(rt.model)),
			obs.Duration(start))
		return nil, nil, nil
	}
	return res.Message, res.Usage, nil
}

// CallModelStream starts a streaming model call, returning a StreamReader.
// It runs through the interceptor chain (OnInterceptor).
//
// CallModelStream 启动流式模型调用，返回 StreamReader，经过拦截器链
// （OnInterceptor）。
func (rt *Executor) CallModelStream(ctx context.Context, runCtx runctx.RunContext, msgs []*model.Message, opts ...model.GenOption) (model.StreamReader, error) {
	if rt == nil || rt.model == nil {
		return nil, ErrNilModel
	}
	if runCtx != nil {
		ctx = obs.ContextWithLogger(ctx, runCtx.Logger())
	}

	start := time.Now()
	opts = rt.injectTools(ctx, opts)
	var gen model.GenConfig
	gen.Apply(opts)
	rt.logRun(runCtx, ctx, slog.LevelInfo, "model call started",
		slog.Any(obs.KeyModel, modelName(rt.model)),
		slog.Any(obs.KeyMessageCount, len(msgs)),
		slog.Any("tools", len(gen.Tools)),
		slog.Any("stream", true))
	rt.logMessages(runCtx, ctx, "model_request_stream", msgs)

	call := &extension.Call{Kind: extension.CallKindModel, Messages: msgs, Opts: opts, Streaming: true}
	hooks.StampCall(ctx, runCtx, call)
	terminal := func(ctx context.Context, c *extension.Call) (*extension.CallResult, error) {
		if runCtx != nil {
			ctx = obs.ContextWithLogger(ctx, runCtx.Logger())
		}
		t0 := time.Now()
		raw, err := rt.model.Stream(ctx, c.Messages, c.Opts...)
		attrs := []slog.Attr{
			slog.Any(obs.KeyModel, modelName(rt.model)),
			slog.Any("call_kind", "stream_open"),
			obs.Duration(t0),
		}
		attrs = append(attrs, obs.Err(err)...)
		if err != nil {
			rt.logRun(runCtx, ctx, slog.LevelError, "model provider stream open failed", attrs...)
			return nil, err
		}
		rt.logRun(runCtx, ctx, slog.LevelInfo, "model provider stream opened", attrs...)
		return &extension.CallResult{Reader: &eofCloseReader{raw: raw}}, nil
	}
	res, err := toolkit.DispatchCall(runCtx, rt.hooks.Interceptors(), terminal)(ctx, call)
	if err != nil {
		rt.logRun(runCtx, ctx, slog.LevelError, "stream model call failed",
			append([]slog.Attr{
				slog.Any(obs.KeyModel, modelName(rt.model)),
				slog.Any(obs.KeyMessageCount, len(msgs)),
				obs.Duration(start),
			}, obs.Err(err)...)...)
		return nil, err
	}
	if res == nil || res.Reader == nil {
		err := errors.New("interceptor chain returned no stream reader")
		rt.logRun(runCtx, ctx, slog.LevelError, "stream model call returned no reader",
			append([]slog.Attr{
				slog.Any(obs.KeyModel, modelName(rt.model)),
				obs.Duration(start),
			}, obs.Err(err)...)...)
		return nil, err
	}
	return res.Reader, nil
}

// eofCloseReader wraps a raw StreamReader so the underlying stream is released
// at end-of-stream: Close() after EOF is a no-op, so without this a caller that
// stops at EOF would leak the HTTP body/connection. Observation/rewrite now
// lives on the interceptor chain, so this wrapper carries no hooks.
//
// eofCloseReader 包装裸 StreamReader，在流结束时释放底层流：EOF 后 Close() 为空
// 操作，故若不做，停在 EOF 的调用方会泄漏 HTTP body/连接。观测/改写已归于拦截器
// 链，故本包装不携带任何钩子。
type eofCloseReader struct {
	raw    model.StreamReader
	closed atomic.Bool
}

// Recv receives the next stream chunk, releasing the underlying stream at EOF.
// Recv 接收下一个流分片，在 EOF 时释放底层流。
func (r *eofCloseReader) Recv() (*model.Message, error) {
	chunk, err := r.raw.Recv()
	if err != nil && errors.Is(err, io.EOF) && !r.closed.Swap(true) {
		_ = r.raw.Close()
	}
	return chunk, err
}

// Close closes the underlying stream; repeated calls are no-ops.
// Close 关闭底层流；重复调用为空操作。
func (r *eofCloseReader) Close() error {
	if !r.closed.Swap(true) {
		return r.raw.Close()
	}
	return nil
}

// Done returns the channel that signals stream completion.
// Done 返回标识流结束的通道。
func (r *eofCloseReader) Done() <-chan struct{} { return r.raw.Done() }

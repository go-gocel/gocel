package exec

import (
	"context"
	"github.com/go-gocel/gocel/internal/loop/runctx"
	"github.com/go-gocel/gocel/internal/obs"
	"github.com/go-gocel/gocel/model"
	"log/slog"
	"time"
)

// execTools runs a batch of tool calls concurrently through the interceptor
// chain, under each tool's declared TimeoutMs budget. It returns the tool
// messages plus the run's control signal, if an interceptor stopped the batch
// (see stopFromResults).
// execTools 在拦截器链下并发执行一批工具调用，受每个工具声明的 TimeoutMs 预算约束。
// 它返回工具消息，外加运行的控制信号（若拦截器停止了批次，见 stopFromResults）。
func (rt *Executor) execTools(ctx context.Context, runCtx runctx.RunContext, toolCalls []*model.Call) ([]*model.Message, error) {
	start := time.Now()
	names := make([]string, 0, len(toolCalls))
	for _, tc := range toolCalls {
		if tc != nil {
			names = append(names, tc.Function.Name)
		}
	}
	rt.logRun(runCtx, ctx, slog.LevelInfo, "tool batch started",
		slog.Any(obs.KeyCount, len(toolCalls)),
		slog.Any(obs.KeyNames, names))
	timeoutOf := func(toolName string) time.Duration {
		if tl := rt.tools.Get(ctx, toolName); tl != nil {
			if ms := tl.Meta().TimeoutMs; ms > 0 {
				return time.Duration(ms) * time.Millisecond
			}
		}
		return 0
	}
	results := execToolsConcurrentResults(ctx, runCtx, toolCalls, rt.tools,
		withCallTimeout(timeoutOf),
		withInterceptors(rt.hooks.Interceptors()))
	msgs, controlErr := toolResultMessages(results), stopFromResults(results)
	attrs := []slog.Attr{
		slog.Any(obs.KeyCount, len(results)),
		slog.Any("messages", len(msgs)),
		obs.Duration(start),
	}
	attrs = append(attrs, obs.Err(controlErr)...)
	if controlErr != nil {
		rt.logRun(runCtx, ctx, slog.LevelWarn, "tool batch stopped by control signal", attrs...)
	} else {
		rt.logRun(runCtx, ctx, slog.LevelInfo, "tool batch finished", attrs...)
	}
	return msgs, controlErr
}

// ExecTools executes a batch of tool calls and returns the resulting tool
// messages, plus a non-nil error only when an interceptor raised a stop
// control signal (tools.StopError). Ordinary per-call failures stay folded
// into the messages, as before — the error is a control signal, never a
// general failure. Call observation/rewrite lives on the interceptor chain,
// which execTools composes per call; call normalization happens once, where
// each call is first consumed (resolveToolCall).
//
// ExecTools 执行一批工具调用，返回产生的工具消息；仅当拦截器抛出停止控制信号
// （tools.StopError）时错误非 nil。普通的单次调用失败仍折入消息，与从前一样
// ——错误是控制信号，绝不是一般性失败。调用观测/改写归拦截器链，execTools 为
// 每次调用组合它；调用规范化只发生一次——在调用首次被消费的地方
// （resolveToolCall）。
func (rt *Executor) ExecTools(ctx context.Context, runCtx runctx.RunContext, toolCalls []*model.Call) ([]*model.Message, error) {
	if rt == nil || len(toolCalls) == 0 {
		return nil, nil
	}
	return rt.execTools(ctx, runCtx, toolCalls)
}

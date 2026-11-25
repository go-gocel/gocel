package executor

import (
	"context"
	"time"

	contract "github.com/go-gocel/gocel/contract"

	"github.com/go-gocel/gocel/protocol"
)

// execTools runs a batch of tool calls concurrently through the interceptor
// chain, under each tool's declared TimeoutMs budget. It returns the tool
// messages plus the run's control signal, if an interceptor stopped the batch
// (see stopFromResults).
// execTools 在拦截器链下并发执行一批工具调用，受每个工具声明的 TimeoutMs 预算约束。
// 它返回工具消息，外加运行的控制信号（若拦截器停止了批次，见 stopFromResults）。
func (rt *Executor) execTools(ctx context.Context, runCtx contract.RunContext, toolCalls []*protocol.Call) ([]*protocol.Message, error) {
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
	return toolResultMessages(results), stopFromResults(results)
}

// ExecTools executes a batch of tool calls and returns the resulting tool
// messages, plus a non-nil error only when an interceptor raised a stop
// control signal (contract.StopError). Ordinary per-call failures stay folded
// into the messages, as before — the error is a control signal, never a
// general failure. Call observation/rewrite lives on the interceptor chain,
// which execTools composes per call; the batch only normalizes identities here.
//
// ExecTools 执行一批工具调用，返回产生的工具消息；仅当拦截器抛出停止控制信号
// （contract.StopError）时错误非 nil。普通的单次调用失败仍折入消息，与从前一样
// ——错误是控制信号，绝不是一般性失败。调用观测/改写归拦截器链，execTools 为
// 每次调用组合它；批次在此只规范身份。
func (rt *Executor) ExecTools(ctx context.Context, runCtx contract.RunContext, toolCalls []*protocol.Call) ([]*protocol.Message, error) {
	if rt == nil || len(toolCalls) == 0 {
		return nil, nil
	}
	if rt.tools == nil {
		results := make([]*protocol.Message, len(toolCalls))
		for i := range toolCalls {
			contract.NormalizeToolCall(toolCalls[i])
			results[i] = protocol.NewToolMessage(
				`{"error":"no tool registry configured"}`,
				toolCalls[i].ID, toolCalls[i].Function.Name,
			)
		}
		return results, nil
	}
	for i := range toolCalls {
		contract.NormalizeToolCall(toolCalls[i])
	}
	return rt.execTools(ctx, runCtx, toolCalls)
}

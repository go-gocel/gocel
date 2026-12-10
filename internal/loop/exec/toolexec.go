package exec

// ── Concurrent tool execution ───────────────────────────────────────────
//
// 工具并发执行是 Runtime 的私有机制（从编排层上移）：编排包
// 只负责组合 Agent，"怎么执行工具调用"归执行层。独立调用并行（信号量
// 控制），panic/超时/未找到均降级为结构化的 {"error": ...} 工具消息，
// 绝不拖垮批次。唯一入口是 Runtime.ExecTools，故此处全部非导出。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	contract "github.com/go-gocel/gocel/contract"
	"sync"
	"time"

	"github.com/go-gocel/gocel/protocol"
)

// toolExecResult carries one tool call's outcome: the tool message (always
// non-nil for executed calls) and the underlying execution error, if any.
// Failed calls embed the error in Message.Content as {"error": ...} to keep
// the message stream self-contained.
//
// toolExecResult 携带一次工具调用的结果：工具消息与底层执行错误。
// 失败调用的错误同时以 {"error": ...} 形式嵌入 Message.Content。
type toolExecResult struct {
	Message *protocol.Message
	Err     error
}

// toolExecOption configures tool execution behavior.
// toolExecOption 配置工具执行行为。
type toolExecOption func(*toolExecConfig)

type toolExecConfig struct {
	maxConcurrency int
	callTimeout    func(toolName string) time.Duration
	interceptors   []contract.Interceptor
}

// withToolConcurrency limits concurrent tool executions.
// Default: all tools run concurrently.
//
// withToolConcurrency 限制最大并发工具执行数。默认全部并发执行。
func withToolConcurrency(n int) toolExecOption {
	return func(c *toolExecConfig) {
		c.maxConcurrency = n
	}
}

// withCallTimeout supplies the per-call cooperative execution budget by
// tool name: a call whose tool resolves a positive duration runs under a
// deadline derived from the batch context; the budget is the tool's own
// declaration, enforced here (DSH tool-call-timeout separation). A tool
// that ignores its context cancellation will not stop on timeout — only
// signal-forwarding tools should declare a budget. The resolver returning
// 0 leaves the call under the batch context alone.
//
// withCallTimeout 按工具名提供每次调用的协作式执行预算：解析到正时长
// 的调用在派生自批次上下文的截止时间内运行；预算由工具自身声明、在此
// 强制（DSH 工具超时分离）。忽略 context 取消的工具不会在超时后停止——
// 只有转发信号的工具应声明预算。解析器返回 0 时调用仅在批次上下文下
// 运行。
func withCallTimeout(resolver func(toolName string) time.Duration) toolExecOption {
	return func(c *toolExecConfig) {
		c.callTimeout = resolver
	}
}

// withInterceptors supplies the interceptor chain that wraps every individual
// call after the tool has been resolved.
//
// withInterceptors 提供拦截器链；工具解析完成后包裹每一次调用。
func withInterceptors(ints []contract.Interceptor) toolExecOption {
	return func(c *toolExecConfig) {
		c.interceptors = ints
	}
}

// execToolsConcurrentResults executes tool calls concurrently and returns
// each call's message together with its execution error, so callers can
// distinguish a real execution failure from a tool that returned an error
// payload. Independent calls run in parallel (semaphore-controlled).
//
// execToolsConcurrentResults 并发执行工具调用，并返回每条调用的错误明细，
// 供调用方区分"执行失败"与"工具返回错误内容"。
func execToolsConcurrentResults(ctx context.Context, runCtx contract.RunContext, tools []*protocol.Call, registry contract.Registry, opts ...toolExecOption) []toolExecResult {
	if len(tools) == 0 {
		return nil
	}

	cfg := &toolExecConfig{}
	for _, opt := range opts {
		opt(cfg)
	}

	results := make([]toolExecResult, len(tools))
	sem := make(chan struct{}, concurrencyLimit(len(tools), cfg.maxConcurrency))
	var wg sync.WaitGroup

	for i := range tools {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			results[i] = runToolCall(ctx, runCtx, tools[i], registry, cfg)
		}()
	}

	wg.Wait()
	return results
}

// concurrencyLimit caps the in-flight worker count at the configured limit
// when it is positive and below the batch size; otherwise every call runs at
// once (the default).
//
// concurrencyLimit 在配置上限为正且小于批次规模时用它限制在飞协程数；否则全部
// 并发（默认）。
func concurrencyLimit(total, limit int) int {
	if limit > 0 && limit < total {
		return limit
	}
	return total
}

// runToolCall executes a single tool call and degrades every failure — nil
// call, missing tool, nil registry, timeout, panic — into a structured
// result, so one bad call can never take down the batch. A panicking tool is
// recovered here because each call runs in its own goroutine.
//
// runToolCall 执行单次工具调用，并把一切失败——nil 调用、工具缺失、nil 注册表、
// 超时、panic——降级为结构化结果，使一次坏调用绝不拖垮批次。panic 在此 recover，
// 因为每次调用运行在独立协程。

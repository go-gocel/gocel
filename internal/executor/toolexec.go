package executor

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

	"github.com/go-gocel/gocel/internal/hooks"
	"github.com/go-gocel/gocel/internal/runctx"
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
func runToolCall(ctx context.Context, runCtx contract.RunContext, tc *protocol.Call, registry contract.Registry, cfg *toolExecConfig) (res toolExecResult) {
	defer func() {
		if r := recover(); r != nil {
			name, id := toolIdentity(tc)
			res = failedResult(id, name, "tool panicked: "+fmt.Sprint(r),
				fmt.Errorf("tool %q panicked: %v", name, r))
		}
	}()

	// Input guards: a nil call or a nil registry must degrade to an error
	// payload, never panic (C-series).
	//
	// 输入护栏：nil 调用或 nil 注册表必须降级为错误载荷，绝不 panic（C 系列）。
	selected, failure := resolveToolCall(ctx, tc, registry)
	if failure != nil {
		return *failure
	}

	callRes, timedOut, err := executeToolCall(ctx, runCtx, tc, selected, cfg)
	if timedOut {
		return failedResult(tc.ID, tc.Function.Name, "tool call timed out",
			fmt.Errorf("tool %s: %w", tc.Function.Name, context.DeadlineExceeded),
			map[string]any{"code": "TOOL_TIMEOUT", "tool": tc.Function.Name})
	}
	if err != nil {
		return foldToolCallError(err, tc)
	}
	if callRes == nil {
		callRes = &contract.CallResult{}
	}
	return toolExecResult{Message: newToolResultMessage(callRes.Content, callRes.Parts, tc.ID, tc.Function.Name)}
}

// resolveToolCall normalizes the call and resolves its registered tool. A nil
// call, a nil registry or a missing tool degrades to a structured failure
// result rather than a panic (C-series); the caller must return it verbatim.
//
// resolveToolCall 规范化调用并解析其已注册工具。nil 调用、nil 注册表或工具缺失
// 降级为结构化失败结果而非 panic（C 系列）；调用方须原样返回它。
func resolveToolCall(ctx context.Context, tc *protocol.Call, registry contract.Registry) (contract.Callable, *toolExecResult) {
	if tc == nil {
		r := failedResult("", "", "tool call is nil", errors.New("tool call is nil"))
		return nil, &r
	}
	contract.NormalizeToolCall(tc)
	if registry == nil {
		r := failedResult(tc.ID, tc.Function.Name, "no tool registry", errors.New("no tool registry"))
		return nil, &r
	}
	selected := registry.Get(ctx, tc.Function.Name)
	if selected == nil {
		r := failedResult(tc.ID, tc.Function.Name, "tool not found: "+tc.Function.Name,
			fmt.Errorf("tool not found: %s", tc.Function.Name))
		return nil, &r
	}
	return selected, nil
}

// executeToolCall builds the Call envelope, derives the per-call deadline from
// ctx, and runs the terminal through the interceptor chain. The chain wraps the
// WHOLE call lifecycle — admission and invocation — so a policy/approval
// interceptor sees every call before the Policy and may block it; it cannot
// bypass admission, because the only path to the tool is the terminal, which
// always asks the Policy first (the single decide point). It reports
// timedOut separately so the caller can surface a structured TOOL_TIMEOUT
// distinct from a real failure.
//
// executeToolCall 构建 Call 信封、从 ctx 派生每次调用的截止时间，并让终点穿过
// 拦截器链。链包裹整条调用生命周期——准入与调用——故策略拦截器在准入
// 之前看到每次调用并可阻断；它无法绕过准入，因为抵达工具的唯一路径是终点，而终点
// 总是先问 Policy（唯一裁决点）。它单独报告 timedOut，使调用方能把结构化
// TOOL_TIMEOUT 与真实失败区分开。
func executeToolCall(ctx context.Context, runCtx contract.RunContext, tc *protocol.Call, selected contract.Callable, cfg *toolExecConfig) (*contract.CallResult, bool, error) {
	required := protocol.NewEffectSet(contract.EffectiveEffects(selected)...)
	provided := contract.ProvidedEffects(selected)

	// Scope the run context to the call before dispatch so the tool's emitted
	// frames carry the call's identity (single source of output attribution
	// under parallel execution), then derive the per-call deadline from ctx.
	//
	// 派发前把运行上下文限定到本次调用，使工具发出的帧携带调用身份（并行执行
	// 下输出归属的单一来源）；随后从 ctx 派生每次调用的截止时间。
	callRctx := runctx.WithCall(runCtx, tc.ID, tc.Function.Name)
	callCtx := ctx
	if cfg.callTimeout != nil {
		if d := cfg.callTimeout(tc.Function.Name); d > 0 {
			var cancel context.CancelFunc
			callCtx, cancel = context.WithTimeout(callCtx, d)
			defer cancel()
		}
	}
	call := &contract.Call{
		Kind:    contract.CallKindTool,
		Name:    tc.Function.Name,
		Args:    tc.Function.Arguments,
		ID:      tc.ID,
		Effects: contract.EffectiveEffects(selected),
	}
	hooks.StampCall(callCtx, callRctx, call)
	terminal := func(ctx context.Context, c *contract.Call) (*contract.CallResult, error) {
		var policy contract.Policy
		if callRctx != nil && callRctx.Policy() != nil {
			policy = callRctx.Policy()
		}
		of := requestOf(ctx, callRctx, selected, tc.Function.Name, c.Args)
		d, args, ok := contract.Admit(ctx, callRctx, policy, provided, required, of)
		if !ok {
			return nil, &notAuthorizedError{name: tc.Function.Name, reason: d.Reason}
		}
		content, parts, err := runToolResult(ctx, callRctx, selected, args)
		if err != nil {
			return nil, err
		}
		return &contract.CallResult{Content: content, Parts: parts}, nil
	}
	callRes, err := dispatchTool(callCtx, callRctx, call, cfg.interceptors, terminal)
	timedOut := callCtx.Err() == context.DeadlineExceeded
	return callRes, timedOut, err
}

// foldToolCallError maps a dispatch error to its structured result. A suspension
// or an orderly stop is a control signal, not a tool failure, so it carries no
// message (the kernel handles it); an authorization denial renders the
// not-authorized payload; everything else is an ordinary failure payload.
//
// foldToolCallError 把派发错误映射为结构化结果。挂起或有序停止是控制信号而非工具
// 失败，故不携带消息（由内核处理）；授权拒绝渲染未授权载荷；其余为普通失败载荷。
func foldToolCallError(err error, tc *protocol.Call) toolExecResult {
	if errors.Is(err, contract.ErrInputSuspended) {
		return toolExecResult{Err: err}
	}
	var stop *contract.StopError
	if errors.As(err, &stop) {
		return toolExecResult{Err: err}
	}
	var nae *notAuthorizedError
	if errors.As(err, &nae) {
		return failedResult(tc.ID, tc.Function.Name, "tool call not authorized: "+nae.reason,
			fmt.Errorf("tool %s not authorized: %s", tc.Function.Name, nae.reason))
	}
	return failedResult(tc.ID, tc.Function.Name, err.Error(), err)
}

// toolIdentity returns a call's name and id, tolerating a nil call.
//
// toolIdentity 返回调用的名字与 id，容忍 nil 调用。
func toolIdentity(tc *protocol.Call) (name, id string) {
	if tc == nil {
		return "", ""
	}
	return tc.Function.Name, tc.ID
}

// failedResult builds a structured error result carrying the call's identity
// and a JSON-safe {"error": ...} payload; extra fields (code/tool) may be
// supplied.
//
// failedResult 构造携带调用身份与 JSON 安全 {"error": ...} 载荷的结构化错误
// 结果；可附加 code/tool 字段。
func failedResult(tcID, tcName, msg string, err error, extra ...map[string]any) toolExecResult {
	return toolExecResult{
		Message: protocol.NewToolMessage(jsonErrorPayload(msg, extra...), tcID, tcName),
		Err:     err,
	}
}

// jsonErrorPayload builds a JSON-safe {"error": ...} tool-message payload;
// extra fields (code/tool) may be supplied. Raw error text (quotes,
// newlines) must never break the message JSON fed back to the LLM
// provider (C6).
//
// jsonErrorPayload 构造 JSON 安全的 {"error": ...} 工具消息载荷；可附加
// code/tool 字段。原始错误文本绝不能破坏回喂给模型的消息 JSON。
func jsonErrorPayload(msg string, extra ...map[string]any) string {
	m := map[string]any{"error": msg}
	if len(extra) > 0 {
		for k, v := range extra[0] {
			m[k] = v
		}
	}
	b, _ := json.Marshal(m)
	return string(b)
}

// notAuthorizedError carries the Policy's denial reason through the
// interceptor chain, so runToolCall renders the same structured tool message
// a bare denial would produce.
//
// notAuthorizedError 把 Policy 的拒绝原因穿过拦截器链，使 runToolCall 渲染
// 与裸拒绝相同的结构化工具消息。
type notAuthorizedError struct {
	name   string
	reason string
}

func (e *notAuthorizedError) Error() string {
	return "tool " + e.name + " not authorized: " + e.reason
}

// dispatchTool runs the terminal through the interceptor chain, or directly
// when the chain is empty (zero-cost fast path). The chain wraps the whole
// call lifecycle: the terminal owns admission and invocation.
//
// dispatchTool 让终点穿过拦截器链；链为空时直接执行（零成本快路径）。链包裹整条
// 调用生命周期：终点拥有准入与调用。
func dispatchTool(ctx context.Context, runCtx contract.RunContext, call *contract.Call, interceptors []contract.Interceptor, terminal contract.Next) (*contract.CallResult, error) {
	if len(interceptors) == 0 {
		return terminal(ctx, call)
	}
	return contract.DispatchCall(runCtx, interceptors, terminal)(ctx, call)
}

// runToolResult runs a tool, honoring the optional ToolWithResult capability.
// Tools that only implement Tool return a nil parts slice — the zero value
// that keeps the text-only path unchanged.
//
// runToolResult 执行工具，支持可选的 ToolWithResult 能力。仅实现 Tool
// 的工具返回 nil 片段——该零值保持纯文本路径不变。
func runToolResult(ctx context.Context, env contract.RunContext, t contract.Callable, argsJSON string) (string, []protocol.ContentPart, error) {
	if twr, ok := t.(contract.ResultCallable); ok {
		return twr.RunResult(ctx, env, argsJSON)
	}
	s, err := t.Run(ctx, env, argsJSON)
	return s, nil, err
}

// newToolResultMessage builds a tool result message, attaching multimodal
// content parts when present. A nil parts slice yields a text-only message.
//
// newToolResultMessage 构造工具结果消息，存在多模态片段时一并附加。
// nil 片段保持纯文本消息不变。
func newToolResultMessage(content string, parts []protocol.ContentPart, toolCallID, toolName string) *protocol.Message {
	msg := protocol.NewToolMessage(content, toolCallID, toolName)
	if len(parts) > 0 {
		msg.ContentParts = parts
	}
	return msg
}

// toolResultMessages flattens toolExecResult into the message list, dropping
// calls that did not commit (a suspended call carries a nil message).
//
// toolResultMessages 把 toolExecResult 展平为消息列表，丢弃未提交的调用
// （挂起的调用携带 nil 消息）。
func toolResultMessages(results []toolExecResult) []*protocol.Message {
	msgs := make([]*protocol.Message, 0, len(results))
	for _, r := range results {
		if r.Message == nil {
			continue
		}
		msgs = append(msgs, r.Message)
	}
	return msgs
}

// stopFromResults returns the first stop control signal an interceptor raised
// for a call, so the batch can end the run orderly; nil when none stopped.
// Ordinary per-call failures stay folded into the messages and are not
// reported here.
//
// stopFromResults 返回拦截器为某次调用抛出的首个停止控制信号，使批次能有序结束
// 运行；无停止时返回 nil。普通的单次调用失败折入消息，不在此报告。
func stopFromResults(results []toolExecResult) error {
	for _, r := range results {
		var stop *contract.StopError
		if errors.As(r.Err, &stop) {
			return r.Err
		}
	}
	return nil
}

// requestOf builds the Request of one effect for the call being judged,
// asking the tool for the resource when it resolves one and falling back to
// NoResource when it does not. A resolver error is a refusal: a resource the
// tool cannot name cannot be judged in scope.
//
// requestOf 为被裁判调用的一项作用构建 Request：工具提供解析器时向它索取资源，否则
// 回退到 NoResource。解析器出错即为拒绝：工具说不出资源，就无法裁判其是否在范围内。
func requestOf(ctx context.Context, runCtx contract.RunContext, selected contract.Callable, tool, args string) contract.RequestOf {
	return func(e protocol.Effect) protocol.Request {
		r := protocol.Request{Effect: e, Resource: protocol.NoResource{}, Tool: tool, Args: args}
		if rr, ok := selected.(contract.ResourceResolver); ok && runCtx != nil {
			res, err := rr.ResolveResource(ctx, runCtx, e, args)
			if err != nil {
				r.Resource = protocol.Unresolved{Err: err.Error()}
				return r
			}
			if res != nil {
				r.Resource = res
			}
		}
		return r
	}
}

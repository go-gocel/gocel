package abi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/go-gocel/gocel/admission"
	"github.com/go-gocel/gocel/event"
	"github.com/go-gocel/gocel/extension"
	extcontract "github.com/go-gocel/gocel/internal/extension/contract"
	"github.com/go-gocel/gocel/internal/toolexec"
	"github.com/go-gocel/gocel/model"
	"io"
	"sort"
	"sync/atomic"
)

// Event type constants. These are the cross-language vocabulary: a string
// tag, not a Go type. An external module switches on the string it receives.
//
// 事件类型常量。这是跨语言词表：字符串标签，非 Go 类型。外部模块对收到的
// 字符串做 switch。
const (
	EventAgentStart  = "agent_start"
	EventAgentEnd    = "agent_end"
	EventMessages    = "messages"
	EventStepStart   = "step_start"
	EventStepEnd     = "step_end"
	EventModelCall   = "model_call"
	EventModelResult = "model_result"
	EventToolCall    = "tool_call"
	EventToolResult  = "tool_result"
	EventDecision    = "decision"
)

// Payload key constants. They are the single source shared by the encoders
// (info → payload) and the write-back decoders (payload → info), so a key is
// never spelled twice.
//
// 载荷键常量。它们是编码器（info → 载荷）与写回解码器（载荷 → info）共享的
// 单一来源，键名不会出现两处拼写。
const (
	keyAgentName    = "agent_name"
	keyInvocationID = "invocation_id"
	keyRunPath      = "run_path"
	keyCount        = "count"
	keyMessages     = "messages"
	keyStepIndex    = "step_index"
	keyName         = "name"
	keyArgs         = "args"
	keyEffects      = "effects"
	keyResult       = "result"
	keyResponse     = "response"
	keyUsage        = "usage"
	keyTool         = "tool"
	keyDecision     = "decision"
	keyReason       = "reason"
	keyStop         = "stop"
)

// ExtEvent is one lifecycle event delivered to an external module. Payload
// is a JSON-serializable map carrying the event's public fields (the subset
// of the Go hook info that is meaningful and serializable across languages).
//
// A module may return the event with a writable payload field changed to
// rewrite kernel state; see the package doc for the per-event write-back
// table.
//
// ExtEvent 是投递给外部模块的一个生命周期事件。Payload 是可 JSON 序列化的
// map，携带事件的公开字段（Go 钩子 info 中跨语言有意义且可序列化的子集）。
//
// 模块可返回携带已改可写字段的事件以改写内核状态；逐事件写回表见包文档。
type ExtEvent struct {
	Type    string         `json:"type"`
	Payload map[string]any `json:"payload"`
}

// ExtHooks is the single contract an external module implements. OnEvent
// receives an event and may:
//
//   - observe it and return it unchanged (or an empty event);
//   - return a non-nil error to block the operation (fail-closed, exactly
//     like a Go hook error);
//   - return an event of the same Type with a writable field changed to
//     rewrite kernel state (see the write-back table in the package doc).
//
// An event whose returned Type differs from the received one is treated as
// not-a-rewrite and ignored.
//
// ExtHooks 是外部模块实现的单一契约。OnEvent 收到一个事件，可以：
//
//   - 观测并原样返回（或返回空事件）；
//   - 返回非 nil error 阻断操作（fail-closed，与 Go 钩子 error 完全一致）；
//   - 返回同 Type、可写字段已改的事件以改写内核状态（见包文档写回表）。
//
// 返回 Type 与收到的不一致时视为非改写，忽略。
type ExtHooks interface {
	OnEvent(ctx context.Context, runCtx extension.Run, evt ExtEvent) (ExtEvent, error)
}

// HooksAdapter registers an external module's event bridge on a registrar and
// returns the closure that detaches everything it registered. It is the
// module-position adapter the lifecycle folds into an Extension's
// RegisterHooks (ext stays free of framework dependencies).
//
// HooksAdapter 把外部模块的事件桥注册到注册器上，并返回摘除其所注册一切的
// 闭包。它是 lifecycle 折入扩展 RegisterHooks 的模块位置适配器（ext 保持无框架
// 依赖）。
type HooksAdapter interface {
	RegisterHooks(rt extension.Registrar) func()
}

// AdaptHooks folds an ExtHooks into a HooksAdapter, registering ONE
// interceptor for the call-related events (the messages rewrite, model_call,
// model_result, tool_call and tool_result) and the observation hooks
// (agent_start/agent_end/step_start/step_end) for the rest. A non-nil OnEvent
// error propagates as an interceptor/hook error (block); a returned event with
// a writable field is written back (see the package doc).
//
// AdaptHooks 把 ExtHooks 折叠为 HooksAdapter：为与调用相关的事件注册唯一
// 拦截器（messages 改写、model_call、model_result、tool_call、tool_result），
// 其余注册观察钩子（agent_start/agent_end/step_start/step_end）。OnEvent 的非
// nil error 作为拦截器/钩子错误（阻断）传播；返回事件中的可写字段被写回
// （见包文档）。
func AdaptHooks(m ExtHooks) HooksAdapter {
	return &extHooksAdapter{m: m}
}

type extHooksAdapter struct {
	m ExtHooks
}

func (b *extHooksAdapter) RegisterHooks(rt extension.Registrar) func() {
	if b.m == nil {
		return nil
	}
	reg, detach := extcontract.Capture(rt)
	reg.OnInterceptor(b.intercept)
	stopObserve := b.observeFrames(rt)
	return func() {
		stopObserve()
		detach()
	}
}

// observeFrames subscribes to the lifecycle frame stream and forwards the
// observation events to OnEvent. It is the observation path: a module observes
// agent/step lifecycle on the event stream, not through a callback. A registrar
// that is not a extcontract.FrameSource (isolated runtimes, tests) yields a no-op;
// the module still gets the interceptor. Replay before the subscription watermark
// is skipped, so a module observes from install onward.
//
// observeFrames 订阅生命周期帧流并把观测事件转发给 OnEvent。这是观测路径：
// 模块在事件流上观测 agent/step 生命周期，而非经回调。非 extcontract.FrameSource 的
// 注册器（隔离运行时、测试）得到空操作；模块仍有拦截器。订阅水位之前的回放被
// 跳过，故模块从安装起观测。
func (b *extHooksAdapter) observeFrames(rt extension.Registrar) func() {
	src, ok := rt.(extcontract.FrameSource)
	if !ok {
		return func() {}
	}
	ch := src
	if ch == nil {
		return func() {}
	}
	// Replay-buffered frames predate this subscription: observe from now on.
	// The watermark is taken at registration, so a module installed mid-run
	// (through Apply, say) sees only the frames published after it was
	// installed; the agent_start / earlier step_start frames of that run are
	// not replayed to it. This is the intended semantics — a module observes
	// from install onward — not a gap to be closed by replaying the buffer.
	//
	// 回放缓冲中的帧早于本次订阅：只观测从此刻起的帧。水位在注册时取得，故中途
	// 安装的模块（如经 Apply 安装）只能看到安装之后发布的帧；该次运行的 agent_start /
	// 更早的 step_start 不会回放给它。这是有意的语义——模块从安装起观测——而非需要
	// 通过回放缓冲来填补的缺口。
	watermark := ch.Seq()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		for f := range ch.Events(ctx) {
			if f == nil || f.Seq <= watermark {
				continue
			}
			fr, ok := f.Payload.(*event.Frame)
			if !ok {
				continue
			}
			b.dispatchFrame(ctx, fr)
		}
	}()
	return func() {
		cancel()
		<-done
	}
}

// lifecycleEvent maps an observation frame mark to its ExtEvent type; other
// marks are not module-observation events. Decision rides the same stream:
// a guard/approval verdict is pure observation.
//
// lifecycleEvent 把观察帧标记映射到其 ExtEvent 类型；其余标记不是模块观测
// 事件。decision 走同一流：守卫/审批裁决是纯观察。
var lifecycleEvent = map[event.MarkKind]string{
	event.MarkAgentStart: EventAgentStart,
	event.MarkAgentEnd:   EventAgentEnd,
	event.MarkStepStart:  EventStepStart,
	event.MarkStepEnd:    EventStepEnd,
	event.MarkDecision:   EventDecision,
}

// dispatchFrame turns a lifecycle frame into an ExtEvent and delivers it to
// OnEvent. Observation is advisory: a returned rewrite or error cannot affect
// the run (blocking lives on the interceptor), so the result is discarded.
// runCtx is nil — frame observation is session-scoped, not call-scoped.
//
// dispatchFrame 把生命周期帧转为 ExtEvent 并投递给 OnEvent。观测是建议性的：返回
// 的改写或错误无法影响运行（阻断走拦截器），故丢弃返回值。runCtx 为 nil——帧观测
// 是会话级而非调用级。
func (b *extHooksAdapter) dispatchFrame(ctx context.Context, f *event.Frame) {
	name, ok := lifecycleEvent[f.Mark]
	if !ok {
		return
	}
	payload := map[string]any{keyInvocationID: f.Invocation, keyRunPath: f.RunPath}
	for k, v := range f.Meta {
		payload[k] = v
	}
	if d := f.Decision; d != nil {
		payload[keyAgentName] = d.AgentName
		payload[keyStepIndex] = d.StepIndex
		payload[keyTool] = d.Tool
		payload[keyArgs] = d.Args
		payload[keyDecision] = d.Decision
		payload[keyReason] = d.Reason
	}
	_, _ = b.m.OnEvent(ctx, nil, ExtEvent{Type: name, Payload: payload})
}

// intercept is the module's rewrite/block seam: it maps the call-related
// events onto the single Interceptor. A model call dispatches the messages
// rewrite then model_call before, and model_result after (wrapping a stream for
// observation at EOF); a tool call dispatches tool_call before and tool_result
// after. The pure-observation lifecycle events (agent_start/agent_end/
// step_start/step_end) ride the frame stream via observeFrames, not this seam.
//
// intercept 是模块的改写/阻断缝：把与调用相关的事件映射到唯一 Interceptor。
// 模型调用在执行前依次派发 messages 改写与 model_call，执行后派发 model_result
// （流式则包装以在 EOF 观测）；工具调用执行前派发 tool_call，执行后派发
// tool_result。纯观察生命周期事件（agent_start/agent_end/step_start/step_end）
// 经 observeFrames 走帧流，不经本缝。
func (b *extHooksAdapter) intercept(ctx context.Context, runCtx extension.Run, call *extension.Call, next extension.Next) (*extension.CallResult, error) {
	if call == nil {
		return next(ctx, call)
	}
	if err := b.beforeCall(ctx, runCtx, call); err != nil {
		return nil, err
	}
	res, err := next(ctx, call)
	if err != nil {
		return nil, err
	}
	if res == nil {
		res = &extension.CallResult{}
	}
	if err := b.afterCall(ctx, runCtx, call, res); err != nil {
		return nil, err
	}
	return res, nil
}

// beforeCall dispatches the pre-call rewrite for a Call's kind (model_call /
// tool_call) and applies its writable field to the Call.
//
// beforeCall 按 Call 的种类派发调用前改写（model_call / tool_call），并把可写
// 字段应用到 Call。
func (b *extHooksAdapter) beforeCall(ctx context.Context, runCtx extension.Run, call *extension.Call) error {
	switch call.Kind {
	case extension.CallKindTool:
		return b.toolCallEvent(ctx, runCtx, call)
	case extension.CallKindModel:
		return b.modelCallEvent(ctx, runCtx, call)
	}
	return nil
}

// afterCall dispatches the post-call rewrite for a Call's kind: tool_result
// for a tool call, model_result for a model call. Model_result is observed on
// the interceptor too: a rewrite is applied to the returned response/usage,
// while a stream is wrapped so the observation fires at end-of-stream (the
// chunks are already consumed by then, so a streamed response is
// observation-only).
//
// afterCall 按 Call 的种类派发调用后改写：工具调用为 tool_result，模型调用为
// model_result。model_result 同样经拦截器观测：改写应用于返回的 response/usage，
// 流式则在流结束时触发观测（此时 chunk 已被消费，故流式响应仅观测）。
func (b *extHooksAdapter) afterCall(ctx context.Context, runCtx extension.Run, call *extension.Call, res *extension.CallResult) error {
	switch call.Kind {
	case extension.CallKindTool:
		return b.toolResultEvent(ctx, runCtx, call, res)
	case extension.CallKindModel:
		if call.Streaming {
			if res.Reader != nil {
				res.Reader = &modelResultReader{ctx: ctx, b: b, runCtx: runCtx, call: call, raw: res.Reader}
			}
			return nil
		}
		return b.modelResultEvent(ctx, runCtx, call, res)
	}
	return nil
}

// modelResultEvent dispatches model_result and writes any returned
// response/usage back to the CallResult.
//
// modelResultEvent 派发 model_result，并把返回的 response/usage 写回 CallResult。
func (b *extHooksAdapter) modelResultEvent(ctx context.Context, runCtx extension.Run, call *extension.Call, res *extension.CallResult) error {
	evt := ExtEvent{Type: EventModelResult, Payload: map[string]any{
		keyAgentName: call.AgentName,
		keyStepIndex: call.StepIndex,
		keyResponse:  res.Message,
		keyUsage:     res.Usage,
	}}
	p, err := b.dispatch(ctx, runCtx, evt)
	if err != nil || p == nil {
		return err
	}
	resp, ok, err := responseFrom(p)
	if err != nil {
		return err
	}
	if ok {
		res.Message = resp
	}
	usage, ok, err := usageFrom(p)
	if err != nil {
		return err
	}
	if ok {
		res.Usage = usage
	}
	return nil
}

// modelResultReader wraps a model stream so the model_result observation fires
// at end-of-stream, mirroring the pre-collapse timing. A non-nil block error
// from the module surfaces as the Recv error (fail-closed).
//
// modelResultReader 包装模型流，使 model_result 观测在流结束时触发，与收拢前的
// 时机一致。模块返回的非 nil 阻断错误作为 Recv 错误上抛（fail-closed）。
type modelResultReader struct {
	ctx    context.Context
	b      *extHooksAdapter
	runCtx extension.Run
	call   *extension.Call
	raw    model.StreamReader
	closed atomic.Bool
}

func (r *modelResultReader) Recv() (*model.Message, error) {
	chunk, err := r.raw.Recv()
	if err != nil {
		if errors.Is(err, io.EOF) && !r.closed.Swap(true) {
			var resp *model.Message
			if chunk != nil {
				resp = &model.Message{
					Role:             model.RoleAssistant,
					Content:          chunk.Content,
					ReasoningContent: chunk.ReasoningContent,
					ToolCalls:        chunk.ToolCalls,
				}
			}
			evt := ExtEvent{Type: EventModelResult, Payload: map[string]any{
				keyAgentName: r.call.AgentName,
				keyStepIndex: r.call.StepIndex,
				keyResponse:  resp,
			}}
			if _, derr := r.b.dispatch(r.ctx, r.runCtx, evt); derr != nil {
				return chunk, derr
			}
			// Release the underlying stream at EOF so the HTTP body/connection
			// closes even if the caller never calls Close.
			_ = r.raw.Close()
		}
		return chunk, err
	}
	return chunk, nil
}

func (r *modelResultReader) Close() error {
	if !r.closed.Swap(true) {
		return r.raw.Close()
	}
	return nil
}

func (r *modelResultReader) Done() <-chan struct{} { return r.raw.Done() }

// toolResultEvent dispatches tool_result and writes any returned result back to
// the CallResult.
//
// toolResultEvent 派发 tool_result，并把返回的 result 写回 CallResult。
func (b *extHooksAdapter) toolResultEvent(ctx context.Context, runCtx extension.Run, call *extension.Call, res *extension.CallResult) error {
	evt := ExtEvent{Type: EventToolResult, Payload: map[string]any{
		keyName:      call.Name,
		keyResult:    res.Content,
		keyAgentName: call.AgentName,
	}}
	p, err := b.dispatch(ctx, runCtx, evt)
	if err != nil || p == nil {
		return err
	}
	s, ok, err := stringFrom(p, keyResult)
	if err != nil || !ok {
		return err
	}
	res.Content = s
	return nil
}

// modelCallEvent dispatches the messages event (the built context, observed
// and rewritable) followed by model_call, writing any returned messages back
// to the Call before generation. Doing both rewrites here keeps one seam: the
// interceptor.
//
// modelCallEvent 先派发 messages 事件（已构建的上下文，可观测可改写），再派发
// model_call，并把返回的 messages 在生成前写回 Call。两处改写都收于此，保持
// 唯一改写缝：拦截器。
func (b *extHooksAdapter) modelCallEvent(ctx context.Context, runCtx extension.Run, call *extension.Call) error {
	if err := b.messagesEvent(ctx, runCtx, call); err != nil {
		return err
	}
	evt := ExtEvent{Type: EventModelCall, Payload: map[string]any{
		keyAgentName: call.AgentName,
		keyStepIndex: call.StepIndex,
		keyMessages:  call.Messages,
	}}
	p, err := b.dispatch(ctx, runCtx, evt)
	if err != nil || p == nil {
		return err
	}
	out, ok, err := messagesFrom(p)
	if err != nil {
		return err
	}
	if ok {
		call.Messages = out
	}
	return nil
}

// messagesEvent dispatches the messages event and writes any returned message
// list back to the Call.
//
// messagesEvent 派发 messages 事件，并把返回的消息列表写回 Call。
func (b *extHooksAdapter) messagesEvent(ctx context.Context, runCtx extension.Run, call *extension.Call) error {
	evt := ExtEvent{Type: EventMessages, Payload: map[string]any{
		keyCount:    len(call.Messages),
		keyMessages: call.Messages,
	}}
	p, err := b.dispatch(ctx, runCtx, evt)
	if err != nil || p == nil {
		return err
	}
	out, ok, err := messagesFrom(p)
	if err != nil {
		return err
	}
	if ok {
		call.Messages = out
	}
	return nil
}

// toolCallEvent dispatches tool_call and writes any returned args back to the
// Call before execution.
//
// toolCallEvent 派发 tool_call，并把返回的 args 在执行前写回 Call。
func (b *extHooksAdapter) toolCallEvent(ctx context.Context, runCtx extension.Run, call *extension.Call) error {
	evt := ExtEvent{Type: EventToolCall, Payload: map[string]any{
		keyName:      call.Name,
		keyArgs:      call.Args,
		keyEffects:   effectNames(call.Effects),
		keyAgentName: call.AgentName,
	}}
	p, err := b.dispatch(ctx, runCtx, evt)
	if err != nil || p == nil {
		return err
	}
	s, ok, err := stringFrom(p, keyArgs)
	if err != nil || !ok {
		return err
	}
	call.Args = s
	return nil
}

// dispatch runs OnEvent and returns the payload to write back. It is the
// single place an event crosses the language boundary. It returns a nil
// payload (and nil error) when the module blocked nothing but returned a
// different event type — i.e. is not rewriting.
//
// dispatch 运行 OnEvent 并返回要写回的载荷。它是事件跨越语言边界的唯一位置。
// 当模块未阻断、但返回了不同的事件类型（即并非改写）时，返回 nil 载荷与 nil
// error。
func (b *extHooksAdapter) dispatch(ctx context.Context, runCtx extension.Run, evt ExtEvent) (map[string]any, error) {
	out, err := b.m.OnEvent(ctx, runCtx, evt)
	if err != nil {
		return nil, err
	}
	if out.Type != "" && out.Type != evt.Type {
		return nil, nil
	}
	if stop := stopSignal(out.Payload); stop != nil {
		return nil, stop
	}
	return out.Payload, nil
}

// stopSignal reads a module's orderly-stop request from a returned event
// payload: the reserved `stop` key carries the reason. It is the external face
// of StopRun — a module halts the whole run orderly instead of blocking
// one call — and grants no authority beyond the block an error already has. An
// absent or empty reason means no stop.
//
// stopSignal 从返回的事件载荷读取模块的有序停止请求：保留键 `stop` 携带原因。它
// 是 StopRun 的对外面——模块有序停止整个运行，而非阻断单次调用——且不授予
// 超出 error 已有的阻断权限。原因缺失或为空表示不停止。
func stopSignal(p map[string]any) error {
	if p == nil {
		return nil
	}
	reason, ok := p[keyStop].(string)
	if !ok || reason == "" {
		return nil
	}
	return toolexec.StopRun(reason)
}

// ── write-back decoders ──────────────────────────────────────────────────
//
// Presence-based: an absent/nil key leaves the field unchanged; a present key
// of the wrong shape fails closed. Simple scalars are type-asserted; structured
// values are re-encoded to JSON so both an in-process Go module (typed values)
// and a wasm/jsonrpc module (JSON-decoded values) round-trip identically.
//
// ── 写回解码器 ────────────────────────────────────────────────────────────
//
// 按存在即写：键缺失/null 则字段不变；键存在但形态错误则 fail-closed。简单标量
// 直接类型断言；结构化值重编码为 JSON，使进程内 Go 模块（强类型值）与
// wasm/jsonrpc 模块（JSON 解码值）以相同方式往返。

func messagesFrom(p map[string]any) ([]*model.Message, bool, error) {
	v, ok := p[keyMessages]
	if !ok || v == nil {
		return nil, false, nil
	}
	if typed, ok := v.([]*model.Message); ok {
		return typed, true, nil
	}
	var out []*model.Message
	if err := reencode(v, &out); err != nil {
		return nil, true, err
	}
	return out, true, nil
}

func stringFrom(p map[string]any, key string) (string, bool, error) {
	v, ok := p[key]
	if !ok || v == nil {
		return "", false, nil
	}
	s, ok := v.(string)
	if !ok {
		return "", true, fmt.Errorf("abi: %s must be a string, got %T", key, v)
	}
	return s, true, nil
}

func responseFrom(p map[string]any) (*model.Message, bool, error) {
	v, ok := p[keyResponse]
	if !ok || v == nil {
		return nil, false, nil
	}
	if typed, ok := v.(*model.Message); ok {
		return typed, true, nil
	}
	var m model.Message
	if err := reencode(v, &m); err != nil {
		return nil, true, err
	}
	return &m, true, nil
}

func usageFrom(p map[string]any) (*model.TokenUsage, bool, error) {
	v, ok := p[keyUsage]
	if !ok || v == nil {
		return nil, false, nil
	}
	if typed, ok := v.(*model.TokenUsage); ok {
		return typed, true, nil
	}
	var u model.TokenUsage
	if err := reencode(v, &u); err != nil {
		return nil, true, err
	}
	return &u, true, nil
}

// reencode marshals v and unmarshals it into out, so a value that arrived as
// JSON (map/[]any) and one that is already typed both decode the same way.
//
// reencode 把 v 序列化再反序列化到 out，使以 JSON 到达的值（map/[]any）与
// 已是强类型的值以相同方式解码。
func reencode(v any, out any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("abi: write-back encode: %w", err)
	}
	if err := json.Unmarshal(b, out); err != nil {
		return fmt.Errorf("abi: write-back decode: %w", err)
	}
	return nil
}

// effectNames flattens a tool's declared side-effects into stable, sorted
// strings the external module can inspect without knowing Go's Effect
// bit flags. Sorting matches gate's rendering, so external and Go-native
// policy see effects in the same deterministic order.
//
// effectNames 把工具声明的副作用展平为稳定、排序的字符串，外部模块无需了解
// Go 的 Effect 位标志即可检查。排序与 gate 的渲染一致，使外部与 Go 原生
// 策略以相同确定顺序看待副作用。
func effectNames(effects []admission.Effect) []string {
	names := make([]string, 0, len(effects))
	for _, e := range effects {
		names = append(names, e.String())
	}
	sort.Strings(names)
	return names
}

// compile-time assertion: extHooksAdapter satisfies HooksAdapter.
// 编译期断言：extHooksAdapter 满足 HooksAdapter。
var _ HooksAdapter = (*extHooksAdapter)(nil)

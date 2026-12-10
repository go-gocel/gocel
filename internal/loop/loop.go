package loop

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/go-gocel/gocel/contract"
	"github.com/go-gocel/gocel/protocol"
)

// maxStepsUnset means the run has no step ceiling. A zero budget cannot mean
// "zero steps" — that would stop every run before its first model call — so
// zero is read as "not set", and not set is unlimited.
//
// maxStepsUnset 表示运行没有步数上限。零预算不能表示「零步」——那会让每次运行在
// 第一次模型调用前停住——故零被读作「未设定」，而未设定即无上限。
const maxStepsUnset = 0

// React is the generic ReAct agent loop. It drives the model/tool cycle
// until the model answers without tool calls or, when a budget is set, the step
// budget is exhausted. No budget is the default: a healthy long task is never
// cut short by a count the engine chose.
//
// The loop owns the conversation for the duration of a run: it appends every
// produced message to the Conversation and reads the bounded context from it.
// It never reconstructs state from its own output - the conversation is the
// single source.
//
// React 是通用 ReAct 循环。它驱动模型/工具循环,直到模型不再调用工具直接
// 作答,或在设定了预算时步数预算耗尽。默认没有预算:健康的长任务绝不会被引擎
// 自己选定的计数截断。
//
// 循环在一次运行期间拥有会话:把每条产出消息追加进 Conversation,并从其读取
// 有界上下文;绝不从自己的输出反推状态--会话是唯一来源。
type React struct {
	maxSteps int
}

// ReactOption configures a React.
// ReactOption 配置 React。
type ReactOption func(*React)

// WithMaxSteps sets the step budget used when KernelInput.MaxSteps <= 0. A
// non-positive n leaves the run unbounded, which is the default.
//
// WithMaxSteps 设置 KernelInput.MaxSteps <= 0 时使用的步数预算。非正的 n 让运行
// 无上限，这也是默认。
func WithMaxSteps(n int) ReactOption {
	return func(s *React) {
		s.maxSteps = n
	}
}

// New builds a React, returning the public Kernel contract.
// New 构建 React,返回公共 Kernel 契约。
func NewReact(opts ...ReactOption) contract.Kernel {
	s := &React{maxSteps: maxStepsUnset}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

var _ contract.Kernel = (*React)(nil)

// Run executes the ReAct loop and returns the result. Result.Messages carries
// this run's trace (the new input plus everything the loop produced), not the
// whole conversation - the conversation remains the durable state.
//
// Run 执行 ReAct 循环并返回结果。Result.Messages 携带本轮轨迹(新输入加上
// 循环产出的一切),而非整段会话--会话仍是持久状态。
func (s *React) Run(ctx context.Context, runCtx contract.RunContext, ports contract.Ports, input *contract.KernelInput) *protocol.Result {
	if input == nil {
		return runResult(nil, nil, protocol.TerminateError, errors.New("engine: nil input"))
	}
	if input.Conversation == nil {
		return runResult(nil, nil, protocol.TerminateError, errors.New("engine: nil conversation"))
	}
	conv := input.Conversation

	maxSteps := input.MaxSteps
	if maxSteps <= 0 {
		maxSteps = s.maxSteps
	}
	// Events leave through the single publish endpoint: the run context stamps
	// run identity and forwards to the execution's bound Channel (D3).
	emit := func(ctx context.Context, ev *protocol.Frame) {
		if runCtx != nil {
			runCtx.Emit(ctx, ev)
		}
	}

	// cur carries the loop's mutable accumulators: this run's trace (the new
	// input plus every message the loop appends) and the accumulated usage.
	cur := &reactCursor{produced: make([]*protocol.Message, 0, len(input.Input)+4)}
	if len(input.Input) > 0 {
		conv.Append(input.Input...)
		cur.produced = append(cur.produced, input.Input...)
	}

	// A non-positive budget means no ceiling at all, so the loop condition is
	// split rather than encoding "unlimited" as a huge number. An explicit
	// budget still bounds the run and still reports TerminateMaxSteps.
	//
	// 非正预算表示完全无上限，故把循环条件拆开，而不是用巨大的数字表示「无限」。
	// 显式预算仍约束运行，仍报告 TerminateMaxSteps。
	bounded := maxSteps > 0
	for step := 0; !bounded || step < maxSteps; step++ {
		var (
			res  *protocol.Result
			done bool
		)
		ctx, res, done = s.runOneStep(ctx, runCtx, ports, input, conv, emit, cur, step, maxSteps)
		if done {
			return res
		}
	}

	return runResult(cur.produced, cur.usage, protocol.TerminateMaxSteps, nil)
}

// reactCursor carries the loop's mutable accumulators between steps: the run
// trace produced so far and the accumulated token usage.
//
// reactCursor 承载循环在步骤之间传递的可变累加器：迄今产出的运行轨迹与累计 token
// 用量。
type reactCursor struct {
	produced []*protocol.Message
	usage    *protocol.TokenUsage
}

// runOneStep executes a single loop step and reports whether the loop must end.
// It first drains steering inputs and applies the context window; a suspended
// tool phase resumes before the model is asked again. Otherwise it runs the
// model/tool step inside RunStep. The returned result is non-nil exactly when
// done is true.
//
// runOneStep 执行单个循环步骤并报告循环是否必须结束。它先排空转向输入并应用上下文
// 窗口；挂起的工具阶段在再次询问模型前恢复。否则在 RunStep 内运行模型/工具步骤。
// 返回结果恰在 done 为真时非 nil。
func (s *React) runOneStep(
	ctx context.Context,
	runCtx contract.RunContext,
	ports contract.Ports,
	input *contract.KernelInput,
	conv contract.Conversation,
	emit func(context.Context, *protocol.Frame),
	cur *reactCursor,
	step, maxSteps int,
) (context.Context, *protocol.Result, bool) {
	if ctx.Err() != nil {
		return ctx, runResult(cur.produced, cur.usage, protocol.TerminateCanceled, ctx.Err()), true
	}

	// Step-boundary safe point: consume steering inputs injected on the
	// channel. Model/tool calls in flight are never split.
	applySteering(ctx, runCtx, conv, &cur.produced)

	// Apply the window policy, then build the bounded context. Context
	// returns an isolated copy, so an interceptor rewriting the model call
	// can never mutate the durable conversation.
	conv.Compact(ctx)
	msgs := withEnvironment(conv.Context(ctx), renderEnvironment(runCtx, cur.usage, step, maxSteps))

	// Resume position (P7): a trailing assistant message whose tool calls
	// have no results yet means a previous run suspended mid-tool-phase.
	// Execute exactly the missing calls before asking the model again — the
	// conversation is the single source of the position, so committed calls
	// are never re-run.
	//
	// 恢复位置（P7）：尾部 assistant 消息的工具调用尚无结果，表示上一次运行在
	// 工具阶段挂起。在再次询问模型前恰好执行缺失的调用——会话是位置的单一来源，
	// 故已提交的调用不会重跑。
	if pending := pendingToolCalls(msgs); len(pending) > 0 {
		return s.runPendingToolPhase(ctx, runCtx, ports, conv, emit, cur, pending)
	}

	stepInfo := &protocol.StepInfo{
		AgentName: input.AgentName,
		Messages:  msgs,
		StepIndex: step,
		MaxSteps:  maxSteps,
	}
	var stepRes *protocol.Result
	ctx, _, err := ports.RunStep(ctx, runCtx, stepInfo, func(ctx context.Context, info *protocol.StepInfo) (context.Context, *protocol.StepInfo, error) {
		outCtx, outInfo, res, err := s.runStepBody(ctx, runCtx, ports, input, conv, emit, cur, step, info)
		stepRes = res
		return outCtx, outInfo, err
	})

	if errors.Is(err, contract.ErrInputSuspended) {
		return ctx, runResult(cur.produced, cur.usage, protocol.TerminateAwaitingInput, nil), true
	}
	// An orderly stop is a control signal, not a failure: the loop halts and
	// the reason reaches the caller as an abort, distinct from TerminateError.
	//
	// 有序停止是控制信号而非失败：循环停下，原因作为中止抵达调用方，区别于
	// TerminateError。
	if r := stopResult(cur.produced, cur.usage, err); r != nil {
		return ctx, r, true
	}
	if err != nil {
		// A context that ended while a call was in flight is a cancellation,
		// not a failure. The step-entry check above only sees a context that was
		// already over; this one ended mid-request, so the only evidence left is
		// the context itself. Reporting it as an error would make an aborted run
		// indistinguishable from a provider fault, and a retry policy would then
		// retry a run its caller cancelled.
		//
		// 在调用飞行途中结束的上下文是取消，不是失败。上面的步骤入口检查只能看到已经
		// 结束的上下文；这一个在请求中途结束，故只剩上下文本身作证据。报成错误会使
		// 中止的运行与 provider 故障不可区分，重试策略随后就会重试调用方已取消的运行。
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctx, runResult(cur.produced, cur.usage, protocol.TerminateCanceled, ctxErr), true
		}
		return ctx, runResult(cur.produced, cur.usage, protocol.TerminateError, err), true
	}
	if stepRes != nil {
		return ctx, stepRes, true
	}
	return ctx, nil, false
}

// runPendingToolPhase executes the tool calls a suspended run left unresolved,
// before the model is asked again. It returns the same (ctx, result, done)
// triple as runOneStep: done is true only when the phase ended on a control
// signal or failure.
//
// runPendingToolPhase 在再次询问模型前执行挂起运行遗留的未决工具调用。它返回与
// runOneStep 相同的 (ctx, result, done) 三元组：仅当相位以控制信号或失败结束时
// done 为真。
func (s *React) runPendingToolPhase(
	ctx context.Context,
	runCtx contract.RunContext,
	ports contract.Ports,
	conv contract.Conversation,
	emit func(context.Context, *protocol.Frame),
	cur *reactCursor,
	pending []protocol.Call,
) (context.Context, *protocol.Result, bool) {
	results, phaseErr := execToolPhase(ctx, runCtx, ports, &protocol.Message{ToolCalls: pending}, func(ev *protocol.Frame) { emit(ctx, ev) })
	conv.Append(results...)
	cur.produced = append(cur.produced, results...)
	if phaseErr == nil {
		return ctx, nil, false
	}
	if errors.Is(phaseErr, contract.ErrInputSuspended) {
		return ctx, runResult(cur.produced, cur.usage, protocol.TerminateAwaitingInput, nil), true
	}
	if r := stopResult(cur.produced, cur.usage, phaseErr); r != nil {
		return ctx, r, true
	}
	return ctx, runResult(cur.produced, cur.usage, protocol.TerminateError, phaseErr), true
}

// runStepBody is one model/tool step body: it performs the model call, appends
// its response, runs the tool phase when the model asked for tools, and returns
// a finished result when it did not. A non-nil result ends the run; a non-nil
// error is a control signal or failure the caller maps.
//
// runStepBody 是单个模型/工具步骤体：执行模型调用、追加其响应、在模型请求工具时
// 运行工具阶段，并在未请求时返回完成结果。非 nil 结果结束运行；非 nil 错误是调用
// 方映射的控制信号或失败。
func (s *React) runStepBody(
	ctx context.Context,
	runCtx contract.RunContext,
	ports contract.Ports,
	input *contract.KernelInput,
	conv contract.Conversation,
	emit func(context.Context, *protocol.Frame),
	cur *reactCursor,
	step int,
	info *protocol.StepInfo,
) (context.Context, *protocol.StepInfo, *protocol.Result, error) {
	stepMsgs := info.Messages

	resp, usage, modelErr := callModel(ctx, runCtx, ports, stepMsgs, input.InitialGenOpts, input.StreamMode, func(ev *protocol.Frame) { emit(ctx, ev) })
	if modelErr != nil {
		return ctx, info, nil, fmt.Errorf("step %d: %w", step, modelErr)
	}
	if resp == nil {
		return ctx, info, nil, fmt.Errorf("step %d: empty model response", step)
	}
	// An assistant message with no content, no tool calls and no content parts
	// is a provider artefact — e.g. a 200 response with an empty stream — and
	// must not be committed. The Window already guards against these in Append,
	// but rejecting it here gives the caller an actionable error instead of a
	// silent skip.
	//
	// 无 content、无 tool calls、无 content parts 的 assistant 消息是提供方
	// 产物——例如空流的 200 响应——不得提交。Window 在 Append 中已防御这一点，但
	// 在此拒绝它能让调用方拿到可操作的错误，而非静默跳过。
	if resp.Content == "" && len(resp.ToolCalls) == 0 && len(resp.ContentParts) == 0 {
		return ctx, info, nil, fmt.Errorf("step %d: empty model response", step)
	}
	if usage != nil {
		cur.usage = accumulateUsage(cur.usage, usage)
	}

	conv.Append(resp)
	cur.produced = append(cur.produced, resp)
	stepMsgs = append(stepMsgs, resp)

	hasToolCalls := len(resp.ToolCalls) > 0
	if hasToolCalls {
		results, phaseErr := execToolPhase(ctx, runCtx, ports, resp, func(ev *protocol.Frame) { emit(ctx, ev) })
		conv.Append(results...)
		cur.produced = append(cur.produced, results...)
		stepMsgs = append(stepMsgs, results...)
		if phaseErr != nil {
			// The tool phase ended on a control signal. Commit whatever
			// completed, then end the run in the state that signal denotes
			// (suspended park or orderly stop); ErrInputSuspended is mapped by
			// the caller, a StopError likewise.
			//
			// 工具阶段以控制信号结束。提交已完成的部分，再以该信号表示的状态结束
			// 运行（挂起停驻或有序停止）；ErrInputSuspended 由调用方映射，StopError
			// 同理。
			return ctx, info, nil, phaseErr
		}
	}

	info.Messages = stepMsgs
	info.HasToolCalls = hasToolCalls

	if !hasToolCalls {
		return ctx, info, runResult(cur.produced, cur.usage, protocol.TerminateFinished, nil), nil
	}
	return ctx, info, nil, nil
}

// applySteering drains the execution channel at a step boundary and folds
// the inputs into the conversation: messages become user turns (steering).
// The steering queue carries message inputs only; control inputs (abort,
// approval) never enter it, so this loop cannot observe them.
//
// applySteering 在 step 边界排空通道并折叠输入:消息成为 user 轮次
// (转向)。转向队列只承载消息输入；控制输入（abort/approval）从不进入队列，
// 故本循环观察不到它们。
func applySteering(ctx context.Context, runCtx contract.RunContext, conv contract.Conversation, produced *[]*protocol.Message) {
	if runCtx == nil || runCtx.Channel() == nil {
		return
	}
	for _, in := range runCtx.Channel().Drain() {
		msg := inboundMessage(in)
		conv.Append(msg)
		*produced = append(*produced, msg)
	}
}

// inboundMessage builds a user message from one steering input, carrying
// multimodal parts when present.
func inboundMessage(in protocol.Inbound) *protocol.Message {
	if len(in.Parts) > 0 {
		return protocol.NewUserMultimodalMessage(in.Parts...)
	}
	return protocol.NewUserMessage(in.Content)
}

// callModel performs one model call, streaming per-token events when stream
// mode is on and the execution carries an event publisher.
//
// Either path returns the call's token usage, and either path stamps it on the
// assistant message: a Conversation implementation sees messages only, so the
// usage must travel with the message for a context-window policy to measure the
// real context. Stamping here covers both providers without asking each one to
// duplicate it.
//
// callModel 执行一次模型调用：流模式下且有事件发布者时逐 token 发送事件。
//
// 两条路径都返回本次调用的 token 用量，也都把它挂在助手消息上：Conversation 实现
// 只见消息，故用量必须随消息同行，上下文窗口策略才测得到真实上下文。在此挂载使两个
// 提供方都覆盖到，而无需各自重复。
func callModel(ctx context.Context, runCtx contract.RunContext, ports contract.Ports, msgs []*protocol.Message, genOpts []protocol.GenOption, stream bool, send func(*protocol.Frame)) (*protocol.Message, *protocol.TokenUsage, error) {
	if !stream {
		resp, usage, err := ports.CallModel(ctx, runCtx, msgs, genOpts...)
		return stampUsage(resp, usage), usage, err
	}
	reader, err := ports.CallModelStream(ctx, runCtx, msgs, genOpts...)
	if err != nil {
		return nil, nil, err
	}
	resp, usage, err := collectStream(ctx, reader, send)
	if err != nil {
		return nil, nil, err
	}
	return stampUsage(resp, usage), usage, nil
}

// stampUsage attaches usage to resp, where a Conversation implementation can
// read it back after the loop appends the message.
//
// It lands in two places on purpose. Usage is the persisted field, so the report
// survives the process that measured it; Meta carries it for in-process readers
// that only follow the canonical message stream. Meta alone would have been lost
// on the first save.
//
// stampUsage 把用量挂到 resp 上，使 Conversation 实现在循环追加该消息后能读回它。
//
// 它刻意落在两处。Usage 是被持久化的字段，故该报告在测量它的进程结束后仍在；Meta 则
// 供只跟随规范消息流的进程内读者使用。仅有 Meta 会在首次保存时就丢失。
func stampUsage(resp *protocol.Message, usage *protocol.TokenUsage) *protocol.Message {
	if resp == nil || usage == nil {
		return resp
	}
	resp.Usage = usage
	if resp.Meta == nil {
		resp.Meta = map[string]any{}
	}
	resp.Meta[protocol.MetaUsage] = usage
	return resp
}

// collectStream drains a streaming response, forwarding token/reasoning events
// and merging tool-call deltas by index. It also surfaces the stream's token
// usage when the provider reports it via Message.Meta[protocol.MetaUsage]
// (OpenAI-style include_usage final chunk).
//
// It honors ctx between chunks: a stream does not end because the caller lost
// interest, so without this check a canceled run would keep pulling tokens
// until the provider finished generating. Ending here reports the cancellation
// the caller actually asked for, and the deferred Close releases the transport.
//
// collectStream 排空流式响应，转发 token/推理事件并按 index 合并工具调用增量。当
// 提供方经 Message.Meta[protocol.MetaUsage] 报告用量时（OpenAI 式 include_usage 末
// 块）也会给出。
//
// 它在 chunk 之间尊重 ctx：流不会因调用方失去兴趣而结束，故没有这项检查时，被取消
// 的运行会持续拉取 token 直至提供方生成完毕。在此结束才报告调用方真正要求的取消，
// 而延迟的 Close 释放传输。
func collectStream(ctx context.Context, reader protocol.StreamReader, send func(*protocol.Frame)) (*protocol.Message, *protocol.TokenUsage, error) {
	defer reader.Close()
	resp := &protocol.Message{Role: protocol.RoleAssistant}
	var (
		content   string
		reasoning string
		index     map[int]int
		usage     *protocol.TokenUsage
	)
	for {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		chunk, err := reader.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, nil, err
		}
		if chunk == nil {
			continue
		}
		if chunk.Meta != nil {
			if u, ok := chunk.Meta[protocol.MetaUsage].(*protocol.TokenUsage); ok && u != nil {
				usage = accumulateUsage(usage, u)
			}
		}
		if chunk.Content != "" {
			content += chunk.Content
			send(protocol.TokenFrame(chunk.Content))
		}
		if chunk.ReasoningContent != "" {
			reasoning += chunk.ReasoningContent
			send(protocol.ReasoningFrame(chunk.ReasoningContent))
		}
		for _, tc := range chunk.ToolCalls {
			mergeStreamToolCall(resp, tc, &index)
		}
	}
	resp.Content = content
	resp.ReasoningContent = reasoning
	return resp, usage, nil
}

// mergeStreamToolCall merges one tool-call delta into resp, keyed by the
// delta's Index (nil deltas append whole).
func mergeStreamToolCall(resp *protocol.Message, tc protocol.Call, index *map[int]int) {
	if tc.Index == nil {
		resp.ToolCalls = append(resp.ToolCalls, tc)
		return
	}
	if *index == nil {
		*index = map[int]int{}
	}
	pos, ok := (*index)[*tc.Index]
	if !ok {
		pos = len(resp.ToolCalls)
		(*index)[*tc.Index] = pos
		resp.ToolCalls = append(resp.ToolCalls, protocol.Call{Index: tc.Index})
	}
	t := &resp.ToolCalls[pos]
	if t.ID == "" {
		t.ID = tc.ID
	}
	if t.Type == "" {
		t.Type = tc.Type
	}
	t.Function.Name += tc.Function.Name
	t.Function.Arguments += tc.Function.Arguments
}

// execToolPhase executes the model's tool calls and returns the tool messages,
// emitting tool-call/tool-result events when a sender is present. suspended is
// true when the phase parked at awaiting-input, in which case the returned
// messages are only those calls that completed before the suspension.
//
// execToolPhase 执行模型的工具调用并返回工具消息，有发送方时发出工具调用/结果
// 事件。当相位停驻于 awaiting-input 时 suspended 为真，此时返回的消息仅为挂起前
// 已完成的调用。
func execToolPhase(ctx context.Context, runCtx contract.RunContext, ports contract.Ports, resp *protocol.Message, send func(*protocol.Frame)) ([]*protocol.Message, error) {
	calls := make([]*protocol.Call, len(resp.ToolCalls))
	for i := range resp.ToolCalls {
		calls[i] = &resp.ToolCalls[i]
	}
	if send != nil {
		for _, tc := range calls {
			send(protocol.ToolCallFrame(tc.Function.Name, tc.Function.Arguments, tc.ID))
		}
	}
	results, controlErr := ports.ExecTools(ctx, runCtx, calls)
	if send != nil {
		for _, m := range results {
			send(protocol.ToolResultFrame(m.ToolName, m.Content, m.ToolCallID))
		}
	}
	if controlErr != nil {
		return results, controlErr
	}
	if runCtx != nil && runCtx.Phase() == contract.PhaseAwaitingInput {
		return results, contract.ErrInputSuspended
	}
	return results, nil
}

// pendingToolCalls returns the tool calls of a bounded context that have no
// matching tool result, in order. The conversation is the single source of the
// resume position: a suspension leaves the assistant tool-call message without
// results, and a resume executes exactly those missing calls. It returns nil
// when the conversation has no unresolved tool call.
//
// pendingToolCalls 按序返回有界上下文中尚无对应工具结果的工具调用。会话是恢复
// 位置的单一来源：挂起使 assistant 工具调用消息缺少结果，恢复恰好执行这些缺失
// 调用。会话无未决工具调用时返回 nil。
func pendingToolCalls(msgs []*protocol.Message) []protocol.Call {
	start := -1
	for i := len(msgs) - 1; i >= 0; i-- {
		m := msgs[i]
		if m == nil || m.Role != protocol.RoleAssistant || len(m.ToolCalls) == 0 {
			continue
		}
		start = i
		break
	}
	if start < 0 {
		return nil
	}
	done := make(map[string]bool)
	for _, m := range msgs[start+1:] {
		if m != nil && m.ToolCallID != "" {
			done[m.ToolCallID] = true
		}
	}
	var pending []protocol.Call
	for _, tc := range msgs[start].ToolCalls {
		if !done[tc.ID] {
			pending = append(pending, tc)
		}
	}
	return pending
}

// stopResult maps an orderly-stop control signal to the run result it
// denotes, or returns nil when err is not a StopError. It is the single place
// a StopError becomes a TerminateAborted result, so every loop exit that can
// observe one maps it identically.
//
// stopResult 把有序停止控制信号映射为其表示的运行结果；err 非 StopError 时返回
// nil。它是 StopError 变为 TerminateAborted 结果的唯一处，使每个能观察到它的循环
// 出口映射一致。
func stopResult(produced []*protocol.Message, usage *protocol.TokenUsage, err error) *protocol.Result {
	var stop *contract.StopError
	if !errors.As(err, &stop) {
		return nil
	}
	reason := stop.Reason
	if reason == "" {
		reason = protocol.DefaultAbortReason
	}
	return runResult(produced, usage, protocol.TerminateAborted, protocol.AbortError(reason))
}

// runResult builds a result whose Messages are the run's trace and whose
// Content is its last assistant message.
func runResult(produced []*protocol.Message, usage *protocol.TokenUsage, reason protocol.TerminateReason, err error) *protocol.Result {
	return &protocol.Result{
		Content:    lastContent(produced),
		Messages:   produced,
		TokenUsage: usage,
		Reason:     reason,
		Err:        err,
	}
}

// lastContent returns the last assistant message's text content.
func lastContent(msgs []*protocol.Message) string {
	for i := len(msgs) - 1; i >= 0; i-- {
		m := msgs[i]
		if m != nil && m.Role == protocol.RoleAssistant && m.Content != "" {
			return m.Content
		}
	}
	return ""
}

// accumulateUsage adds one call's usage into the running total.
//
// The cache fields accumulate too: a turn that spans several calls must sum
// every call's cache traffic, or the reported hit rate would describe only the
// last call.
//
// accumulateUsage 把单次调用的用量累加进总计。
//
// 缓存字段同样累加：跨多次调用的一轮必须汇总每次的缓存流量，否则上报的命中率只描述
// 最后一次调用。
func accumulateUsage(total, add *protocol.TokenUsage) *protocol.TokenUsage {
	if add == nil {
		return total
	}
	if total == nil {
		return &protocol.TokenUsage{
			PromptTokens:     add.PromptTokens,
			CompletionTokens: add.CompletionTokens,
			TotalTokens:      add.TotalTokens,
			CacheReadTokens:  add.CacheReadTokens,
			CacheWriteTokens: add.CacheWriteTokens,
		}
	}
	total.PromptTokens += add.PromptTokens
	total.CompletionTokens += add.CompletionTokens
	total.TotalTokens += add.TotalTokens
	total.CacheReadTokens += add.CacheReadTokens
	total.CacheWriteTokens += add.CacheWriteTokens
	return total
}

package react

import (
	"context"
	"errors"
	"fmt"
	"github.com/go-gocel/gocel/conversation"
	"github.com/go-gocel/gocel/event"
	loopports "github.com/go-gocel/gocel/internal/loop/ports"
	"github.com/go-gocel/gocel/internal/loop/runctx"
	"github.com/go-gocel/gocel/internal/obs"
	"github.com/go-gocel/gocel/model"
	"github.com/go-gocel/gocel/result"
	"log/slog"
	"time"
)

// React is the generic ReAct agent loop. It drives the model/tool cycle
// until the model answers without tool calls or, when a budget is set, the step
// budget is exhausted. No budget is the default: a healthy long task is never
// cut short by a count the engine chose.
//
// The loop owns the conversation for the duration of a run: it appends every
// produced message to the conversation.Conversation and reads the bounded context from it.
// It never reconstructs state from its own output - the conversation is the
// single source.
//
// React 是通用 ReAct 循环。它驱动模型/工具循环,直到模型不再调用工具直接
// 作答,或在设定了预算时步数预算耗尽。默认没有预算:健康的长任务绝不会被引擎
// 自己选定的计数截断。步数预算只有一个来源：每次运行的 KernelInput。
//
// 循环在一次运行期间拥有会话:把每条产出消息追加进 conversation.Conversation,并从其读取
// 有界上下文;绝不从自己的输出反推状态--会话是唯一来源。
type React struct{}

// New builds a React, returning the public Kernel contract.
// New 构建 React,返回公共 Kernel 契约。
func NewReact() Kernel {
	return &React{}
}

var _ Kernel = (*React)(nil)

// Run executes the ReAct loop and returns the result. Result.Messages carries
// this run's trace (the new input plus everything the loop produced), not the
// whole conversation - the conversation remains the durable state.
//
// Run 执行 ReAct 循环并返回结果。Result.Messages 携带本轮轨迹(新输入加上
// 循环产出的一切),而非整段会话--会话仍是持久状态。
func (s *React) Run(ctx context.Context, runCtx runctx.RunContext, ports loopports.Ports, input *KernelInput) (out *result.Result) {
	start := time.Now()
	defer func() {
		attrs := []slog.Attr{obs.Duration(start)}
		attrs = append(attrs, resultAttrs(out)...)
		if out != nil && out.Err != nil {
			logRun(runCtx, ctx, slog.LevelError, "kernel run finished with error", attrs...)
		} else {
			logRun(runCtx, ctx, slog.LevelInfo, "kernel run finished", attrs...)
		}
	}()
	if input == nil {
		err := errors.New("react: nil input")
		logRunErr(runCtx, ctx, slog.LevelError, "kernel run rejected nil input", err)
		return runResult(nil, nil, result.TerminateError, err)
	}
	if input.Conversation == nil {
		err := errors.New("react: nil conversation")
		logRunErr(runCtx, ctx, slog.LevelError, "kernel run rejected nil conversation", err)
		return runResult(nil, nil, result.TerminateError, err)
	}
	conv := input.Conversation
	maxSteps := input.MaxSteps
	logRun(runCtx, ctx, slog.LevelInfo, "kernel run started",
		slog.Any(obs.KeyAgent, input.AgentName),
		slog.Any(obs.KeyMessageCount, len(input.Input)),
		slog.Any("max_steps", maxSteps),
		slog.Any("stream", input.StreamMode),
		slog.Any("conversation_type", convType(conv)))
	// Events leave through the single publish endpoint: the run context stamps
	// run identity and forwards to the execution's bound Channel (D3).
	emit := func(ctx context.Context, ev *event.Frame) {
		if runCtx != nil {
			runCtx.Emit(ctx, ev)
		}
	}

	// cur carries the loop's mutable accumulators: this run's trace (the new
	// input plus every message the loop appends) and the accumulated usage.
	cur := &reactCursor{produced: make([]*model.Message, 0, len(input.Input)+4)}
	if len(input.Input) > 0 {
		logConversationAppend(runCtx, ctx, "input", conv, len(input.Input))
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
			res  *result.Result
			done bool
		)
		ctx, res, done = s.runOneStep(ctx, runCtx, ports, input, conv, emit, cur, step, maxSteps)
		if done {
			if res != nil && res.Reason == result.TerminateMaxSteps {
				logRun(runCtx, ctx, slog.LevelWarn, "step budget exhausted",
					slog.Any("max_steps", maxSteps))
			}
			return res
		}
	}

	logRun(runCtx, ctx, slog.LevelWarn, "step budget exhausted",
		slog.Any("max_steps", maxSteps))
	return runResult(cur.produced, cur.usage, result.TerminateMaxSteps, nil)
}

func convType(c conversation.Conversation) string {
	if c == nil {
		return "<nil>"
	}
	return fmt.Sprintf("%T", c)
}

// reactCursor carries the loop's mutable accumulators between steps: the run
// trace produced so far and the accumulated token usage.
//
// reactCursor 承载循环在步骤之间传递的可变累加器：迄今产出的运行轨迹与累计 token
// 用量。
type reactCursor struct {
	produced []*model.Message
	usage    *model.TokenUsage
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
	runCtx runctx.RunContext,
	ports loopports.Ports,
	input *KernelInput,
	conv conversation.Conversation,
	emit func(context.Context, *event.Frame),
	cur *reactCursor,
	step, maxSteps int,
) (context.Context, *result.Result, bool) {
	if ctx.Err() != nil {
		logRunErr(runCtx, ctx, slog.LevelInfo, "step skipped: context ended", ctx.Err(),
			slog.Any(obs.KeyStep, step))
		return ctx, runResult(cur.produced, cur.usage, result.TerminateCanceled, ctx.Err()), true
	}

	// Step-boundary safe point: consume steering inputs injected on the
	// channel. Model/tool calls in flight are never split.
	if err := applySteering(ctx, runCtx, conv, &cur.produced); err != nil {
		logRunErr(runCtx, ctx, slog.LevelError, "steering input failed", err,
			slog.Any(obs.KeyStep, step))
		return ctx, runResult(cur.produced, cur.usage, result.TerminateError, err), true
	}

	// Apply the window policy, then build the bounded context. Context
	// returns an isolated copy, so an interceptor rewriting the model call
	// can never mutate the durable conversation.
	compactStart := time.Now()
	if err := conv.Compact(ctx); err != nil {
		// The context is bounded either way; what was lost is the summary.
		// Surface it on the stream — a silent fall-back to the elision note
		// would hide a loss the model is about to pay for.
		//
		// 上下文无论如何都被限定了；丢失的是摘要。把它放到流上——静默回退到省略
		// 说明会隐藏一笔模型即将付出的代价。
		logRunErr(runCtx, ctx, slog.LevelWarn, "conversation compact failed", err,
			slog.Any(obs.KeyStep, step),
			slog.String("conversation_type", convType(conv)),
			obs.Duration(compactStart))
		runCtx.Emit(ctx, event.CompactionFailedFrame(err))
	} else {
		logRun(runCtx, ctx, slog.LevelDebug, "conversation compacted",
			slog.Any(obs.KeyStep, step),
			slog.String("conversation_type", convType(conv)),
			obs.Duration(compactStart))
	}
	contextStart := time.Now()
	msgs := conv.Context(ctx)
	logRun(runCtx, ctx, slog.LevelInfo, "conversation context built",
		slog.Any(obs.KeyStep, step),
		slog.Any(obs.KeyMessageCount, len(msgs)),
		slog.String("conversation_type", convType(conv)),
		obs.Duration(contextStart))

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
		logRun(runCtx, ctx, slog.LevelInfo, "resuming pending tool calls",
			slog.Any(obs.KeyStep, step),
			slog.Any(obs.KeyCount, len(pending)))
		return s.runPendingToolPhase(ctx, runCtx, ports, conv, emit, cur, pending)
	}

	stepInfo := &loopports.StepInfo{
		AgentName: input.AgentName,
		Messages:  msgs,
		StepIndex: step,
		MaxSteps:  maxSteps,
	}
	var stepRes *result.Result
	ctx, _, err := ports.RunStep(ctx, runCtx, stepInfo, func(ctx context.Context, info *loopports.StepInfo) (context.Context, *loopports.StepInfo, error) {
		outCtx, outInfo, res, err := s.runStepBody(ctx, runCtx, ports, input, conv, emit, cur, step, info)
		stepRes = res
		return outCtx, outInfo, err
	})

	if errors.Is(err, runctx.ErrInputSuspended) {
		logRun(runCtx, ctx, slog.LevelInfo, "run parked awaiting input",
			slog.Any(obs.KeyStep, step))
		return ctx, runResult(cur.produced, cur.usage, result.TerminateAwaitingInput, nil), true
	}
	// An orderly stop is a control signal, not a failure: the loop halts and
	// the reason reaches the caller as an abort, distinct from TerminateError.
	//
	// 有序停止是控制信号而非失败：循环停下，原因作为中止抵达调用方，区别于
	// TerminateError。
	if r := stopResult(cur.produced, cur.usage, err); r != nil {
		logRunErr(runCtx, ctx, slog.LevelWarn, "run stopped by control signal", err,
			slog.Any(obs.KeyStep, step))
		return ctx, r, true
	}
	if err != nil {
		r, done := s.mapStepError(ctx, runCtx, cur, err, step)
		return ctx, r, done
	}
	if stepRes != nil {
		return ctx, stepRes, true
	}
	return ctx, nil, false
}

// mapStepError maps a step failure to its terminal result. A context that
// ended while a call was in flight is a cancellation, not a failure: only the
// context itself distinguishes an aborted run from a provider fault.
//
// mapStepError 把步骤失败映射为终态结果。在调用飞行途中结束的上下文是取消而非
// 失败：只有上下文本身能把中止的运行与 provider 故障区分开。
func (s *React) mapStepError(ctx context.Context, runCtx runctx.RunContext, cur *reactCursor, err error, step int) (*result.Result, bool) {
	if ctxErr := ctx.Err(); ctxErr != nil {
		logRunErr(runCtx, ctx, slog.LevelInfo, "run canceled during step", ctxErr,
			slog.Any(obs.KeyStep, step))
		return runResult(cur.produced, cur.usage, result.TerminateCanceled, ctxErr), true
	}
	logRunErr(runCtx, ctx, slog.LevelError, "step failed", err,
		slog.Any(obs.KeyStep, step))
	return runResult(cur.produced, cur.usage, result.TerminateError, err), true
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
	runCtx runctx.RunContext,
	ports loopports.Ports,
	conv conversation.Conversation,
	emit func(context.Context, *event.Frame),
	cur *reactCursor,
	pending []model.Call,
) (context.Context, *result.Result, bool) {
	results, phaseErr := execToolPhase(ctx, runCtx, ports, &model.Message{ToolCalls: pending}, func(ev *event.Frame) { emit(ctx, ev) })
	logRunErr(runCtx, ctx, slog.LevelInfo, "pending tool phase finished", phaseErr,
		slog.Any(obs.KeyCount, len(results)))
	logConversationAppend(runCtx, ctx, "pending_tool_results", conv, len(results))
	conv.Append(results...)
	cur.produced = append(cur.produced, results...)
	if phaseErr == nil {
		return ctx, nil, false
	}
	if errors.Is(phaseErr, runctx.ErrInputSuspended) {
		return ctx, runResult(cur.produced, cur.usage, result.TerminateAwaitingInput, nil), true
	}
	if r := stopResult(cur.produced, cur.usage, phaseErr); r != nil {
		return ctx, r, true
	}
	return ctx, runResult(cur.produced, cur.usage, result.TerminateError, phaseErr), true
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
	runCtx runctx.RunContext,
	ports loopports.Ports,
	input *KernelInput,
	conv conversation.Conversation,
	emit func(context.Context, *event.Frame),
	cur *reactCursor,
	step int,
	info *loopports.StepInfo,
) (context.Context, *loopports.StepInfo, *result.Result, error) {
	stepMsgs := info.Messages

	modelStart := time.Now()
	resp, usage, modelErr := callModel(ctx, runCtx, ports, stepMsgs, input.InitialGenOpts, input.StreamMode, func(ev *event.Frame) { emit(ctx, ev) })
	if modelErr != nil {
		logRunErr(runCtx, ctx, slog.LevelError, "step model call failed", modelErr,
			slog.Any(obs.KeyStep, step), obs.Duration(modelStart))
		return ctx, info, nil, fmt.Errorf("step %d: %w", step, modelErr)
	}
	if resp == nil {
		err := fmt.Errorf("step %d: empty model response", step)
		logRunErr(runCtx, ctx, slog.LevelError, "step model response empty", err,
			slog.Any(obs.KeyStep, step), obs.Duration(modelStart))
		return ctx, info, nil, err
	}
	attrs := []slog.Attr{
		slog.Any(obs.KeyStep, step),
		slog.Any(obs.KeyRole, string(resp.Role)),
		slog.Any(obs.KeyContentBytes, len(resp.Content)),
		slog.Any("reasoning_bytes", len(resp.ReasoningContent)),
		slog.Any("tool_calls", len(resp.ToolCalls)),
		slog.Any("content", resp.Content),
		obs.Duration(modelStart),
	}
	if usage != nil {
		attrs = append(attrs,
			slog.Any(obs.KeyTokens, usage.TotalTokens),
			slog.Any("prompt_tokens", usage.PromptTokens),
			slog.Any("completion_tokens", usage.CompletionTokens))
	}
	logRun(runCtx, ctx, slog.LevelInfo, "step model response", attrs...)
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
		err := fmt.Errorf("step %d: empty model response", step)
		logRunErr(runCtx, ctx, slog.LevelError, "step model response unusable", err)
		return ctx, info, nil, err
	}
	if usage != nil {
		cur.usage = accumulateUsage(cur.usage, usage)
	}

	logConversationAppend(runCtx, ctx, "assistant_response", conv, 1)
	conv.Append(resp)
	cur.produced = append(cur.produced, resp)
	stepMsgs = append(stepMsgs, resp)

	hasToolCalls := len(resp.ToolCalls) > 0
	if hasToolCalls {
		logRun(runCtx, ctx, slog.LevelInfo, "tool phase started",
			slog.Any(obs.KeyStep, step),
			slog.Any(obs.KeyCount, len(resp.ToolCalls)),
			slog.Any(obs.KeyNames, callNames(resp.ToolCalls)))
		results, phaseErr := execToolPhase(ctx, runCtx, ports, resp, func(ev *event.Frame) { emit(ctx, ev) })
		logRunErr(runCtx, ctx, slog.LevelInfo, "tool phase finished", phaseErr,
			slog.Any(obs.KeyStep, step),
			slog.Any(obs.KeyCount, len(results)))
		logConversationAppend(runCtx, ctx, "tool_results", conv, len(results))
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
		logRun(runCtx, ctx, slog.LevelInfo, "step finished: final answer",
			slog.Any(obs.KeyStep, step))
		return ctx, info, runResult(cur.produced, cur.usage, result.TerminateFinished, nil), nil
	}
	return ctx, info, nil, nil
}

func callNames(calls []model.Call) []string {
	names := make([]string, 0, len(calls))
	for _, c := range calls {
		names = append(names, c.Function.Name)
	}
	return names
}

// applySteering drains the execution channel at a step boundary and folds
// the inputs into the conversation: messages become user turns (steering).
// The steering queue carries message inputs only; control inputs (abort,
// approval) never enter it, so this loop cannot observe them.
//
// applySteering 在 step 边界排空通道并折叠输入:消息成为 user 轮次
// (转向)。转向队列只承载消息输入；控制输入（abort/approval）从不进入队列，
// 故本循环观察不到它们。

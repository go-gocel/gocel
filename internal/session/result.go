package session

import (
	"fmt"

	"github.com/go-gocel/gocel/internal/model"
)

// TerminateReason explains why an agent execution ended. The engine sets it;
// consumers use it to distinguish success from budget/cancellation outcomes.
//
// TerminateReason 解释 Agent 执行结束的原因。引擎设置它；
// 消费方用它区分成功与预算/取消等结果。
type TerminateReason int

const (
	// TerminateUnknown is the zero value; engines always set a concrete reason.
	// TerminateUnknown 是零值；引擎总是设置具体原因。
	TerminateUnknown TerminateReason = iota
	// TerminateFinished means the policy decided the task is done.
	// TerminateFinished 表示策略判定任务已完成。
	TerminateFinished
	// TerminateMaxSteps means the step budget was exhausted.
	// TerminateMaxSteps 表示步骤预算已耗尽。
	TerminateMaxSteps
	// TerminateAborted means the policy aborted with an error.
	// TerminateAborted 表示策略因错误中止。
	TerminateAborted
	// TerminateCanceled means the context was canceled (or timed out).
	// TerminateCanceled 表示上下文被取消（或超时）。
	TerminateCanceled
	// TerminateError means a runtime error (model/tool/hook failure) ended the run.
	// TerminateError 表示运行时错误（模型/工具/钩子失败）导致运行结束。
	TerminateError
	// TerminateAwaitingInput means the run parked at awaiting-input: a tool
	// phase needed an external input and a suspending strategy handed control
	// back instead of blocking. It is not a failure — the run is resumable.
	// TerminateAwaitingInput 表示运行停驻于 awaiting-input：工具阶段需要外部输入，
	// 且挂起策略交还控制而非阻塞。它不是失败——运行可恢复。
	TerminateAwaitingInput
)

// String returns a human-readable name for the reason.
// String 返回原因的人类可读名称。
func (r TerminateReason) String() string {
	switch r {
	case TerminateFinished:
		return "finished"
	case TerminateMaxSteps:
		return "max_steps"
	case TerminateAborted:
		return "aborted"
	case TerminateCanceled:
		return "canceled"
	case TerminateError:
		return "error"
	case TerminateAwaitingInput:
		return "awaiting_input"
	default:
		return "unknown"
	}
}

// DefaultAbortReason is the fallback abort reason used when an abort signal
// carries no explicit content. It is the single source of truth for the default,
// shared by every abort path (the runner's channel watcher and the stop-signal
// mapping).
//
// DefaultAbortReason 是中止信号未携带明确内容时使用的默认中止原因。它是该默认值的
// 单一来源，供所有中止路径（runner 的通道监听者与停止信号映射）共享。
const DefaultAbortReason = "steering abort"

// AbortError renders an abort reason in the shape every abort path emits, so a
// channel-watcher abort and a run-stop abort carry an identical error form.
// This is the single source of truth for that format; callers must not
// re-format it.
//
// AbortError 以每条中止路径都使用的一致形式渲染中止原因，使通道监听中止与
// 运行停止中止携带相同的错误形态。这是该格式的单一来源，调用方不得重新
// 格式化。
func AbortError(reason string) error {
	return fmt.Errorf("engine: %s", reason)
}

// Result is the synchronous result of an Agent execution.
// Agent.Run returns *Result—it blocks until execution completes.
//
// Result 是 Agent 同步执行的结果。Agent.Run 返回 *Result，阻塞直到执行完成。
type Result struct {
	// Content is the final text output of the agent.
	// Content 是 Agent 的最终文本输出。
	Content string
	// Messages contains this run's trace (the new input plus everything the
	// loop produced), for continued conversation or debugging. It is not the
	// whole conversation — the conversation is durable state owned by the
	// session, not carried in every result. Because the trace already includes
	// its input, it must never be fed back into AgentInput.Messages of a
	// continuing conversation: the input would be appended a second time.
	//
	// Messages 包含本轮轨迹（新输入加上循环产出的一切），用于继续对话或调试。
	// 它不是整段会话——会话是由 session 拥有的持久状态，不随每个结果携带。由于
	// 轨迹已含本轮输入，故绝不可回放进连续会话的 AgentInput.Messages：输入会被再
	// 追加一次。
	Messages []*model.Message
	// TokenUsage is the total token consumption.
	// TokenUsage 是总 Token 消耗。
	TokenUsage *model.TokenUsage
	// Reason is the termination reason set by the engine.
	// Reason 是引擎设置的终止原因。
	Reason TerminateReason
	// Err is the execution error, if any.
	// Err 是执行错误（如有）。
	Err error
}

// IsSuccess returns true if the execution completed without error.
//
// IsSuccess 返回执行是否成功完成。
func (r *Result) IsSuccess() bool {
	return r != nil && r.Err == nil
}

// IsFailure returns true if the execution ended with an error.
//
// IsFailure 返回执行是否出错。
func (r *Result) IsFailure() bool {
	return r != nil && r.Err != nil
}

// LastMessage returns the last message in the conversation trace.
// Returns nil if there are no messages.
//
// LastMessage 返回对话轨迹的最后一条消息。没有消息时返回 nil。
func (r *Result) LastMessage() *model.Message {
	if r == nil || len(r.Messages) == 0 {
		return nil
	}
	return r.Messages[len(r.Messages)-1]
}

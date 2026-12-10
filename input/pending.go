package input

import (
	"time"

	"github.com/go-gocel/gocel/event"
)

// PendingInput is the authoritative record of one outstanding human-in-the-loop
// request. It is written to the State port while a run awaits input, so the
// question and the run's position survive a droppable Frame (H3/H5): a Frame
// is advisory, this record is the truth a Resume reads.
//
// PendingInput is the single source for what the run waits on and for the
// correlation id a reply must carry.
//
// PendingInput 是单个未决人工介入请求的权威记录。运行等待输入期间写入 State
// 端口，使问题与运行位置不因可丢 Frame 而丢失（H3/H5）：Frame 是建议性的，
// 此记录才是 Resume 读取的真相。
//
// PendingInput 是「运行在等什么」与「应答须携带的关联 id」的单一来源。
type PendingInput struct {
	// RequestID correlates the request with the reply. Empty when the caller
	// does not mint one; RequestInput fills it.
	// RequestID 关联请求与应答。调用方未生成时为空；RequestInput 会补上。
	RequestID string `json:"request_id"`

	// Kind is one of the InputKind* tags (e.g. approval).
	// Kind 是 InputKind* 标签之一（如 approval）。
	Kind string `json:"kind"`

	// Prompt is the human-facing question.
	// Prompt 是面向人类的问题。
	Prompt string `json:"prompt"`

	// Tool and Args describe the call under review, when the request is about
	// a tool call.
	// Tool 与 Args 描述受审的调用（当请求针对某次工具调用时）。
	Tool string `json:"tool,omitempty"`
	Args string `json:"args,omitempty"`

	// RunPath is the requesting run's hierarchy path, stamped by RequestInput.
	// RunPath 是请求方的运行层级路径，由 RequestInput 盖上。
	RunPath string `json:"run_path,omitempty"`

	// Timeout bounds how long the strategy waits for a reply; zero means no
	// budget. A blocking strategy (the in-process default) enforces it directly
	// and denies on expiry. A persistent strategy has no live waiter, so it is
	// re-evaluated at resume time against CreatedAt: a reply arriving after the
	// deadline is not honored and expires to a denial, matching the blocking
	// strategy. It is the caller's wait budget, carried as data so it survives
	// a persistent suspension.
	//
	// Timeout 限定策略等待应答的时长；零值表示无预算。阻塞策略（进程内默认）直接
	// 强制，过期即拒绝。持久策略无存活等待者，故在恢复时针对 CreatedAt 重新求值：
	// 截止后到达的应答不被采纳，过期即拒绝，与阻塞策略一致。它是调用方的等待预算，
	// 作为数据携带，以便跨持久挂起存活。
	Timeout time.Duration `json:"timeout,omitempty"`

	// CreatedAt is when the request was recorded.
	// CreatedAt 是请求被记录的时刻。
	CreatedAt time.Time `json:"created_at,omitempty"`
}

// PendingInputStatePrefix is the StateManager key prefix under which a pending
// request is recorded authoritatively. The full key is the prefix plus the
// request id, so concurrent requests never clobber one another.
//
// PendingInputStatePrefix 是待决请求权威记录于 StateManager 的键前缀。完整键为
// 前缀 + 请求 id，故并发请求互不覆盖。
const PendingInputStatePrefix = "gocel.pending_input:"

// PendingInputStateKey returns the authoritative StateManager key for one
// pending request.
//
// PendingInputStateKey 返回单个待决请求的权威 StateManager 键。
func PendingInputStateKey(requestID string) string { return PendingInputStatePrefix + requestID }

// Frame renders the pending request as the interrupt frame a UI shows: the
// request's id rides on RequestID, the question on Content, and what the
// request is about (tool, arguments) on the tool fields.
//
// Frame 把待决请求渲染为 UI 展示的中断帧：请求 id 放在 RequestID，问题放在
// Content，请求所涉的工具与参数放在工具字段。
func (p PendingInput) Frame() *event.Frame {
	return &event.Frame{
		Kind:      event.FrameMark,
		Mark:      event.MarkInterrupt,
		RequestID: p.RequestID,
		Content:   p.Prompt,
		ToolName:  p.Tool,
		ToolArgs:  p.Args,
	}
}

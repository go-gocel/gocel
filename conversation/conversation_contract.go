package conversation

import (
	"context"
	"github.com/go-gocel/gocel/model"
)

// Conversation is the L1 port that owns the live conversation state the Kernel
// drives. The loop reads a bounded context for each model call and appends the
// messages it produces; the implementation owns persistence and the
// context-window policy. It is the single owner of conversation state — the
// loop never reconstructs state from its own output.
//
// Conversation 是 L1 端口，拥有 Kernel 驱动的活会话状态。循环每次模型调用读取
// 有界上下文，并追加产出消息；持久化与上下文窗口策略由实现方拥有。它是会话状态
// 的唯一所有者——循环绝不从自己的输出反推状态。
type Conversation interface {
	// SetSystemPrompt stores the charter that prefixes every model context.
	// It must be called before Compact/Context so the Window can prepend it.
	// The charter is framing, not transcript — it is never accumulated.
	//
	// SetSystemPrompt 存储前缀于每个模型上下文的宪章。必须在 Compact/Context
	// 之前调用，使 Window 可将其置顶。宪章是框架而非轨迹——永不累积。
	SetSystemPrompt(prompt string)

	// Compact applies the context-window policy before the next model call.
	// Implementations may summarize or drop old messages; the framework owns
	// when this runs, the implementation owns what it does.
	//
	// An error means the policy could not do what it wanted — typically a
	// summarizer that failed — and the context was bounded without it. The
	// run continues on the bounded context; the caller decides how to surface
	// the failure. A policy that drops messages silently and returns nil is
	// hiding a loss the model will pay for; report it.
	//
	// Compact 在下次模型调用前应用上下文窗口策略。实现方可摘要或丢弃旧消息；
	// 框架拥有调用时机，实现方拥有行为。
	//
	// 错误表示策略未能如愿——通常是摘要器失败——上下文在没有它的情况下被限定了。
	// 运行在限定的上下文上继续；调用方决定如何呈现该失败。静默丢弃消息并返回 nil
	// 的策略是在隐藏一笔模型将要付出的代价；请报告它。
	Compact(ctx context.Context) error

	// Context returns the message list to send to the model, already bounded
	// by the implementation's context-window policy. Callers treat the result
	// as read-only.
	//
	// Context 返回发给模型的消息列表，已由实现方的上下文窗口策略限定。调用方
	// 视其为只读。
	Context(ctx context.Context) []*model.Message

	// Append commits messages produced during the run.
	//
	// Append 提交运行期间产出的消息。
	Append(msgs ...*model.Message)
}

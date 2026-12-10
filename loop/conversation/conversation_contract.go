package conversation

import (
	"context"

	"github.com/go-gocel/gocel/protocol"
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
	// Compact 在下次模型调用前应用上下文窗口策略。实现方可摘要或丢弃旧消息；
	// 框架拥有调用时机，实现方拥有行为。
	Compact(ctx context.Context)

	// Context returns the message list to send to the model, already bounded
	// by the implementation's context-window policy. Callers treat the result
	// as read-only.
	//
	// Context 返回发给模型的消息列表，已由实现方的上下文窗口策略限定。调用方
	// 视其为只读。
	Context(ctx context.Context) []*protocol.Message

	// Append commits messages produced during the run.
	//
	// Append 提交运行期间产出的消息。
	Append(msgs ...*protocol.Message)
}

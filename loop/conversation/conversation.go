package conversation

import (
	"context"
	"sync"

	contract "github.com/go-gocel/gocel/contract"
	"github.com/go-gocel/gocel/protocol"
)

// Memory is the in-memory contract.Conversation: the session's live message
// history, appended by the loop and read as the bounded model context. It
// applies no context-window policy — Compact is a no-op, so Context returns
// every committed message.
//
// It is concurrency-safe: the loop appends while a host may read the history
// for display.
//
// Memory 是内存版 contract.Conversation：会话的活消息历史，由循环追加、作为
// 有界模型上下文读取。它不应用上下文窗口策略——Compact 为空操作，故 Context
// 返回全部已提交消息。
//
// 它并发安全：循环追加时宿主可能为展示而读取历史。
type Memory struct {
	mu           sync.RWMutex
	systemPrompt string
	msgs         []*protocol.Message
}

var _ contract.Conversation = (*Memory)(nil)

// New builds an empty in-memory conversation.
// New 构建空的会话内存实现。
func NewConversation() *Memory { return &Memory{} }

// SetSystemPrompt stores the system charter so Context() can prepend it.
// Memory applies no budget policy, so overhead is irrelevant.
//
// SetSystemPrompt 存储系统宪章使 Context() 可将其置顶。Memory 不应用预算策略，
// 故开销无关。
func (c *Memory) SetSystemPrompt(prompt string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.systemPrompt = prompt
}

// Compact applies no context-window policy.
// Compact 不应用上下文窗口策略。
func (*Memory) Compact(context.Context) {}

// Context returns a copy of the committed messages with the system prompt
// prepended (when set), so a caller (or an interceptor rewriting a model call)
// can never mutate the durable history through the slice it was handed.
//
// Context 返回已提交消息的副本（设了系统提示词时置于首位），使调用方（或改写
// 模型调用的拦截器）无法经所得切片变更持久历史。
func (c *Memory) Context(context.Context) []*protocol.Message {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.systemPrompt == "" {
		out := make([]*protocol.Message, len(c.msgs))
		copy(out, c.msgs)
		return out
	}
	out := make([]*protocol.Message, 0, len(c.msgs)+1)
	out = append(out, protocol.NewSystemMessage(c.systemPrompt))
	out = append(out, c.msgs...)
	return out
}

// Append commits produced messages to the history. System messages and empty
// assistant messages are dropped — consistent with Window: the system charter
// flows through SetSystemPrompt, and an assistant with no content or tool calls
// is not a meaningful turn.
//
// Append 把产出的消息提交进历史。系统消息与空 assistant 消息被丢弃——与 Window
// 一致：系统宪章经 SetSystemPrompt 流入，无 content 或 tool call 的 assistant 不是
// 有意义的轮次。
func (c *Memory) Append(msgs ...*protocol.Message) {
	if len(msgs) == 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, m := range msgs {
		if m == nil {
			continue
		}
		if m.Role == protocol.RoleSystem {
			continue
		}
		if m.Role == protocol.RoleAssistant &&
			m.Content == "" && len(m.ToolCalls) == 0 && len(m.ContentParts) == 0 {
			continue
		}
		c.msgs = append(c.msgs, m)
	}
}

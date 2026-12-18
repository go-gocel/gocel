package agent

import (
	"github.com/go-gocel/gocel/conversation"
	"github.com/go-gocel/gocel/window"
)

// newConversation builds the conversation state a turn drives: the window
// policy, with settings derived from what the agent already holds — the tool
// schemas' token cost, the model's declared context window, and the model
// itself as the summarizer. There is no in-memory alternative: the window
// policy is part of the base agent.
//
// newConversation 构建一轮驱动所用的会话状态：窗口策略，其设置由 agent 已持有的
// 东西推导——工具 schema 的 token 开销、模型声明的上下文窗口，以及作为摘要器的
// 模型本身。没有内存替代实现：窗口策略是最基础 agent 的一部分。
func (a *Agent) newConversation() conversation.Conversation {
	if a.cfg.conversation != nil {
		return a.cfg.conversation(a.model)
	}
	return window.NewWindow(window.Settings{
		Model:         a.model,
		FixedOverhead: a.registry.SchemaTokens(),
	})
}

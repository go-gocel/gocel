package agent

import (
	"context"
	"errors"

	"github.com/go-gocel/gocel/internal/loop/conversation"
	"github.com/go-gocel/gocel/internal/model"
	"github.com/go-gocel/gocel/internal/window"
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
	s := window.Settings{
		FixedOverhead: a.registry.SchemaTokens(),
		Summarize:     a.summarize,
	}
	if cw, ok := a.model.(model.ContextWindower); ok {
		// Only a window that survives the reply reserve becomes a token
		// budget; a smaller one would make every context look over-budget,
		// so the policy falls back to counting rounds instead.
		//
		// 只有扣掉回复预留后仍有余量的窗口才成为 token 预算；更小的窗口会让每个
		// 上下文都显得超预算，故策略回落为计轮数。
		if w := cw.ContextWindow(); w > window.DefaultReserveTokens {
			s.TokenBudget = w - window.DefaultReserveTokens
		}
	}
	return window.NewWindow(s)
}

// summarize answers the window's compaction request with the agent's own
// model. The window's Summarizer contract carries no run context, so this
// call bypasses the interceptor chain: it is not observed or accounted in any
// turn's usage, and a canceled run does not cancel an in-flight summary.
//
// summarize 以 agent 自己的模型应答窗口的压缩请求。窗口的 Summarizer 契约不携带
// 运行环境，故此调用绕过拦截器链：它不被观测、不计入任何一轮的用量，且取消运行
// 不会取消进行中的摘要。
func (a *Agent) summarize(dropped []*model.Message, previous string) (string, error) {
	msgs := []*model.Message{
		model.NewSystemMessage(window.CompactionSystemPrompt()),
		model.NewUserMessage(window.CompactionRequest(dropped, previous)),
	}
	resp, _, err := a.model.Generate(context.Background(), msgs)
	if err != nil {
		return "", err
	}
	if resp == nil || resp.Content == "" {
		return "", errors.New("gocel: conversation summary: model returned no content")
	}
	return resp.Content, nil
}

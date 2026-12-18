// examples/compact/main.go —— 手动压缩：默认策略与自定义策略。
//
// Compact 是 conversation.Conversation 的契约方法。无论用内置的 window 策略还是
// 自己实现一个会话，用户都能在需要的时刻主动压缩——不必等预算超限。
//
// 运行方式：GOCEL_BASE_URL=... GOCEL_MODEL=... GOCEL_API_KEY=... go run ./examples/compact
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"strings"

	"github.com/go-gocel/gocel/agent"
	"github.com/go-gocel/gocel/conversation"
	"github.com/go-gocel/gocel/model"
	"github.com/go-gocel/gocel/window"
)

// keepLast is a conversation that keeps only the last N messages and never
// summarizes — a valid policy when old turns are worthless (a stateless
// classifier, a one-shot tool). Compact is where it trims; the framework
// also calls Compact before every model call, so the trim happens
// automatically, and the user can call it by hand too.
//
// keepLast 只保留最近 N 条消息、从不摘要——当旧轮次没有价值时（无状态分类器、一次性
// 工具），这是一个合法的策略。Compact 是它裁剪的地方；框架在每次模型调用前也调
// Compact，所以裁剪会自动发生，用户也可以手动调。
type keepLast struct {
	n      int
	system string
	all    []*model.Message
}

var _ conversation.Conversation = (*keepLast)(nil)

func (k *keepLast) SetSystemPrompt(p string) { k.system = p }
func (k *keepLast) Append(msgs ...*model.Message) {
	k.all = append(k.all, msgs...)
}
func (k *keepLast) Compact(context.Context) error {
	if len(k.all) > k.n {
		k.all = append([]*model.Message(nil), k.all[len(k.all)-k.n:]...)
	}
	return nil
}
func (k *keepLast) Context(context.Context) []*model.Message {
	out := make([]*model.Message, 0, len(k.all)+1)
	if k.system != "" {
		out = append(out, model.NewSystemMessage(k.system))
	}
	return append(out, k.all...)
}

func main() {
	baseURL := os.Getenv("GOCEL_BASE_URL")
	modelName := os.Getenv("GOCEL_MODEL")
	apiKey := os.Getenv("GOCEL_API_KEY")
	if baseURL == "" || modelName == "" || apiKey == "" {
		log.Fatal("set GOCEL_BASE_URL, GOCEL_MODEL, GOCEL_API_KEY first")
	}
	m, err := agent.OpenAI(agent.OpenAIConfig{BaseURL: baseURL, Model: modelName, APIKey: apiKey})
	if err != nil {
		log.Fatal("model: ", err)
	}
	ctx := context.Background()

	// ── 一、默认策略：window.NewWindow，预算从模型取，手动压缩 ──────────────
	fmt.Println("=== 默认策略：window.NewWindow ===")
	// 预算故意设得很大，自动压缩不会触发；手动压缩由用户决定时机。
	// 工厂收到 agent 的模型，不必自己去拿。
	a, err := agent.New(
		agent.WithModel(m),
		agent.WithConversation(func(m model.ChatModel) conversation.Conversation {
			return window.NewWindow(window.Settings{Model: m, TokenBudget: 1_000_000})
		}),
	)
	if err != nil {
		log.Fatal("agent: ", err)
	}
	conv := a.NewConversation()
	for _, q := range []string{"记住暗号：琥珀色狐狸。只回复「记住了」。", "暗号是什么？只回复暗号。", "再说一遍。"} {
		res, err := a.RunTurn(ctx, conv, a.TurnInput(q))
		if err != nil {
			log.Fatal(err)
		}
		fmt.Printf("  用户: %s\n  模型: %s\n", q, strings.TrimSpace(res.Content))
	}

	// 两种压缩，语义不同：
	//   Compact    应用策略——只在超预算时裁剪。内核每次模型调用前调它；预算内
	//              手动调用是空调用。
	//   CompactNow  立即压缩——不管预算，保留最新一轮，其余摘要后丢弃。这是用户
	//              「觉得该压了」时调的。摘要失败返回错误，不会静默丢弃。
	if err := conv.Compact(ctx); err != nil {
		log.Fatalf("Compact: %v", err)
	}
	fmt.Printf("  [Compact] 预算内，上下文消息数 %d（策略认为不需要裁）\n", len(conv.Context(ctx)))
	w, ok := conv.(*window.Window)
	if !ok {
		log.Fatalf("conv is %T, want *window.Window", conv)
	}
	before := len(w.Context(ctx))
	if err := w.CompactNow(); err != nil {
		log.Fatalf("CompactNow: %v", err)
	}
	after := w.Context(ctx)
	fmt.Printf("  [CompactNow] 上下文消息数 %d -> %d\n", before, len(after))
	fmt.Printf("  [压缩后首条] %.60q\n", after[0].Content)
	a.Close()

	// ── 二、自定义会话：实现 conversation.Conversation，Compact 自己做 ──────
	fmt.Println("\n=== 自定义会话：keepLast（只留最近 2 条，不摘要）===")
	// keepLast 不需要模型的任何东西，忽略工厂参数
	b, err := agent.New(
		agent.WithModel(m),
		agent.WithConversation(func(model.ChatModel) conversation.Conversation {
			return &keepLast{n: 2, system: "你是一个简洁的助手。"}
		}),
	)
	if err != nil {
		log.Fatal("agent: ", err)
	}
	defer b.Close()
	conv2 := b.NewConversation()
	for _, q := range []string{"记住暗号：琥珀色狐狸。只回复「记住了」。", "暗号是什么？只回复暗号。"} {
		res, err := b.RunTurn(ctx, conv2, b.TurnInput(q))
		if err != nil {
			log.Fatal(err)
		}
		fmt.Printf("  用户: %s\n  模型: %s\n", q, strings.TrimSpace(res.Content))
	}
	fmt.Printf("  [上下文消息数] %d（策略只留最近 2 条，旧轮已不在）\n", len(conv2.Context(ctx)))
	if err := conv2.Compact(ctx); err != nil {
		log.Fatal(err)
	}
}

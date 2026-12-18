// examples/session/main.go —— 一个 agent 的完整生命周期：多轮对话、事件流、
// 上下文压缩、运行中变更。
//
// 这个例子回答四个 README 承诺过、但之前从未真实跑过的问题：
//  1. 同一个会话跑多轮，模型记得上一轮吗？（Window 会话的 Append/Context）
//  2. 消费者从 Events 读到的帧长什么样、顺序对不对？（事件流）
//  3. 上下文超出预算时，压缩真的发生吗？（模型摘要）
//  4. 运行中 Apply 装一个新工具，下一轮模型能用吗？（运行时变更）
//
// 为了让第 3 项必然发生，模型用一个小得离谱的 ContextWindow（通过 OpenAIConfig
// 声明），使第二轮就超预算。
//
// 运行方式：GOCEL_BASE_URL=... GOCEL_MODEL=... GOCEL_API_KEY=... go run ./examples/session
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"strings"
	"sync"

	"github.com/go-gocel/gocel/agent"
	"github.com/go-gocel/gocel/conversation"
	"github.com/go-gocel/gocel/event"
	"github.com/go-gocel/gocel/extension"
	"github.com/go-gocel/gocel/model"
	"github.com/go-gocel/gocel/window"
)

// observingModel 包装真实模型，记录每次 Generate 的消息数与系统提示词，
// 用来证明「压缩确实发生了」：摘要请求以 CompactionSystemPrompt 开头。
type observingModel struct {
	model.ChatModel
	mu    sync.Mutex
	calls []int // 每次 Generate 的消息数
	usage []int // 每次响应上报的 prompt tokens
	last  []*model.Message
}

func describe(msgs []*model.Message) string {
	var b strings.Builder
	for i, m := range msgs {
		c := m.Content
		if len(c) > 80 {
			c = c[:80] + "…"
		}
		fmt.Fprintf(&b, "\n    [%d] %s: %q", i, m.Role, c)
	}
	return b.String()
}

func (o *observingModel) Generate(ctx context.Context, msgs []*model.Message, opts ...model.GenOption) (*model.Message, *model.TokenUsage, error) {
	o.mu.Lock()
	o.calls = append(o.calls, len(msgs))
	o.mu.Unlock()
	o.mu.Lock()
	o.last = append([]*model.Message(nil), msgs...)
	o.mu.Unlock()
	msg, usage, err := o.ChatModel.Generate(ctx, msgs, opts...)
	if usage != nil {
		o.mu.Lock()
		o.usage = append(o.usage, usage.PromptTotal())
		o.mu.Unlock()
	}
	return msg, usage, err
}

// upper 是运行时通过 Apply 装进去的工具：把文本转大写。
type upper struct{}

func (upper) Name() string        { return "upper" }
func (upper) Description() string { return "Return the text in upper case." }
func (upper) Schema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"text": map[string]any{"type": "string"},
		},
		"required": []any{"text"},
	}
}
func (upper) Meta() extension.ToolMeta {
	return extension.ToolMeta{Kind: extension.ToolKindFunction, Source: extension.HostGo}
}
func (upper) Run(_ context.Context, _ extension.Run, argsJSON string) (string, error) {
	// 生产工具应解析 JSON；这里只演示运行时装载，取引号间的文本即可
	i, j := strings.Index(argsJSON, `"`), strings.LastIndex(argsJSON, `"`)
	if i < 0 || j <= i {
		return strings.ToUpper(argsJSON), nil
	}
	return strings.ToUpper(argsJSON[i+1 : j]), nil
}

// frameLog 记录事件流上看到的帧种类与数量。
type frameLog struct {
	mu     sync.Mutex
	counts map[string]int
	order  []string
}

func (l *frameLog) record(f *event.Frame) {
	l.mu.Lock()
	defer l.mu.Unlock()
	var kind string
	if f.Kind == event.FrameMark {
		kind = "mark:" + fmt.Sprint(f.Mark)
		if f.Notice != nil {
			kind += ":" + string(f.Notice.Kind)
		}
	} else {
		kind = "output:" + fmt.Sprint(f.Style)
	}
	l.counts[kind]++
	l.order = append(l.order, kind)
}

func main() {
	baseURL := os.Getenv("GOCEL_BASE_URL")
	modelName := os.Getenv("GOCEL_MODEL")
	apiKey := os.Getenv("GOCEL_API_KEY")
	if baseURL == "" || modelName == "" || apiKey == "" {
		log.Fatal("set GOCEL_BASE_URL, GOCEL_MODEL, GOCEL_API_KEY first")
	}
	ctx := context.Background()

	// 模型：真实窗口 1M，但我们用 WithConversation 把会话预算压到 1200 token，
	// 逼压缩发生。预算归 window，不归 agent；这里是把策略经 With 装进来。
	m, err := agent.OpenAI(agent.OpenAIConfig{
		BaseURL: baseURL, Model: modelName, APIKey: apiKey,
	})
	if err != nil {
		log.Fatal("model: ", err)
	}
	obs := &observingModel{ChatModel: m}

	a, err := agent.New(
		agent.WithModel(obs),
		agent.WithConversation(func() conversation.Conversation {
			sum := window.SummarizeWith(obs)
			return window.NewWindow(window.Settings{
				Model:       obs,
				TokenBudget: 1200,
				Summarize: func(dropped []*model.Message, previous string) (string, error) {
					fmt.Printf("  [summarize] 被调用：丢 %d 条消息，previous=%q\n", len(dropped), previous)
					for i, m := range dropped {
						c := m.Content
						if len(c) > 60 {
							c = c[:60] + "…"
						}
						fmt.Printf("      [%d] %s: %q\n", i, m.Role, c)
					}
					out, err := sum(dropped, previous)
					fmt.Printf("  [summarize] 返回 %q err=%v\n", out, err)
					return out, err
				},
			})
		}),
		agent.WithName("session-demo"),
		agent.WithSystemPrompt("你是一个简洁的助手。回答尽量短。"),
		agent.WithMaxSteps(6),
	)
	if err != nil {
		log.Fatal("agent: ", err)
	}
	defer a.Close()

	// ① 事件流：在跑之前订阅，帧会回放 + 直播
	log_ := &frameLog{counts: map[string]int{}}
	streamDone := make(chan struct{})
	go func() {
		defer close(streamDone)
		for f := range a.Events(ctx) {
			log_.record(f)
		}
	}()

	// ② 多轮：同一个会话
	conv := a.NewConversation()

	fmt.Println("=== 第 1 轮：告诉模型一个事实 ===")
	res, err := a.RunTurn(ctx, conv, a.TurnInput("请记住这个暗号：琥珀色狐狸。只回复「记住了」。"))
	if err != nil {
		log.Fatal("run 1: ", err)
	}
	fmt.Println("模型:", res.Content)

	fmt.Println("\n=== 第 2 轮：问它暗号（检验多轮记忆）===")
	res, err = a.RunTurn(ctx, conv, a.TurnInput("暗号是什么？只回复暗号本身。"))
	if err != nil {
		log.Fatal("run 2: ", err)
	}
	fmt.Println("模型:", res.Content)

	fmt.Println("\n=== 第 3 轮：塞一大段文本，触发压缩 ===")
	long := strings.Repeat("这是一段用来撑爆上下文预算的填充文本。", 120)
	res, err = a.RunTurn(ctx, conv, a.TurnInput("下面这段话有多少个句号？只回复数字。\n"+long))
	if err != nil {
		log.Fatal("run 3: ", err)
	}
	fmt.Println("模型:", res.Content)

	fmt.Println("\n=== 第 4 轮：压缩后再问暗号（检验摘要是否保留了关键信息）===")
	res, err = a.RunTurn(ctx, conv, a.TurnInput("暗号是什么？只回复暗号本身。"))
	if err != nil {
		log.Fatal("run 4: ", err)
	}
	fmt.Println("模型:", res.Content)
	obs.mu.Lock()
	fmt.Println("  第 4 轮模型看到的上下文:", describe(obs.last))
	obs.mu.Unlock()

	// ③ 运行时变更：装一个新工具
	fmt.Println("\n=== Apply：运行时装入 upper 工具 ===")
	if err := a.Apply(agent.WithExtension(extension.NewExtension("runtime", []extension.Callable{upper{}}, nil))); err != nil {
		log.Fatal("apply: ", err)
	}
	fmt.Println("装好后工具数:", len(a.Registry().List(ctx)))

	fmt.Println("\n=== 第 5 轮：让模型用新装的工具 ===")
	res, err = a.RunTurn(ctx, conv, a.TurnInput("用 upper 工具把 'runtime tools work' 转大写，只回复工具返回。"))
	if err != nil {
		log.Fatal("run 5: ", err)
	}
	fmt.Println("模型:", res.Content)

	// ④ 看事件流
	a.Channel().Close()
	<-streamDone
	fmt.Println("\n=== 事件流统计 ===")
	log_.mu.Lock()
	for k, v := range log_.counts {
		fmt.Printf("  %-28s %d\n", k, v)
	}
	fmt.Println("  前 12 帧:", log_.order[:min(12, len(log_.order))])
	log_.mu.Unlock()

	obs.mu.Lock()
	fmt.Println("\n=== 每次模型调用的上下文消息数（压缩会让这个数字突然变小）===")
	fmt.Println("  ", obs.calls)
	fmt.Println("=== 提供方上报的 prompt tokens（预算 1200）===")
	fmt.Println("  ", obs.usage)
	obs.mu.Unlock()

}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

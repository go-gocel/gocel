// examples/custom_policy/main.go —— 替换两个部分：自定义策略与自定义人工介入。
//
// 这个例子回答一个问题：「我不想用内置的 ReadOnly 和默认的审批流程，我想自己
// 裁决每一次调用、自己决定怎么问人」。你不需要学框架的任何内部细节——实现
// admission.Policy 和 hitl.InputResolver 两个接口，传给 agent.WithPolicy 和
// agent.WithInputResolver 即可。其余部分与 examples/agent_fs 相同。
//
// 运行方式：GOCEL_BASE_URL=... GOCEL_MODEL=... GOCEL_API_KEY=... go run ./examples/custom_policy
//
// 策略：读放行；写拒绝；执行命令 Ask——运行会停在 InputResolver 上，等人在
// stdin 输入 approve / reject。
package main

import (
	"context"
	"fmt"
	"log"
	"os"

	"github.com/go-gocel/gocel/admission"
	"github.com/go-gocel/gocel/agent"
	"github.com/go-gocel/gocel/event"
	"github.com/go-gocel/gocel/hitl"
	"github.com/go-gocel/gocel/workspace"
)

// auditPolicy 是一个自定义准入策略。
type auditPolicy struct{}

// Decide 实现 admission.Policy：内核在每次工具调用前问它一次。
func (auditPolicy) Decide(req admission.Request) admission.Decision {
	switch req.Effect {
	case admission.EffectRead:
		return admission.Decision{Kind: admission.Allow}
	case admission.EffectExec:
		// 命令执行要问人；Ask 会把运行停在 InputResolver 上
		return admission.Decision{Kind: admission.Ask, Reason: "命令需要人工确认: " + req.Tool}
	default:
		return admission.Decision{Kind: admission.Deny, Reason: "审计模式: 只读，不写入"}
	}
}

// Explain 是可选能力：agent 会把这句话渲染进模型上下文，让模型知道边界。
func (auditPolicy) Explain() string {
	return "审计模式：只读；执行命令需人工批准；禁止写入。"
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
	wd, _ := os.Getwd()
	ws, err := workspace.Open(wd)
	if err != nil {
		log.Fatal("workspace: ", err)
	}

	// 自定义输入解析器：进程内阻塞，把请求打印出来等人回答。
	// 这里用 stdin 模拟「人」；生产里换成你的 UI / 审批系统。
	resolver := hitl.InputResolverFunc(func(ctx context.Context, run hitl.Run, req event.PendingInput) (event.Inbound, error) {
		fmt.Printf("\n[需要人工确认] %s\n输入 approve / reject: ", req.Prompt)
		var ans string
		fmt.Scanln(&ans)
		return event.Inbound{Kind: event.InboundApproval, Content: ans}, nil
	})

	a, err := agent.New(
		agent.WithModel(m),
		agent.WithWorkspace(ws),
		agent.WithExtension(agent.FileSystem(), agent.Shell()),
		agent.WithPolicy(auditPolicy{}),   // ← 你的策略，不是内置的
		agent.WithInputResolver(resolver), // ← 你的人工介入，不是默认的
		agent.WithMaxSteps(8),
	)
	if err != nil {
		log.Fatal("agent: ", err)
	}
	defer a.Close()

	res, err := a.RunTurn(context.Background(), a.NewConversation(), a.TurnInput(
		"请用 terminal 工具执行 ls 命令，把原始输出告诉我。如果无法执行，说明原因"))
	if err != nil {
		log.Fatal("run: ", err)
	}
	fmt.Println("=== 回答 ===")
	fmt.Println(res.Content)
	fmt.Println("=== 终止原因 ===", res.Reason)
}

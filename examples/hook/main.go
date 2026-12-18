// examples/hook/main.go —— 用 Go 写一个只占钩子位置的扩展，观察每一次调用。
//
// 这个例子回答一个问题：「我想在每次工具调用前后做点事，但不想改工具」。答案是
// Interceptor：它包裹一次 Call，可在 next 前读/改 Call、在 next 后读/改结果，
// 也可不调 next 直接中止。一个扩展可以只有钩子、没有工具。
//
// 这里的 auditHook 把每次工具调用的名字、参数、耗时、结果长度打印到 stdout，
// 然后原样放行。它和内置的文件工具一起装进同一个 agent。
//
// 运行方式：GOCEL_BASE_URL=... GOCEL_MODEL=... GOCEL_API_KEY=... go run ./examples/hook
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/go-gocel/gocel/agent"
	"github.com/go-gocel/gocel/extension"
	"github.com/go-gocel/gocel/workspace"
)

// auditExtension 只占钩子位置：Callables 为空，Attach 注册一个拦截器。
type auditExtension struct{}

func (auditExtension) Name() string                    { return "audit" }
func (auditExtension) Callables() []extension.Callable { return nil }
func (auditExtension) Release() error                  { return nil }

// Attach 在安装时拿到家（Home），把拦截器注册到 Registrar，返回摘除函数。
func (auditExtension) Attach(h extension.Home) func() {
	return h.Registrar.OnInterceptor(auditInterceptor)
}

// auditInterceptor 是一个透传拦截器：记录，然后调用 next，不改变任何东西。
func auditInterceptor(ctx context.Context, run extension.Run, call *extension.Call, next extension.Next) (*extension.CallResult, error) {
	if call.Kind != extension.CallKindTool {
		// 模型调用也是 Call；这里只审计工具调用
		return next(ctx, call)
	}
	start := time.Now()
	fmt.Printf("  [audit] → %s %s\n", call.Name, call.Args)
	res, err := next(ctx, call)
	if err != nil {
		fmt.Printf("  [audit] ← %s 失败 (%s): %v\n", call.Name, time.Since(start).Round(time.Millisecond), err)
		return res, err
	}
	fmt.Printf("  [audit] ← %s 返回 %d 字符 (%s)\n", call.Name, len(res.Content), time.Since(start).Round(time.Millisecond))
	return res, nil
}

func main() {
	baseURL := os.Getenv("GOCEL_BASE_URL")
	modelName := os.Getenv("GOCEL_MODEL")
	apiKey := os.Getenv("GOCEL_API_KEY")
	if baseURL == "" || modelName == "" || apiKey == "" {
		log.Fatal("set GOCEL_BASE_URL, GOCEL_MODEL, GOCEL_API_KEY first")
	}
	wd, _ := os.Getwd()
	ws, err := workspace.Open(wd)
	if err != nil {
		log.Fatal("workspace: ", err)
	}

	m, err := agent.OpenAI(agent.OpenAIConfig{BaseURL: baseURL, Model: modelName, APIKey: apiKey})
	if err != nil {
		log.Fatal("model: ", err)
	}
	a, err := agent.New(
		agent.WithModel(m),
		agent.WithWorkspace(ws),
		// 一个扩展装工具，另一个装钩子；两者是同一个概念的两个位置
		agent.WithExtension(agent.FileSystem(), auditExtension{}),
		agent.WithMaxSteps(8),
	)
	if err != nil {
		log.Fatal("agent: ", err)
	}
	defer a.Close()

	res, err := a.RunTurn(context.Background(), a.NewConversation(), a.TurnInput(
		"读取 go.mod 文件，告诉我模块名和 Go 版本。"))
	if err != nil {
		log.Fatal("run: ", err)
	}
	fmt.Println("\n=== 模型回答 ===")
	fmt.Println(res.Content)
}

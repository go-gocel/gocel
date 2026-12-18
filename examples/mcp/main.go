// examples/mcp/main.go —— 把一个真实的 MCP 服务器编译成扩展，让模型调用它的工具。
//
// MCP（Model Context Protocol）是工具生态的通用协议：任何 MCP 服务器，不论用什么
// 语言写、跑在哪，都能被 gocel 当作一个扩展装进来。这个例子启动 examples/mcp/server.py
// 作为子进程（stdio 传输），经 agent.MCP 编译成 extension.Extension，然后用真实
// 模型调用它的 upper 工具。
//
// 运行方式：GOCEL_BASE_URL=... GOCEL_MODEL=... GOCEL_API_KEY=... go run ./examples/mcp
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"github.com/go-gocel/gocel/agent"
)

func main() {
	baseURL := os.Getenv("GOCEL_BASE_URL")
	modelName := os.Getenv("GOCEL_MODEL")
	apiKey := os.Getenv("GOCEL_API_KEY")
	if baseURL == "" || modelName == "" || apiKey == "" {
		log.Fatal("set GOCEL_BASE_URL, GOCEL_MODEL, GOCEL_API_KEY first")
	}
	ctx := context.Background()

	// server.py 在本文件旁边；go run 的工作目录是模块根
	server, err := filepath.Abs(filepath.Join("examples", "mcp", "server.py"))
	if err != nil {
		log.Fatal(err)
	}

	// Effects 声明这个服务器物理上能产生哪些作用。upper 是纯计算，不读不写——
	// 声明为空意味着「不提供任何作用」，但纯计算工具不需要作用，策略只对有
	// 作用的调用裁决。这里不声明任何 effect。
	mcpExt, err := agent.MCP(ctx, agent.MCPSpec{
		Name:    "example",
		Command: "python3",
		Args:    []string{server},
	})
	if err != nil {
		log.Fatal("mcp: ", err)
	}
	fmt.Println("mcp 扩展工具:")
	for _, c := range mcpExt.Callables() {
		fmt.Printf("  %-30s %s\n", c.Name(), c.Description())
	}

	m, err := agent.OpenAI(agent.OpenAIConfig{BaseURL: baseURL, Model: modelName, APIKey: apiKey})
	if err != nil {
		log.Fatal("model: ", err)
	}
	a, err := agent.New(
		agent.WithModel(m),
		agent.WithExtension(mcpExt),
		agent.WithMaxSteps(8),
	)
	if err != nil {
		log.Fatal("agent: ", err)
	}
	defer a.Close()

	res, err := a.RunTurn(ctx, a.NewConversation(), a.TurnInput(
		"调用 MCP 的 upper 工具，把 'hello from gocel' 转成大写，把工具的原始返回原样贴给我。"))
	if err != nil {
		log.Fatal("run: ", err)
	}
	fmt.Println("\n=== 模型回答 ===")
	fmt.Println(res.Content)
	fmt.Println("=== 终止原因 ===", res.Reason)
}

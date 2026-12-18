// examples/agent_fs.go —— 一个可运行的完整 agent：真实模型 + 内置工具 + 沙箱 + 只读策略。
//
// 运行方式：
//
//	GOCEL_BASE_URL=http://10.0.0.3:21081/v1 \
//	GOCEL_MODEL=scnettokenplan/DeepSeek-V4.1-Flash \
//	GOCEL_API_KEY=<token> \
//	go run ./examples/agent_fs
//
// 这个例子回答一个问题：「用 gocel 的最小路径跑起来长什么样」。它不写任何
// 自定义实现，全部用框架内置的默认值；每个 With* 都能换成你自己的类型。
package main

import (
	"context"
	"fmt"
	"log"
	"os"

	"github.com/go-gocel/gocel/admission"
	"github.com/go-gocel/gocel/agent"
	"github.com/go-gocel/gocel/workspace"
)

func main() {
	baseURL := os.Getenv("GOCEL_BASE_URL")
	modelName := os.Getenv("GOCEL_MODEL")
	apiKey := os.Getenv("GOCEL_API_KEY")
	if baseURL == "" || modelName == "" || apiKey == "" {
		log.Fatal("set GOCEL_BASE_URL, GOCEL_MODEL, GOCEL_API_KEY first")
	}

	// 1. 模型：OpenAI 方言（scnet / deepseek / kimi 都走这条兼容路径）
	m, err := agent.OpenAI(agent.OpenAIConfig{
		BaseURL: baseURL,
		Model:   modelName,
		APIKey:  apiKey,
	})
	if err != nil {
		log.Fatal("model: ", err)
	}

	// 2. 沙箱：只允许在本目录（含 examples）下读写
	wd, _ := os.Getwd()
	ws, err := workspace.Open(wd)
	if err != nil {
		log.Fatal("workspace: ", err)
	}

	// 3. 组装：只有 WithModel 必填；工具、策略、沙箱都是可替换的默认值
	a, err := agent.New(
		agent.WithModel(m),
		agent.WithWorkspace(ws),
		agent.WithExtension(agent.FileSystem()), // read/write/edit/grep/find 五个工具
		agent.WithPolicy(admission.ReadOnly{}),  // 只读：禁止写与执行
		agent.WithMaxSteps(8),                   // 步数预算，防失控
	)
	if err != nil {
		log.Fatal("agent: ", err)
	}
	defer a.Close()

	// 4. 跑一轮：让模型列出 examples/ 下的文件
	conv := a.NewConversation()
	res, err := a.RunTurn(context.Background(), conv, a.TurnInput(
		"列出 "+wd+"/examples 目录下所有文件，说明各自的作用"))
	if err != nil {
		log.Fatal("run: ", err)
	}
	fmt.Println("=== 回答 ===")
	fmt.Println(res.Content)
	fmt.Println("=== 终止原因 ===", res.Reason)
	fmt.Println("=== 本轮消息数 ===", len(res.Messages))
}

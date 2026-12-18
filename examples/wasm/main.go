// examples/wasm/main.go —— 把一个 WebAssembly 模块编译成扩展，让模型调用它。
//
// WASM 是沙箱最严的宿主：模块在 wazero 解释的线性内存里运行，碰不到文件、网络、
// 进程——除非宿主显式给它导入函数。这个例子装一个最小的 guest 模块
// （examples/wasm/echo.wasm，67 字节，手工按 gocel guest ABI 汇编），它实现
// invoke：把参数原样拷到结果区。
//
// gocel guest ABI：模块导出 memory 与
//
//	invoke(argsPtr i32, argsLen i32, resultPtr i32, resultCap i32) -> resultLen i32
//
// 宿主把参数 JSON 写到 argsPtr，调用后从 resultPtr 读 resultLen 字节作为结果。
// 导出 on_event(e i32, len i32, ptr i32, cap i32) -> len i32 则同时占据钩子位置。
//
// 运行方式：GOCEL_BASE_URL=... GOCEL_MODEL=... GOCEL_API_KEY=... go run ./examples/wasm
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

	module, err := os.ReadFile(filepath.Join("examples", "wasm", "echo.wasm"))
	if err != nil {
		log.Fatal(err)
	}
	wasmExt, err := agent.WASM(ctx, module)
	if err != nil {
		log.Fatal("wasm: ", err)
	}
	fmt.Println("wasm 扩展工具:")
	for _, c := range wasmExt.Callables() {
		fmt.Printf("  %-20s %s\n", c.Name(), c.Description())
	}

	m, err := agent.OpenAI(agent.OpenAIConfig{BaseURL: baseURL, Model: modelName, APIKey: apiKey})
	if err != nil {
		log.Fatal("model: ", err)
	}
	a, err := agent.New(
		agent.WithModel(m),
		agent.WithExtension(wasmExt),
		agent.WithMaxSteps(8),
	)
	if err != nil {
		log.Fatal("agent: ", err)
	}
	defer a.Close()

	res, err := a.RunTurn(ctx, a.NewConversation(), a.TurnInput(
		"调用 WASM 的工具，参数 name 填 gocel，args 填 anything；然后把工具的原始返回原样贴给我，并解释它说明了什么。"))
	if err != nil {
		log.Fatal("run: ", err)
	}
	fmt.Println("\n=== 模型回答 ===")
	fmt.Println(res.Content)
	fmt.Println("=== 终止原因 ===", res.Reason)
}

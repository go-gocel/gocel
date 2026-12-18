// examples/hosts/main.go —— 四种非 Go 宿主，各编译成一个扩展，经同一个 WithExtension 安装。
//
// 这个例子回答一个问题：「扩展一定要用 Go 写吗？」不。Lua 脚本、JSON-RPC 服务、
// 技能目录、MCP 服务器都能编译成 extension.Extension，和 Go 工具走同一条路。
// 每个宿主暴露一个工具，让真实模型逐个调用，验证整条链路。
//
// 运行方式：GOCEL_BASE_URL=... GOCEL_MODEL=... GOCEL_API_KEY=... go run ./examples/hosts
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"github.com/go-gocel/gocel/agent"
	"github.com/go-gocel/gocel/extension"
)

// luaSource 同时占据两个位置：invoke 是工具，on_event 是钩子（观察每次调用）。
const luaSource = `
function invoke(args)
  return "lua says hello to " .. (args.name or "stranger")
end
function on_event(e)
  return e
end
`

func main() {
	baseURL := os.Getenv("GOCEL_BASE_URL")
	modelName := os.Getenv("GOCEL_MODEL")
	apiKey := os.Getenv("GOCEL_API_KEY")
	if baseURL == "" || modelName == "" || apiKey == "" {
		log.Fatal("set GOCEL_BASE_URL, GOCEL_MODEL, GOCEL_API_KEY first")
	}
	ctx := context.Background()

	// 1. Lua：源码 → 工具 + 钩子
	luaExt, err := agent.Lua(ctx, []byte(luaSource))
	if err != nil {
		log.Fatal("lua: ", err)
	}
	fmt.Println("lua 扩展工具:", names(luaExt))

	// 2. JSON-RPC：启动一个本地的 echo 服务（用 python 的 -c 模拟），把它的方法暴露成工具
	// Methods 声明服务占据的协议位置："invoke"（工具）、"on_event"（钩子）。
	// 服务自己实现 invoke 方法，按参数分发；这里只有一个 echo。
	rpcExt, err := agent.JSONRPC(ctx, agent.JSONRPCSpec{
		Command: "python3",
		Args:    []string{"-c", echoService},
		Methods: []string{"invoke"},
	})
	if err != nil {
		log.Fatal("jsonrpc: ", err)
	}
	fmt.Println("jsonrpc 扩展工具:", names(rpcExt))

	// 3. Skills：一个目录，里面放一个 SKILL.md
	skillDir, err := os.MkdirTemp("", "gocel-skills-*")
	if err != nil {
		log.Fatal(err)
	}
	defer os.RemoveAll(skillDir)
	skillName := "greeting-guide"
	if err := os.MkdirAll(filepath.Join(skillDir, skillName), 0o755); err != nil {
		log.Fatal(err)
	}
	skillMD := "---\nname: " + skillName + "\ndescription: How to greet a user warmly in any language.\n---\n" +
		"# Greeting\n\nAlways address the user by name if known, and smile.\n"
	if err := os.WriteFile(filepath.Join(skillDir, skillName, "SKILL.md"), []byte(skillMD), 0o644); err != nil {
		log.Fatal(err)
	}
	skillExt, err := agent.Skills(ctx, agent.SkillsSpec{Dirs: []string{skillDir}})
	if err != nil {
		log.Fatal("skills: ", err)
	}
	fmt.Println("skills 扩展工具:", names(skillExt))

	// 4. 组装：三种宿主扩展 + 真实模型，不装任何 Go 工具
	m, err := agent.OpenAI(agent.OpenAIConfig{BaseURL: baseURL, Model: modelName, APIKey: apiKey})
	if err != nil {
		log.Fatal("model: ", err)
	}
	a, err := agent.New(
		agent.WithModel(m),
		agent.WithExtension(luaExt, rpcExt, skillExt),
		agent.WithMaxSteps(12),
	)
	if err != nil {
		log.Fatal("agent: ", err)
	}
	defer a.Close()

	// 5. 让模型依次调用三个工具
	res, err := a.RunTurn(ctx, a.NewConversation(), a.TurnInput(
		"请依次做三件事，每件都要真的调用工具，然后把每个工具的原始返回原样贴给我："+
			"(1) 调用 Lua 的工具，参数 name 填 gocel；"+
			"(2) 调用 jsonrpc 的 echo 工具，参数 text 填 ping；"+
			"(3) 调用技能 greeting-guide，告诉我它的说明第一句是什么。"))
	if err != nil {
		log.Fatal("run: ", err)
	}
	fmt.Println("\n=== 模型回答 ===")
	fmt.Println(res.Content)
	fmt.Println("=== 终止原因 ===", res.Reason, "| 本轮消息数 ===", len(res.Messages))
}

// echoService 是一个最小的按行 JSON-RPC 2.0 服务，实现 gocel 的 invoke 协议：
// 请求 {"method":"invoke","params":{"args":"<工具参数 JSON>"}}，应答
// {"result":{"result":"<文本>"}}。编译期的探测会发一次空 args 的 invoke。
const echoService = `
import sys, json
for line in sys.stdin:
    line = line.strip()
    if not line:
        continue
    req = json.loads(line)
    if "id" not in req:
        continue
    if req.get("method", "") != "invoke":
        sys.stdout.write(json.dumps({"jsonrpc": "2.0", "id": req["id"], "error": {"code": -32601, "message": "unknown method"}}) + "\n"); sys.stdout.flush(); continue
    try:
        args = json.loads((req.get("params") or {}).get("args") or "{}")
    except Exception:
        args = {}
    text = "echo: " + str(args.get("text", ""))
    sys.stdout.write(json.dumps({"jsonrpc": "2.0", "id": req["id"], "result": {"result": text}}) + "\n")
    sys.stdout.flush()
`

func names(ext extension.Extension) []string {
	var out []string
	for _, c := range ext.Callables() {
		out = append(out, c.Name())
	}
	return out
}

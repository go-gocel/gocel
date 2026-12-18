// Package agent 把配置变成一个可运行的 agent。它是唯一的组装入口：持有会话级
// 机制（内核、可调用集、钩子集合、共享状态、通道），每轮构造 per-run 的运行环境
// 与执行面，交给内核驱动。
//
// # 它是什么
//
// 装配根。消费者只 import 本包与各契约包即可完成组装：框架不替调用方决定装
// 什么，运行的就是在这里 import 并命名的东西。
//
// # 在项目中的位置
//
// 顶层。依赖各公开契约包（model、tools、extension、hitl、conversation、result、
// admission、workspace、event、channel）与 internal 下的机制实现。internal 的实现
// 包为实现契约可以 import 本包的类型，但不得引用 New、*Agent、Option 与 With*。
//
// # 开放的 API
//
//	New(opts ...Option) (*Agent, error)    装配；只有 WithModel 必填
//	Option / With*                         配置：WithName、WithModel、WithExtension、
//	                                       WithWorkspace、WithPolicy、WithSystemPrompt、
//	                                       WithMaxSteps、WithEnvironment、WithInputResolver
//	Agent.Apply(opts ...Option) error      对运行中的 agent 追加变更；下一轮生效
//	Agent.RunTurn(ctx, conv, input)        跑一轮，返回 result.Result
//	Agent.NewConversation / TurnInput      一轮的会话与输入
//	Agent.Events(ctx)                      事件帧流
//	Agent.Channel()                        事件与输入通道（注入人工回复用）
//	Agent.Registry()                       可调用集（运行时增删工具用）
//	Agent.Extension() / Callables()        把 agent 自身暴露为一个工具
//	Agent.Close() error                    释放全部扩展
//
//	OpenAI / Anthropic / Gemini            内置模型方言的工厂，返回 model.ChatModel
//	FileSystem() / Shell(opts...)          内置工具集的工厂，返回 extension.Extension
//
// # 怎么用
//
//	m, _ := agent.OpenAI(agent.OpenAIConfig{BaseURL: base, Model: "gpt-4o", APIKey: key})
//	a, _ := agent.New(
//	    agent.WithModel(m),                        // 或任何 model.ChatModel
//	    agent.WithExtension(agent.FileSystem()),   // 或任何 extension.Extension
//	    agent.WithPolicy(admission.ReadOnly{}),    // 或任何 admission.Policy
//	)
//	defer a.Close()
//	res, _ := a.RunTurn(ctx, a.NewConversation(), a.TurnInput("你好"))
//
// 每个 With* 都收一个公开接口：用框架内置的实现，或传入自己的实现整体替换。
package agent

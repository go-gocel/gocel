// Package agent 把配置变成一个可运行的 agent：它是全部功能模块的汇合点，也是唯一
// 横跨它们的地方。
//
// # 它是什么
//
// 装配根。持有会话级机制（内核、可调用集、钩子集合、共享状态、通道），每次运行
// 构造 per-run 的运行环境与执行面，交给内核驱动。
//
// # 在项目中的位置
//
// 顶层。依赖 loop（内核）、turn（一轮）、model、tools、extension/contract、
// extension/set、admission、input、workspace，以及 bundle（默认工具箱）。本包即对外
// 装配入口；任何模块都不得 import 本包。
//
// # 开放的 API
//
//	New(opts ...Option) (*Agent, error)   装配；只有 WithModel 必填，无扩展时装默认工具箱
//	Option / With*                        配置：WithName、WithModel、With（扩展）、
//	                                      WithWorkspace、WithPolicy、WithSystemPrompt、
//	                                      WithMaxSteps、WithEnvironment、WithInputResolver
//	Agent.RunTurn(ctx, conv, input)       跑一轮，返回 session.Result
//	Agent.NewConversation / Registry / Registrar / Channel   交给使用方的把手
//	Agent.Events / Seq / TurnInput        turn.Run 所需的形状：帧流、水位、一轮输入
//	Agent.Extension / Callables           把 agent 自身暴露为一个工具（供别的 agent 调用）
//	Agent.Close                           释放全部扩展
//
// # 怎么用
//
//	a, _ := agent.New(agent.WithModel(m), agent.WithPolicy(p))
//	res, _ := a.RunTurn(ctx, a.NewConversation(), a.TurnInput("你好"))
//
// 订阅事件用 a.Channel() 或 a.Events()；装扩展用 agent.With(ext…)。
package agent

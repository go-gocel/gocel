// Package react is the ReAct loop: it decides when to think, when to call
// tools, and when to think again, until the model answers without tool calls
// or the step budget is spent.
//
// # 它是什么
//
// ReAct 循环：决定何时思考、何时调工具、何时再思考，直到模型不再调用工具直接作答，
// 或步数预算耗尽。默认没有预算。
//
// # 在项目中的位置
//
// loop 的子包。它只消费 ports.Ports（模型与工具的执行面），由装配者注入实现；它自己
// 不认识任何执行细节。向下依赖 runctx（运行环境）、conversation（会话历史）、
// event、model、session、input。
//
// # 开放的 API
//
//	Kernel / KernelInput   一次运行的入口：会话、本轮输入、步数预算、流式开关
//	AgentInput             一轮的用户输入（消息、系统提示、预算、流式）
//	NewReact / WithMaxSteps  构造循环；无预算为默认
//
// # 怎么用
//
// 装配者构造 NewReact()，每次运行传入 RunContext、Ports 与 KernelInput，得到
// session.Result。循环拥有本次运行的会话：每条产出都追加进会话，再从会话读取
// 有界上下文；它从不从自己的输出反推状态。
package react

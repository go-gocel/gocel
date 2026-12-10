// Package exec 是执行层：调模型、跑工具，并在每次工具调用前强制准入。它实现
// ports.Ports，由装配者注入给循环。
//
// # 它是什么
//
// 模型调用（同步/流式）、工具派发（并发、超时、panic 降级）、步骤生命周期、以及
// 策略的强制（Admit）。循环只决定"何时"，这里决定"怎么做"。
//
// # 在项目中的位置
//
// loop 的子包。依赖 ports（它实现的契约）、runctx、hooks、state、registry、step、
// model、tools、admission、input、event、channel、workspace。不 import react。
//
// # 开放的 API
//
//	Executor / NewExecutor(model, registry, opts ...ExecutorOption)   执行器
//	ExecutorOption / WithHooks / WithAgentName / WithStateManager     构造选项
//	Executor 实现 ports.Ports：CallModel、CallModelStream、ExecTools、CountTokens、
//	ListTools、State、RunStep
//	NewSampler(model, hooks) tools.Sampler   运行内协作者使用的模型调用能力
//	Admit(ctx, runCtx, policy, provided, required, req)   准入：按工具声明的每个副作用
//	                                               各裁决一次；拒绝返回 *NotAuthorizedError
//	NotAuthorizedError / RequestOf / ApprovalKind / ApprovalModifiedArgs   准入的词汇
//
// # 怎么用
//
// 由 loop.Assemble 构造并注入 react；使用方不直接构造。
package exec

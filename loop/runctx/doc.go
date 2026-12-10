// Package runctx 是 per-run 环境：一次运行的身份、资源与能力，显式传递，绝不藏在
// context.Context 里。
//
// # 它是什么
//
// 内核视角的运行环境契约（RunContext）及其实现。它是扩展、工具与宿主看到的运行的
// 完整形态；能力只看见其中一部分（tools.Run、input.Run）。
//
// # 在项目中的位置
//
// loop 的子包。依赖 channel、event、input、admission、model、session、tools、
// workspace、loop/state。被 react、exec、hooks 使用。
//
// # 开放的 API
//
//	RunContext                 契约：Invocation、SessionID、RunPath、Workspace、State、
//	                           Channel、Environment、Policy、Sampler、Emit、Phase、
//	                           SetPhase、Pending、RequestInput
//	NewRunContext(sessionID, invocation, runPath, ws, state, ch, environment, opts) RunContext
//	RunContextOption / WithPolicy / WithSampler / WithInputResolver
//	WithCall(runCtx, id, name) RunContext   一次工具调用范围内的副本（Emit 盖上调用身份）
//	Phase / PhaseRunning / PhaseAwaitingInput
//
// 编译期保证：RunContext 满足 tools.Run 与 input.Run。
//
// # 怎么用
//
// 由 loop.Assemble 构造并交给 Kernel；扩展只读，不构造。
package runctx

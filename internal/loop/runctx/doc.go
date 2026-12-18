// Package runctx 是 per-run 环境：一次运行的身份、资源与能力，显式传递，绝不藏在
// context.Context 里。
//
// # 它是什么
//
// 内核视角的运行环境契约（RunContext）及其实现。它是扩展、工具与宿主看到的运行的
// 完整形态；能力只看见其中一部分（extension.Run、hitl.Run）。
//
// # 在项目中的位置
//
// loop 的子包。依赖 channel、event、admission、model、session、tools、
// workspace、loop/state、hitl。被 react、exec、hooks 使用。人工介入契约在公开包
// hitl（InputResolver、Run、进程内默认策略）；本包只持有配置进来的策略，不安装
// 默认——无策略时 RequestInput 以 hitl.ErrInputUnavailable fail-closed。
//
// # 开放的 API
//
//	RunContext                 契约：Invocation、SessionID、RunPath、Workspace、State、
//	                           Channel、Environment、Policy、Sampler、Emit、Phase、
//	                           SetPhase、Pending、RequestInput
//	Params                     构建参数：SessionID、Invocation、RunPath、Workspace、State、
//	                           Channel、Environment，各落在同名访问器上
//	NewRunContext(Params, opts) RunContext
//	RunContextOption / WithPolicy / WithSampler / WithInputResolver
//	WithCall(runCtx, id, name) RunContext   一次工具调用范围内的副本（Emit 盖上调用身份）
//	Phase / PhaseRunning / PhaseAwaitingInput
//
// 编译期保证：RunContext 满足 extension.Run 与 hitl.Run。
//
// # 怎么用
//
// 由装配根（agent）构造并交给 Kernel；扩展只读，不构造。
package runctx

// Package contract is the L1 port surface: the interfaces, value types and
// pure functions every other layer programs against. It holds no logic and no
// implementation — a declaration here is a promise, never a behaviour.
//
// Layer: L1 (contract). Sits directly above protocol and workspace.
//
// Open surface: RunContext, Ports, ModelExecutor, Callable, Registry,
// RegistryReader, Channel, StateManager, Registrar, Interceptor, Policy,
// Sampler, InputResolver, Wiring, Extension, CallableSink, StopError and the
// shared helpers (Authorize, Capture, DispatchCall, Tighten, EffectiveEffects,
// ProvidedEffects, FromInfo, FromCallables, NormalizeToolCall, Describe,
// NewExtension, InProcessResolver, Escalate), plus the Kernel contract
// (Kernel, KernelFunc, KernelInput) and Conversation.
//
// May depend on: protocol, workspace.
//
// Must not: import assembly, internal/*, or ext/* — the dependency direction
// points down, never sideways or up. Must not hold implementation state.
//
// Status: authoritative. This package holds the single definition of every
// L1 contract, including Kernel and Conversation (formerly in engine). The
// forwarding alias packages were deleted; internal/* and ext/* import contract
// directly.
//
// 包 contract 是 L1 端口面：其余各层编程所依据的接口、值类型与纯函数。它不含
// 逻辑、不含实现——此处的声明是承诺，绝非行为。
//
// 层：L1（契约），直接位于 protocol 与 workspace 之上。
//
// 开放能力：RunContext、Ports、ModelExecutor、Callable、Registry、
// RegistryReader、Channel、StateManager、Registrar、Interceptor、Policy、
// Sampler、InputResolver、Wiring、Extension、CallableSink、StopError 以及共享
// 辅助函数（Authorize、Capture、DispatchCall、Tighten、EffectiveEffects、
// ProvidedEffects、FromInfo、FromCallables、NormalizeToolCall）。
//
// 允许依赖：protocol、workspace。
//
// 禁止：import assembly、internal/* 或 ext/*——依赖方向只向下，绝不横向或向上。
// 禁止持有实现状态。
//
// 状态：权威。本包持有全部 L1 契约的唯一一种定义，含 Kernel 与 Conversation
// （原在 engine）。转发别名包已删除；internal/* 与 ext/* 直接 import contract。
package contract

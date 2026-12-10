// Package abi defines the host-agnostic extension contracts.
//
// Every external extension — a WebAssembly module, a Lua script, a JS
// program, or a remote JSON-RPC/RPC service — is reduced to one of two
// minimal shapes before it reaches the kernel:
//
//   - ExtCallable + ExtInvoker: a callable tool (the callable position).
//   - ExtHooks + ExtEvent: a module subscribing to lifecycle events (the
//     interceptor position).
//
// The kernel knows nothing about the host. It only ever sees runtime.Callable
// values (produced by AdaptCallable) and module bridges (produced by AdaptHooks)
// that register on the runtime's hook registrar. A host adapter's entire job is
// to implement the single executable call —
// ExtInvoker.Invoke for tools, ExtHooks.OnEvent for modules — and the rest
// (name, schema, effects) is pure data carried by ExtCallable/ExtEvent.
//
// 包 abi 定义宿主无关的扩展契约。
//
// 每个外部扩展——WebAssembly 模块、Lua 脚本、JS 程序、远程 JSON-RPC/RPC
// 服务——在抵达内核前都被归约为两种最小形态之一：
//
//   - ExtCallable + ExtInvoker：可调用工具（可调用位置）。
//   - ExtHooks + ExtEvent：订阅生命周期事件的模块（拦截器位置）。
//
// 内核对宿主一无所知，它只见到 AdaptCallable 产出的 runtime.Callable 值与
// AdaptHooks 产出、注册到 runtime 钩子注册器上的模块桥。宿主适配器的全部工作
// 就是实现唯一可执行调用——工具的 ExtInvoker.Invoke、模块的
// ExtHooks.OnEvent——其余（名称、
// schema、副作用）是 ExtCallable/ExtEvent 携带的纯数据。
//
// Hooks ABI — the interceptor position: external languages can subscribe
// to lifecycle events, not only expose tools.
//
// The kernel's hook types are strong-typed Go function values that no external
// language can implement (lua/js/wasm cannot hold a Go closure). The module ABI
// therefore splits by nature: OBSERVATION rides the event
// stream — the module sees Frames — while REWRITE/BLOCK rides the single
// Interceptor. The host adapter implements that interceptor on the module's
// behalf and calls OnEvent at the wrap point, because only Go can call `next`.
// External modules never implement middleware; they observe frames and return
// rewritten or blocking events through OnEvent.
//
// Message rewrites and every call-related event
// (model_call/model_result/tool_call/tool_result) ride the single interceptor,
// while the pure-observation lifecycle events
// (agent_start/agent_end/step_start/step_end) ride the frame stream.
//
// # Observation, blocking, and write-back
//
// Every event can be observed, and any event can be blocked by returning a
// non-nil OnEvent error. A subset of events additionally supports WRITE-BACK:
// when the module returns an event of the same Type with a payload carrying a
// writable field, that field is applied to the Go hook info before the kernel
// reads it — the equivalent of a Go hook mutating `*info`. Two rules keep the
// contract honest (least astonishment):
//
//   - A returned event whose Type is non-empty and different from the one
//     received is NOT a rewrite; its payload is ignored (the module is not
//     editing this event).
//   - Writable fields are presence-based: an absent key (or null) leaves the
//     info field unchanged. A present key with the wrong type fails closed
//     (blocks the operation) rather than being silently dropped.
//
// Writable fields per event (everything else is read-only observation):
//
//	event          writable payload keys   effect
//	──────────────────────────────────────────────────────────────
//	messages       messages                replace the built message list
//	model_call     messages                replace the prompt sent to the model
//	model_result   response, usage         replace the model's response/usage
//	tool_call      args                    rewrite arguments before execution
//	tool_result    result                  rewrite the tool output
//
// agent_start / agent_end / step_start / step_end / decision are pure
// observation on the frame stream: a returned event is ignored — there is
// no blocking or write-back for lifecycle frames, and the verdict is owned by
// the deciding module.
//
// One reserved key is a CONTROL signal, not a write-back: returning `stop` with
// a reason string on any call-related event asks the kernel to end the run
// orderly — terminal reason aborted, the reason carried to the caller, and the
// trace produced so far kept. It is how a module halts a run it cannot
// otherwise stop (it holds no View, so it cannot cancel); it grants no
// authority beyond the block an error already has, only a distinct intent.
//
// 模块 ABI —— 拦截器位置：外部语言不仅能暴露工具，还能订阅生命周期事件。
//
// 内核的钩子类型是强类型 Go 函数值，外部语言（lua/js/wasm）无法实现（无法持有
// Go 闭包）。故模块 ABI 按性质拆分：观察走事件流——模块见
// Frame——改写/阻断走唯一 Interceptor。宿主适配器代模块实现该拦截器，
// 在包裹点调用 OnEvent，因为只有 Go 能调用 `next`。外部模块从不实现中间件；
// 它们观察帧，并让 OnEvent 返回改写或阻断。
//
// messages 改写与全部调用相关事件（model_call/model_result/tool_call/
// tool_result）走唯一拦截器，纯观察生命周期事件（agent_start/agent_end/
// step_start/step_end）走帧流。
//
// # 观测、阻断与写回
//
// 每个事件都可观测，任何事件都可用非 nil 的 OnEvent error 阻断。部分事件额外
// 支持写回：当模块返回同 Type、且载荷携带可写字段的事件时，该字段在内核读取
// 前写回 Go 钩子 info——等价于 Go 钩子修改 `*info`。两条规则保证契约诚实
// （最小惊奇）：
//
//   - 返回事件的 Type 非空且与收到的不一致时，不算改写，载荷被忽略
//     （模块并非在编辑本事件）。
//   - 可写字段按「存在即写」：字段缺失（或为 null）则 info 字段不变；字段存在
//     但类型错误则 fail-closed（阻断操作），而非静默丢弃。
//
// 各事件的可写字段（其余一律只读观测）：
//
//	事件            可写载荷键             效果
//	──────────────────────────────────────────────────────────────
//	messages       messages               替换已构建的消息列表
//	model_call     messages               替换发给模型的消息
//	model_result   response, usage        替换模型的响应/用量
//	tool_call      args                   执行前改写参数
//	tool_result    result                 改写工具输出
//
// agent_start / agent_end / step_start / step_end / decision 是帧流上的纯观测：
// 返回的事件被忽略——生命周期帧不支持阻断或写回，裁决由作出决策的模块
// 拥有。
//
// 一个保留键是控制信号而非写回：在与调用相关的事件上返回带原因字符串的 `stop`
// 请求内核有序结束运行——终态原因为 aborted，原因传给调用方，迄今产出的轨迹保留。
// 这是模块停止它无法以其他方式停止的运行的方式（它不持 View，故不能取消）；它
// 不授予超出 error 已有的阻断权限，只是意图更明确。
package abi

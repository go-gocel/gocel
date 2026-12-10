// Package loop is the run kernel: the ReAct loop and the session mechanisms it
// drives (channel wiring, conversation, registry, hooks, shared state, the
// per-run environment, model calls, tool dispatch).
//
// # 它是什么
//
// 运行内核：ReAct 循环，以及循环驱动的一切会话机制——通道接线、会话历史、
// 可调用集、拦截器、共享状态、per-run 环境、模型调用、工具派发。
//
// 它曾是九个包（channel/engine/executor/runctx/hooks/registry/state/conversation/
// mechanism）。那九个包只互相调用、只被一个装配者使用；它们是一个功能单元，故是
// 一个包、一个概念一个文件。
//
// # 在项目中的位置
//
// 主干。向下依赖 model（说什么话）、channel（事件流）、tools（能力）、admission
// （准入）、input（等人）、session（结果归属）、workspace（沙箱）。向上只被根包
// gocel 使用；`internal/` 使模块外无法命名任何具体类型。
//
// # 开放的 API（对根包）
//
//	Assemble / New*     ← 唯一的构造点：通道、注册表、状态、钩子、端口、运行环境、
//	                      会话、内核
//	Kernel / KernelInput← 执行一次运行
//	RunContext          ← per-run 环境：交给扩展的身份与能力
//	Conversation / StateManager / Registry / Hooks ← 会话机制
//	Ports / Executor    ← 模型与工具的执行面
//
// # 怎么用
//
// 根包调用一次 Assemble 的构造方法得到会话机制，每次运行构造一次 RunContext 与
// Ports，再交给 Kernel。扩展永远只见 RunContext 与 Registrar/Registry 把手，
// 不得接触本包其它类型。
package loop
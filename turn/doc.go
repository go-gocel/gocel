// Package turn drives exactly one agent turn: it hands a prompt to a gocel
// agent, streams the frames the run produces, and reports how the turn ended.
// It knows nothing about conversations, sessions or clients, so every protocol
// face can use it — including a stateless one whose caller keeps no session at
// all.
//
// The caller owns the agent and the conversation; this package only sequences
// them. That split is what lets a face choose its own lifetime model: a
// long-lived session, a per-request execution, or anything else.
//
// 包 turn 只驱动一轮 agent 运行：把提示交给 gocel agent，流式投递该轮产生的帧，
// 并报告轮次如何结束。它不知道对话、会话或客户端的存在，故每个协议面都能用它——
// 包括调用方完全不持有会话的无状态面。
//
// 调用方拥有 agent 与会话，本包只负责它们的时序。这层切分使各协议面能自选生命周期
// 模型：长驻会话、逐请求执行，或任何其他形态。
//
// Layer: beside assembly (L2), above contract and protocol. It imports neither
// assembly nor internal/*: Driver and Runner are declared here so a face can be
// tested with a fake agent and this package never names a concrete one.
//
// 层：与 assembly（L2）并列，位于 contract 与 protocol 之上。它既不 import
// assembly 也不 import internal/*：Driver 与 Runner 在此声明，故协议面可用 fake
// agent 测试，而本包永不指名任何具体实现。
//
// Open surface: Driver, Runner, Run, Outcome and Sink — the minimum a face needs
// to start a turn, receive its frames in order, and learn how it ended.
//
// 开放能力：Driver、Runner、Run、Outcome、Sink——一个协议面启动一轮、按序接收帧、
// 得知如何结束所需的最小集合。
//
// May depend on: contract, protocol, standard library.
//
// Must not: import assembly, a model implementation, or a transport. A face that
// needs different sequencing (parallel turns, resumable turns, a different frame
// policy) writes its own driver instead of importing this one.
//
// 允许依赖：contract、protocol、标准库。
//
// 禁止：import assembly、任何模型实现或传输层。需要不同时序（并行轮次、可恢复
// 轮次、不同的帧策略）的协议面，自行实现驱动而不是使用本包。
package turn

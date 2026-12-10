// Package ports 是循环与执行层之间的契约：ReAct 循环可以向"调模型、跑工具"的机制
// 索取什么。loop/react 消费它，loop/exec 实现它，装配者把后者注入前者。它位于二者
// 之下，使二者互不 import。
//
// # 它是什么
//
// 执行面的契约与步骤载荷。
//
// # 在项目中的位置
//
// loop 的叶子子包。依赖 runctx、state、model、tools。
//
// # 开放的 API
//
//	ModelExecutor   CallModel、CallModelStream、ExecTools、CountTokens、ListTools
//	Ports           ModelExecutor + State() + RunStep()（步骤生命周期：注入步骤游标、
//	                发 step_start/step_end 帧、运行 body）
//	StepInfo        一个步骤的身份：AgentName、Messages、StepIndex、MaxSteps、HasToolCalls
//
// # 怎么用
//
// react 以 Ports 为参数类型；exec 以 `var _ ports.Ports = (*Executor)(nil)` 证明实现。
package ports

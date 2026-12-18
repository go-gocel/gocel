// Package toolkit holds the behaviour side of tools and the bundled tool
// implementations: how a call is dispatched through the interceptor chain,
// how a callable's effects are derived, and the tools the framework ships
// (read, write, edit, grep, find, terminal).
//
// 它是什么
//
// 工具的行为面与内置工具箱。词汇——Callable、Run、Interceptor、Call——在公开包
// gocel/extension；这里是这些词的执行，以及框架随库分发的具体工具。
//
// # 在项目中的位置
//
// internal 的实现层。依赖 extension（词汇）、model、admission、workspace、session。
// 被 loop/exec 调用以派发一次调用；被子包 native/* 实现以提供具体工具。宿主经
// agent.FileSystem() / agent.Shell() 取用内置工具，无需 import 本包。
//
// # 开放的 API
//
//	DispatchCall(run, interceptors, terminal) Next   把拦截器按洋葱序组合到终点周围
//	EffectiveEffects(c) []admission.Effect           可调用声明的副作用（未声明时保守默认）
//	ProvidedEffects(c) admission.EffectSet           宿主物理提供的副作用
//	FromInfo / FromCallables                        Callable -> model.ToolInfo
//	NormalizeToolCall(tc *model.Call)               归一工具调用的 ID、类型与参数
//	StopRun(reason) error / StopError / ErrStopRun  工具主动终止运行
//	ErrPromptTooLarge                               固定开销已超出模型上下文预算
//
// 子包：callable（Go 函数 -> Callable）、funcspec（schema 推导）、native/*（具体
// 工具，一个工具一个包）、utils（文件、锁、进程、gitignore）。
package toolkit

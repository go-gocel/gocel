// Package tools owns the shape of an executable capability: what a tool is
// called, what it claims to do, how it is invoked, and how its result returns.
// Every concrete tool and every adapter that turns a Go function into a tool
// lives beneath this package.
//
// # 它是什么
//
// 工具模块拥有「可执行能力」的形态：它叫什么、声明做什么、怎么被调用、结果怎么
// 回来。具体工具与把 Go 函数变成工具的适配器都在本包之下。
//
// # 在项目中的位置
//
// 词汇层 + 工具箱。向上被 internal/loop 调用、被根包安装；向下依赖 model
// （结果要说话）、workspace（要读写）、channel（要发事件）、admission（声明副作用）。
// 不依赖 extension：工具不认识宿主。
//
// # 开放的 API
//
//	Callable / Registry / FromCallables / NormalizeToolCall  ← 一个工具与一组工具
//	Call / CallResult / Next / Interceptor / DispatchCall    ← 一次调用的流转
//	ToolKind / Host / ToolMeta / ToolInfo                    ← 工具的来源与声明
//	StopRun / StopError                                      ← 工具主动终止运行
//
// # 怎么用
//
// 实现 Callable（Name/Description/Schema/Meta/Run）即可成为工具；`callable`
// 包能把普通 Go 函数变成 Callable。工具只声明副作用、只发事件，不做准入判断。
package tools

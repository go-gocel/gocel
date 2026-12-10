// Package shell 是内置的 shell 工具。
//
// # 它是什么
//
// 在工作区内运行 shell 命令：默认超时、并发输出流式推送、按准入策略放行。
//
// # 在项目中的位置
//
// tools/native 的子包（一个工具一个包）。依赖 tools、tools/callable、workspace/pathspec、
// tools/utils 等叶子。
//
// # 开放的 API
//
// Tools() []tools.Callable   本包提供的工具
//
//	Option / WithShell / WithDefaultTimeout / WithMaxTimeout   选择 shell 与超时
//	Terminal                                               运行命令的核心类型
//
// # 怎么用
//
// 经 bundle.DefaultTools() 随默认工具箱装入；或 agent.With(extension.NewExtension("x", shell.Tools(), nil))。
package shell

// Package write 是内置的 write 工具。
//
// # 它是什么
//
// 把内容写入工作区内的文件（新建或整体覆盖）。
//
// # 在项目中的位置
//
// tools/native 的子包（一个工具一个包）。依赖 tools、tools/callable、workspace/pathspec、
// tools/utils 等叶子。
//
// # 开放的 API
//
//	Tools() []tools.Callable   本包提供的工具
//
// # 怎么用
//
// 经 bundle.DefaultTools() 随默认工具箱装入；或 agent.With(extension.NewExtension("x", write.Tools(), nil))。
package write

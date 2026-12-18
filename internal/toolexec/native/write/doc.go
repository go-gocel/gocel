// Package write 是内置的 write 工具。
//
// # 它是什么
//
// 把内容写入工作区内的文件（新建或整体覆盖）。
//
// # 在项目中的位置
//
// toolexec/native 的子包（一个工具一个包）。依赖 extension、toolexec/callable、
// workspace/pathspec、toolexec/utils 等叶子。
//
// # 开放的 API
//
//	Tools() []extension.Callable   本包提供的工具
//
// # 怎么用
//
// 宿主自行组合：agent.WithExtension(extension.NewExtension("x", write.Tools(), nil))。
package write

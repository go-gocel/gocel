// Package grep 是内置的 grep 工具。
//
// # 它是什么
//
// 在工作区内按正则搜索内容，支持流式进度与按轮次缓存。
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
// 宿主自行组合：agent.WithExtension(extension.NewExtension("x", grep.Tools(), nil))。
package grep

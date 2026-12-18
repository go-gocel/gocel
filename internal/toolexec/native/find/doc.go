// Package find 是内置的 find 工具。
//
// # 它是什么
//
// 按名字与 glob 在工作区内查找文件，尊重 .gitignore。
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
// 宿主自行组合：agent.WithExtension(extension.NewExtension("x", find.Tools(), nil))。
package find

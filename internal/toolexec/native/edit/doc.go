// Package edit 是内置的 edit 工具。
//
// # 它是什么
//
// 对工作区内的文件做精确字符串替换：旧文本必须唯一匹配，否则拒绝修改。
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
// 宿主自行组合：agent.WithExtension(extension.NewExtension("x", edit.Tools(), nil))。
package edit

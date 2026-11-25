// Package builtin holds every default implementation gocel ships: the context
// window policy, the turn driver, the file-backed session store, the default
// toolset and the workspace. Every sub-package here implements a port defined in
// the trunk (contract, session or assembly) and every one of them can be
// replaced. A host that substitutes its own implementation drops the sub-package
// from its imports and passes its own implementation to the assembly root — the
// rest of the framework cannot tell the difference.
//
// 包 builtin 收纳 gocel 自带的全部默认实现：上下文窗口策略、轮次驱动、基于文件的会话
// 存储、默认工具集与工作区。每个子包都实现树干（contract、session 或 assembly）里
// 定义的某个端口，每个都可以被替换。用自己的实现替代的宿主，从导入中删掉这个子包，
// 把自己的实现传给组装根——框架其余部分分辨不出差别。
package builtin

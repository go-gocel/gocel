// Package workspace is the leaf path source of the framework. It owns a
// session's root and its path containment policy (Containment). It holds no
// permission policy: "may I read/write/exec" is decided by contract.Policy at
// the engine's single admission point, so the workspace answers only "where
// may paths go".
//
// Package workspace 是框架的叶子路径来源：持有会话的 root 与路径越界策略
// （Containment）。它不持有权限策略：「能否读/写/执行」由 contract.Policy 在引擎
// 的唯一准入点决定，故工作区只回答「路径能去哪里」。
package workspace

// Package workspace is the leaf path source of the framework. It owns a
// session's root, its file capability projection (contract.Caps), and its path
// containment policy (Containment). It holds no permission or mode policy —
// the session derives Caps/Containment from those and passes the concrete
// values in via options, so "may I read/write/exec" and "may I leave the
// root" each have exactly one authority.
//
// Package workspace 是框架的叶子路径来源：持有会话的 root、文件能力投影
// （Caps）与路径越界策略（Containment）。它不持有权限或模式策略——会话据其
// 派生 Caps/Containment 并经选项传入具体值，使「能否读/写/执行」与「能否离开
// root」各只有一个权威。
package workspace

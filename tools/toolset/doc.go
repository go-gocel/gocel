// Package toolset assembles the default general-purpose tool set: the file
// tools (read, write, edit, grep, find) and a shell terminal. It exists so a
// host can give an agent working capabilities without deciding, file by file,
// which tools a general assistant should have.
//
// It is a convenience aggregate, not a policy layer: every tool it returns is
// an ordinary contract.Callable built by ext/native, and a host that wants a
// different set (a narrower one, an extra one, a sandboxed shell) builds its own
// slice and ignores this package entirely.
//
// 包 toolset 装配默认的通用工具集：文件工具（read、write、edit、grep、find）与一个
// shell terminal。它存在的意义是让宿主无需逐文件决定「通用助手该有哪些工具」，就能
// 给 agent 可用的能力。
//
// 它是便利聚合，不是策略层：返回的每个工具都是 ext/native 构造的普通
// contract.Callable；想要不同集合（更窄、更多、沙箱化 shell）的宿主自己拼一份切片，
// 完全不使用本包即可。
//
// Layer: L3 (implementation), beside model and ext/native. It is called by an
// assembly root, never by the loop.
//
// 层：L3（实现层），与 model、ext/native 并列。由组装根调用，绝不由循环调用。
//
// Open surface: General and DefaultShellTimeout.
//
// 开放能力：General 与 DefaultShellTimeout。
//
// May depend on: contract, ext/native/*, standard library.
//
// Must not: import assembly (tools do not reach up into the assembly root), and
// must not register tools or hooks itself — it only returns callables, so the
// caller decides which session they join and in what order.
//
// 允许依赖：contract、ext/native/*、标准库。
//
// 禁止：import assembly（工具不得向上触达组装根）；不得自行注册工具或钩子——它只
// 返回可调用集，加入哪个会话、以何顺序加入，由调用方决定。
package toolset

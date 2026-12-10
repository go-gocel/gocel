// Package evolve owns self-evolution as a meta-capability: it turns the
// install, remove and list of external extensions into ordinary agent tools,
// so an agent grows its own capabilities through the same mechanism it uses
// to read a file or run a command.
//
// Layer: L4 (extension). Module: meta-capability, distinct from the business
// tools in ext/native — its job is to change the session's capability set,
// not to act on the workspace.
//
// Open surface: New(hosts *host.Registry, set *set.Set)
// (contract.Extension, error).
//
// May depend on: ext/callable, ext/abi, ext/host, ext/lifecycle, ext/set,
// protocol, runtime.
//
// Must not: import internal/*; hold session state of its own; bypass set.Set
// to make a callable or interceptor visible.
//
// Status: implemented. Moved here from ext/native/evolve; it is no longer a
// business tool under ext/native but a meta-capability of the extension
// subtree.
//
// 包 evolve 以元能力的形式拥有自进化：把外部扩展的安装、移除与列举变成普通 agent
// 工具，使 agent 通过读文件、跑命令同一套机制长出自身能力。
//
// 层：L4（扩展）。模块：元能力，与 ext/native 中的业务工具相区别——其职责是改变
// 会话的能力集，而非作用于工作区。
//
// 开放能力（计划）：New(hosts *host.Registry, set *set.Set)
// (contract.Extension, error)。
//
// 允许依赖：ext/callable、ext/abi、ext/host、ext/lifecycle、ext/set、protocol、
// runtime。
//
// 禁止：import internal/*；自持会话状态；绕过 set.Set 使可调用或拦截器可见。
//
// 状态：已实现。已自 ext/native/evolve 迁入；它不再是 ext/native 下的业务工具，
// 而是扩展子树中的元能力。
package evolve

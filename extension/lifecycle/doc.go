// Package lifecycle folds a host artifact into a session-level
// extcontract.Extension — the naming and validation half of self-evolution. It is
// assembly-free: it never binds to a global registry, and it owns neither
// installation, atomicity nor release ordering. This package only names,
// probes and folds.
//
// An extension has two orthogonal access positions, both folded here:
//
//   - callable position: one or more (ExtCallable, ExtInvoker) pairs become live
//     extcontract.Callable via abi.AdaptCallable. The installing party publishes
//     them through Registry.Apply — the atomic set-replace primitive (no
//     remove-then-add race, no stale tools). A host blob may expand into many
//     tools (an MCP catalog, a skill root); the whole set is one extension and
//     hot-swaps as a set.
//   - interceptor position: an ExtHooks registers on the live runtime through
//     abi.AdaptHooks's RegisterHooks. The installing party keeps the detach
//     closure.
//     Same-name installs hot-swap: the old registrations are detached before
//     the new attach.
//
// Both positions are owned by the installing party; this package produces the
// Extension value that party installs. An interceptor position with no runtime
// to attach to never reaches this package — it fails closed at the installer's
// single entry.
//
// 包 lifecycle 把宿主 artifact 折叠为会话级 extcontract.Extension——自进化的
// 命名与验证半边。它不参与组装：从不绑定全局注册表，也不拥有装载、原子性
// 与释放定序。本包只做命名、探针与折叠。
//
// 扩展有两个正交接入位置，都在此折叠：
//
//   - 工具位置：一组 (ExtCallable, ExtInvoker) 经 abi.AdaptCallable 变成活的
//     extcontract.Callable。安装方经 Registry.Apply 发布——后者是原子集合替换原语
//     （无 remove-then-add 竞态、无残留工具）。一个宿主代码块可展开为多个工具
//     （MCP 目录、技能根目录）；整组同属一个扩展，按组热替换。
//   - 模块位置：ExtHooks 经 abi.AdaptHooks 的 RegisterHooks 注册到存活
//     runtime。安装方保留摘除闭包。同名安装即热替换：先摘除旧注册再挂新注册。
//
// 工具位置与模块位置都由安装方拥有；本包只产出安装方要装的 Extension 值。缺
// 运行时挂载的模块位置不会抵达本包——它在安装方的单一入口 fail-closed。
package lifecycle

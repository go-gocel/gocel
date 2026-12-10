// Package glua 是 Lua 脚本宿主：把一段 Lua 源码编译成扩展，脚本里的函数成为工具，钩子成为拦截器。运行在无标准库的沙箱里。
//
// # 它是什么
//
// 一种具体宿主的适配器。
//
// # 在项目中的位置
//
// extension/host 的子包。依赖 extension/host、extension/abi 与 gopher-lua。
//
// # 开放的 API
//
//	Compiler          产物 → Extension
//	Hooks / Invoker   模块侧钩子与调用器的 Lua 实现
//	CompileArtifact   编译一段脚本
//
// # 怎么用
//
// 由 bundle.BundledHosts() 登记为随附宿主；需要单独使用时直接调用 Compiler。
package glua

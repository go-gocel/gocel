// Package wasm 是 WebAssembly 宿主：.wasm 模块导出的函数成为工具，钩子成为拦截器。真正的沙箱（无 WASI）。
//
// # 它是什么
//
// 一种具体宿主的适配器。
//
// # 在项目中的位置
//
// extension/host 的子包。依赖 extension/host、extension/abi 与 wazero。
//
// # 开放的 API
//
//	Compiler / Compile / CompileArtifact   模块 → Extension
//	Hooks / Invoker                         模块侧钩子与调用器的 wasm 实现
//
// # 怎么用
//
// 由 bundle.BundledHosts() 登记为随附宿主；需要单独使用时直接调用 Compiler。
package wasm

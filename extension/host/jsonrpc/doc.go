// Package jsonrpc 是 JSON-RPC 子进程宿主：外部程序经 stdin/stdout 的 JSON-RPC 提供工具与钩子。不设沙箱，靠准入策略约束。
//
// # 它是什么
//
// 一种具体宿主的适配器。
//
// # 在项目中的位置
//
// extension/host 的子包。依赖 extension/host、extension/abi 与标准库 os/exec。
//
// # 开放的 API
//
//	Compiler   产物（command）→ Extension；启动并管理子进程
//
// # 怎么用
//
// 由 bundle.BundledHosts() 登记为随附宿主；需要单独使用时直接调用 Compiler。
package jsonrpc

// Package mcp 是 MCP（Model Context Protocol）宿主：经 stdio 或 HTTP 连接 MCP 服务端，其工具、资源、提示与采样请求桥接为扩展。
//
// # 它是什么
//
// 一种具体宿主的适配器。
//
// # 在项目中的位置
//
// extension/host 的子包。依赖 extension/host、extension/abi、workspace 与 loop/runctx 的运行能力。
//
// # 开放的 API
//
//	Compiler          MCP 服务端配置 → Extension（管理连接与生命周期）
//	ServerConfig      服务端连接配置（命令、URL、头）
//
// # 怎么用
//
// 由 bundle.BundledHosts() 登记为随附宿主；需要单独使用时直接调用 Compiler。
package mcp

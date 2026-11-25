// Package jsonrpc adapts a cross-process JSON-RPC 2.0 service to the
// extension contract. This is the host that most directly embodies "any
// language can join": a service can be written in Python, Node, Ruby, Rust —
// anything that can read stdin and write stdout — and it becomes a callable
// runtime.Callable by exposing one method:
//
//	method "invoke", params {"args": "<json string>"}, result {"result": "<json string>"}
//
// The "code blob" a host.Registry.CompileFunc receives is a JSON description
// of how to launch the service:
//
//	{"command": "python", "args": ["server.py"]}
//
// No MCP-style initialize handshake, no tools/list catalog: the extension's
// name/schema/effects are carried by ExtCallable (the host is only the executable
// half), so the wire protocol stays minimal enough for any language to speak
// in a few lines.
//
// A service may also implement the interceptor position by declaring (and
// answering) an "on_event" method:
//
//	method "on_event", params {"event": <ExtEvent>}, result <ExtEvent>
//
// The returned ExtEvent's writable payload fields are written back; a
// JSON-RPC error (or a top-level "error" string in the result) blocks the
// operation. See the write-back table in package abi.
//
// 包 jsonrpc 把跨进程 JSON-RPC 2.0 服务适配到扩展契约。这是最直接体现
// 「任何语言都能加入」的宿主：一个服务可以用 Python、Node、Ruby、Rust 写——
// 任何能读 stdin 写 stdout 的东西——通过暴露一个方法即成为可调用的
// runtime.Callable：
//
//	方法 "invoke"，参数 {"args": "<json 字符串>"}，结果 {"result": "<json 字符串>"}
//
// host.Registry.CompileFunc 收到的「代码块」是描述如何启动服务的 JSON：
//
//	{"command": "python", "args": ["server.py"]}
//
// 无 MCP 式 initialize 握手、无 tools/list 目录：扩展的 name/schema/effects
// 由 ExtCallable 承载（宿主只是可执行半边），故线上协议保持最简，任何语言都能
// 几行实现。
//
// 服务还可通过声明（并应答）"on_event" 方法来实现模块位置：
//
//	方法 "on_event"，参数 {"event": <ExtEvent>}，结果 <ExtEvent>
//
// 返回 ExtEvent 的可写载荷字段被写回；JSON-RPC error（或结果中顶层 "error"
// 字符串）阻断操作。写回表见 abi 包。
package jsonrpc

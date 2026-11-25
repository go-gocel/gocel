// Package lua adapts Lua scripts to the host-agnostic extension contract
// (ext/abi), using the pure-Go gopher-lua VM (Lua 5.1). It is a concrete host:
// a script becomes an extension with no kernel change — which is what "adding a
// host means registering one HostSpec and one CompileFunc" looks like in
// practice.
//
// A Lua script exposes either or both access positions by defining global
// functions:
//
//	function invoke(args)          -- callable position;  args is the decoded
//	                               --   JSON arguments as a Lua table,
//	                               --   returns a string (or a table, which is
//	                               --   JSON-encoded)
//	function on_event(event)       -- interceptor position; event is the decoded
//	                               --   ExtEvent as a Lua table, returns the
//	                               --   (possibly edited) event for write-back,
//	                               --   nil to observe only
//
// Blocking mirrors a Go hook error: raising a Lua error from on_event blocks
// the operation (fail-closed). A `json` global is provided so scripts can
// decode/encode JSON explicitly:
//
//	json.decode(s) -> value     json.encode(v) -> string
//
// Lua has no goroutine safety, so one instance's state machine is serialized
// under a mutex (Invoke and OnEvent may be called concurrently by the engine).
//
// 包 lua 把 Lua 脚本适配到宿主无关扩展契约（ext/abi），使用纯 Go 的
// gopher-lua VM（Lua 5.1）。它是一个具体宿主：一个脚本即成为扩展，内核零改动，
// 这正是「加宿主 = 注册一个 HostSpec 与一个 CompileFunc」的体现。
//
// Lua 脚本通过定义全局函数暴露一个或两个接入位置：
//
//	function invoke(args)          -- 工具位置；args 是解码后的 JSON 参数
//	                               --   （Lua 表），返回字符串（或表，会被
//	                               --   JSON 编码）
//	function on_event(event)       -- 模块位置；event 是解码后的 ExtEvent
//	                               --   （Lua 表），返回（可编辑的）事件以供
//	                               --   写回，返回 nil 表示只观测
//
// 阻断与 Go 钩子 error 一致：从 on_event 抛出 Lua error 即阻断操作
// （fail-closed）。提供 `json` 全局以便脚本显式编解码：
//
//	json.decode(s) -> value     json.encode(v) -> string
//
// Lua 无 goroutine 安全性，故单实例的状态机以互斥锁串行化（引擎可能并发
// 调用 Invoke 与 OnEvent）。
package glua

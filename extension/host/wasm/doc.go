// Package wasm adapts WebAssembly modules to the host-agnostic extension
// contract (ext/abi). A .wasm binary may expose either or both access
// positions by exporting one or both functions:
//
//	invoke(args_ptr, args_len, result_ptr, result_cap)  -> result_len   (tool)
//	on_event(args_ptr, args_len, result_ptr, result_cap) -> result_len  (module)
//
// The wire ABI between the host (Go) and the module is a simple, allocation-
// free double buffer shared by both functions:
//
//   - args_ptr/args_len: the host writes the JSON arguments (tool call) or
//     the JSON ExtEvent (lifecycle event) into the module's linear memory
//     and passes the offset and byte length.
//   - result_ptr/result_cap: the host reserves a result buffer (also in linear
//     memory) and passes its offset and capacity.
//   - the module writes the JSON result into result_ptr and returns its byte
//     length (must be <= result_cap; 0 is an empty result).
//
// This keeps the module free of its own memory management: the host owns both
// buffers. A module that needs more space than result_cap can grow its own
// memory via the standard memory.grow instruction and return the new length,
// but the simple path is to reserve generously at instantiation.
//
// on_event's result buffer is a JSON object. It may carry an optional
// top-level "error" string to block the operation (fail-closed, mirroring a
// Go hook returning an error). Otherwise it is the event to write back: a
// "type" matching the received event and a "payload" whose writable fields
// rewrite kernel state (see the write-back table in package abi). Return the
// received event unchanged (or nothing) to observe without rewriting.
//
// 包 wasm 把 WebAssembly 模块适配到宿主无关扩展契约（ext/abi）。一个 .wasm
// 二进制可通过导出以下一个或两个函数来暴露对应接入位置：
//
//	invoke(args_ptr, args_len, result_ptr, result_cap)   -> result_len  （工具）
//	on_event(args_ptr, args_len, result_ptr, result_cap) -> result_len  （模块）
//
// on_event 的结果缓冲是一个 JSON 对象：可携带顶层可选字符串 "error" 阻断操作
// （fail-closed，对应 Go 钩子返回 error）；否则它就是要写回的事件——"type" 与
// 收到的一致、"payload" 的可写字段改写内核状态（写回表见 abi 包）。原样返回
// （或返回空）即只观测不改写。
//
// 宿主（Go）与模块之间的线上 ABI 是两个函数共享的、简单的、免分配双缓冲：
//
//   - args_ptr/args_len：宿主把 JSON 参数（工具调用）或 JSON ExtEvent（生命
//     周期事件）写入模块线性内存并传入偏移与字节长。
//   - result_ptr/result_cap：宿主在（同一）线性内存预留结果缓冲并传入偏移与容量。
//   - 模块把 JSON 结果写入 result_ptr 并返回其字节长（须 <= result_cap；0 为空结果）。
//
// 这使模块免于自管内存：宿主拥有两块缓冲。需要更大空间的模块可用标准
// memory.grow 指令自增长内存并返回新长度，但简单路径是在实例化时预留足够空间。
package wasm

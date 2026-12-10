// Package extension owns how foreign capabilities arrive: the ABI a module
// speaks, the hosts that carry it (MCP, JSON-RPC, WASM, Lua, skill), the
// lifecycle that folds an artifact into a session, and the set that installs
// and releases them.
//
// # 它是什么
//
// 扩展模块拥有「外来能力怎么接进来」：模块所说的 ABI、承载它的宿主
// （MCP/JSON-RPC/WASM/Lua/skill）、把产物折成会话扩展的生命周期、以及负责安装与
// 释放的集合。
//
// # 在项目中的位置
//
// 与 tools 并列的上层模块。它依赖 tools（扩展发布 callable）、channel（观测帧）、
// admission（声明宿主能力），不依赖 internal/loop——扩展从不认识内核。
//
// # 开放的 API
//
//	Extension / ExtensionInfo / NewExtension   ← 一个扩展
//	Registrar / FrameSource                    ← 注册拦截器、可选地观测帧
//	CallableSink                               ← 安装/卸载 callable 的能力
//	abi.*                                      ← 进程外模块的 ABI
//	host.* / host/mcp / host/jsonrpc / …        ← 具体宿主
//	lifecycle.* / set.* / evolve.*              ← 编译期折叠、集合、运行时演化
//
// # 怎么用
//
// 宿主装一个 Extension 进来即可（`host/bundled` 提供全套）；写扩展的人在
// `extension/abi` 上说话。扩展只经 Registrar 注册拦截器、经 CallableSink 发布
// 工具，不得触碰内核类型。
package extension
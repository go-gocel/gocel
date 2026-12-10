// Package extension is the tree for one capability area: how foreign
// capabilities arrive. The area is organized by role, each role a subpackage;
// the root itself declares nothing.
//
// # 它是什么
//
// 扩展是一个能力面，不是一个包。它的子包按角色划分，根目录本身不声明任何东西：
//
//	contract/  契约：Extension、Registrar/FrameSource、CallableSink（内核与宿主只说这些）
//	dsl/       写扩展的 DSL：Ext/Define/Use/Hook（写扩展的人用）
//	abi/       进程外模块的 ABI（帧桥、钩子桥）
//	host/      具体宿主：mcp、jsonrpc、glua、wasm、skill
//	lifecycle/ 把宿主产物折成会话级扩展
//	set/       已装扩展的集合（安装/释放/唯一名）
//	evolve/    运行时自我演化
//
// # 在项目中的位置
//
// 依赖 tools（扩展发布 callable）、channel/event（观测帧）、admission（声明宿主能力）。
// 不依赖 internal/loop：扩展从不认识内核。
//
// # 怎么用
//
// 写扩展：import extension/dsl 与 extension/contract。接宿主：import extension/host/xxx。
// 装扩展：把 contract.Extension 交给 agent。
package extension

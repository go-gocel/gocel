// Package extension/contract 定义"一个扩展是什么"：内核与宿主只说这里的词汇。
//
// # 它是什么
//
// 扩展的契约：扩展本身、它可注册的回调、它能发布的工具、观测生命周期帧的来源。
//
// # 在项目中的位置
//
// extension 能力面的根契约。只依赖 tools 与 channel。被 agent、loop/hooks、
// extension/{abi,dsl,set,lifecycle,evolve} 使用。
//
// # 开放的 API
//
//	Extension                      扩展接口：Name、Callables、Attach、Release
//	Home / InstalledSet            扩展的家：安装时一次性移交（注册器面 + 成员面）
//	ExtensionInfo / ExtensionInfoer / Describe   扩展的自述（名字、工具、钩子位置）
//	ExtensionKind / Position       扩展的种类与工具/钩子的位置
//	NewExtension(name, callables, attach)   由三样东西构造一个静态扩展
//	Registrar                      注册拦截器的接口（OnInterceptor）
//	FrameSource                    Registrar 的可选能力：Events（事件流）与 Seq（水位）
//	Capture(Registrar) (Registrar, func())   包装一个注册器，收集全部注销函数以便统一释放
//	CallableSink                   已装扩展的集合向编译期扩展提供的安装/卸载工具的能力
//
// # 怎么用
//
// 写扩展：用 extension/dsl 的 Ext，或直接 NewExtension。接宿主：实现 Extension 并
// 经 agent.With 装入。观测帧：对 Registrar 做 FrameSource 类型断言。
package contract

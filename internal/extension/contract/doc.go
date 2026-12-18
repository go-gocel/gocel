// Package contract holds the two pieces of extension plumbing that only
// implementers share: a recording registrar and the frame-source capability.
//
// # 它是什么
//
// 扩展机制内部的两样工具。公开契约——Extension、Home、Registrar、CallableSink——
// 在公开包 gocel/extension；这里只剩实现层彼此需要的部分。
//
// # 在项目中的位置
//
// internal/extension 下的叶子包。只依赖 extension 与 channel。被
// extension/abi、loop/hooks 使用。
//
// # 开放的 API
//
//	Capture(Registrar) (Registrar, func())   包装一个注册器，收集全部注销闭包，返回统一释放函数
//	FrameSource                            Registrar 的可选能力：Events（事件流）与 Seq（水位）
//
// # 怎么用
//
// 一个扩展要注册多个拦截器并希望一次摘除：用 Capture 包装家里的 Registrar，保留
// 返回的释放函数。要观测会话帧：对 Registrar 做 FrameSource 类型断言，不支持时
// 得到空操作。
package contract

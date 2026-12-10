// Package hooks 是拦截器集合：扩展注册拦截器的入口，也是执行器读取有序快照的地方。
//
// # 它是什么
//
// 一个按注册顺序排列的拦截器列表（先注册者居最外层），加会话通道的引用。
//
// # 在项目中的位置
//
// loop 的叶子子包。依赖 channel、tools、session、loop/step、extension/contract。
// 被 loop/exec 消费；经 agent.Registrar() 暴露给扩展。
//
// # 开放的 API
//
//	Hooks / NewHooks(ch)        集合；ch 可为 nil（隔离集合）
//	Hooks 实现 extension/contract.Registrar（OnInterceptor）与 FrameSource（Events、Seq）
//	HookRegistry                执行器消费的能力：Registrar + Interceptors() 有序快照
//	StampCall(ctx, run, call)   把运行/步骤身份盖到一次调用上，供拦截器关联
//
// # 怎么用
//
// 由 loop.Assemble 构造；扩展经 Registrar 注册，不自建。
package hooks

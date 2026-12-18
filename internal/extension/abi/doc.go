// Package abi 是进程外模块的 ABI：任何外部扩展——WebAssembly、Lua、JSON-RPC——都归结
// 为两个契约（可调用、钩子），再由这里适配成内核认识的 extension.Callable 与拦截器。
//
// # 它是什么
//
// 模块侧契约与内核侧适配器之间的桥。
//
// # 在项目中的位置
//
// extension 能力面的子包。依赖 extension/contract、tools、event、model、admission、
// channel。被 extension/host 及其适配器使用。
//
// # 开放的 API
//
//	ExtCallable / ExtInvoker / CloseableInvoker / CloseInvoker   模块侧：一个可调用及其调用器
//	ExtHooks / HooksAdapter / CloseableHooks / CloseHooks         模块侧：钩子及适配器
//	ExtEvent                                                       模块看到的事件（生命周期帧的翻译）
//	AdaptCallable(ext, inv) extension.Callable                        把模块可调用适配为工具
//	AdaptHooks(...)                                               把模块钩子适配为拦截器并订阅帧
//	ParseEffects(names) (admission.EffectSet, error)              解析模块声明的副作用名
//
// # 怎么用
//
// 由各宿主适配器使用；写模块的人面对 ExtCallable/ExtHooks。
package abi

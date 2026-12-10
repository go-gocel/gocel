// Package host 是宿主机制的共享部分：宿主注册表（按 Host 名登记编译器）、产物的
// 描述、名字的规范化。具体宿主在各子包。
//
// # 它是什么
//
// 宿主的目录与公共词汇。
//
// # 在项目中的位置
//
// extension/host 的根。依赖 extension/abi 与 tools。
//
// # 开放的 API
//
//	Registry / NewRegistry()        宿主注册表；Register(host, provided, blob, fn)
//	HostSpec                        一个宿主的自述：名字、提供的能力、编译函数
//	Artifact / CallableSpec         宿主产物的描述：可调用的名字、schema、来源
//	CompileFunc                     产物 → Extension 的编译函数
//	SanitizeName                    把任意名字规范成合法的工具名
//
// # 怎么用
//
// 使用方经 bundle.BundledHosts() 取全套；写新宿主时实现 CompileFunc 并登记。
package host

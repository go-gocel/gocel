// Package evolve 是自我演化：把"安装、卸载、列举外部扩展"变成 agent 的普通工具，使
// agent 能用与读文件、跑命令相同的机制增长自己的能力。
//
// # 它是什么
//
// 一种元能力：它改变的是会话的能力集合，而不是工作区。
//
// # 在项目中的位置
//
// extension 能力面的子包。依赖 extension/{contract,abi,host,lifecycle,set}、
// tools/callable、tools/utils。不 import loop：演化只经 set.Set 与宿主注册表发生。
//
// # 开放的 API
//
//	New(hosts *host.Registry) (contract.Extension, error)   演化扩展
//	ToolNames                                                它提供的工具名
//	InstallArgs                                              安装工具的参数
//
// # 怎么用
//
//	ext, _ := evolve.New(hosts)
//	a, _ := agent.New(agent.WithModel(m), agent.WithExtension(ext))
//
// 扩展所操作的集合不由调用方传入：它在安装时经 Attach 注入（Home.Set），
// 因此与其他扩展一样，WithExtension 是唯一装配路径。
package evolve

// Package registry 是可调用集：运行视图下当前全部工具的唯一所有者——"把工具
// 注册进来"这个动作的落点。
//
// # 它是什么
//
// 名字到 Callable 的映射，支持并发读与原子 Apply（一批上架、一批下架）。四个
// 语义角色，缺一不可：
//
//	派发查找     exec 按模型发来的工具名 Get（热路径）
//	模型工具单   exec 每次模型调用 List → model.WithTools
//	运行时增删   宿主经 agent.Registry().Apply 原子增删；extension/evolve 的
//	             安装/卸载走同一口
//	预算输入     SchemaTokens 缓存，供上下文窗口扣减固定开销
//
// 它与 extension/set 是两层而非两份：set 是管理单位（名字 → 一组 callable +
// 生命周期，装/卸的单位），registry 是运行视图（扁平集合）。生命周期不同——
// 宿主 Apply 增删的可以是无扩展归属的散装工具——故不合而为一。
//
// # 在项目中的位置
//
// loop 的叶子子包。只依赖 tools。被 exec 派发、agent 暴露、evolve 运行时改写。
//
// # 开放的 API
//
//	Registry / NewRegistry(callables)   集合；实现 tools.Registry
//	Add / Remove / Apply                增、删、原子批量替换
//	Get / List                          查询
//	SchemaTokens                        全部工具 schema 的 token 估算
//
// # 怎么用
//
// 由装配根（agent）构造；WithExtension 进来的工具经 set.Install 落到 Apply，
// 宿主的运行时增删走同一个 Apply——单一注册口。
package registry

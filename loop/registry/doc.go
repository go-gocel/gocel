// Package registry 是可调用集：工具的登记、查询与原子替换。
//
// # 它是什么
//
// 名字到 Callable 的映射，支持并发读与原子 Apply（一批上架、一批下架）。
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
// 由 loop.Assemble 构造；经 agent.Registry() 暴露。
package registry

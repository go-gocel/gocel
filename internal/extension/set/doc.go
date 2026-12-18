// Package extension/set 是已安装扩展的集合：安装、释放、唯一名，以及运行时替换某个
// 扩展的工具。
//
// # 它是什么
//
// 一组已装扩展与其生命周期。它拥有"哪个名字归哪个扩展"的事实，拒绝跨扩展抢占。
//
// # 在项目中的位置
//
// extension 能力面的子包。依赖 extension/contract 与 tools。被 agent（安装全部扩展、
// Close 释放）与 Agent.Apply（运行时安装）使用。
//
// # 开放的 API
//
//	NewSet(reg extension.Registry, hooks contract.Registrar) (*Set, error)   在注册表与钩子集合上建集合
//	Set.Install(ctx, ext contract.Extension) error   安装一个扩展：登记工具、注册钩子
//	Set.Release() error                               按安装的逆序释放全部扩展
//	Set 实现 contract.CallableSink                   按扩展名替换其工具（供 Reload 热替换）
//
// set 与 registry 是两层而非两份：本包是管理单位（装/卸的单位），registry 是
// 运行视图（扁平集合）；Install 经 registry.Apply 落地。
//
// # 怎么用
//
// 由 agent 构造并持有；一般不直接使用。需要运行时演化时，把 Set 作为 CallableSink
// 交给宿主经 Agent.Apply 完成。
package set

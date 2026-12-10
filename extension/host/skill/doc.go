// Package skill 是 Skill 宿主：磁盘上的一个技能目录（含清单）编译成扩展，目录内的文件作为只读资源提供给模型。
//
// # 它是什么
//
// 一种具体宿主的适配器。
//
// # 在项目中的位置
//
// extension/host 的子包。依赖 extension/host、extension/abi 与 yaml。
//
// # 开放的 API
//
//	Compiler   技能目录 → Extension（相对根经运行的工作区解析）
//
// # 怎么用
//
// 由 bundle.BundledHosts() 登记为随附宿主；需要单独使用时直接调用 Compiler。
package skill

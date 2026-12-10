// Package lifecycle 把一份宿主产物折叠成会话级扩展：补全命名空间、限定工具名、
// 关闭时释放产物所占的资源。
//
// # 它是什么
//
// 产物（脚本、模块、命令）→ 带完整生命周期管理的扩展。
//
// # 在项目中的位置
//
// extension 能力面的子包。依赖 extension/abi、extension/contract、extension/host。
//
// # 开放的 API
//
//	CompileExtension(ctx, run, artifact, hosts)   编译一份产物为扩展
//	CompileExtensionUsing                          同上，显式指定宿主注册表
//	Namespace / QualifyName / QualifyTool          命名空间与名字限定
//	CloseArtifact                                  释放产物资源
//
// # 怎么用
//
// 由 extension/evolve 在运行时安装产物时使用；静态产物可经宿主的 Compiler 直接编译。
package lifecycle

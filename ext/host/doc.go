// Package host holds the host-side machinery shared by every language
// adapter: the open registry that maps a Host tag onto a compile function,
// plus the tool-name normalization every catalog-exposing host shares.
//
// A "host" is any language or transport that can turn an opaque byte blob
// (a .wasm binary, a Lua source string, a JS program, …) into an Artifact —
// a callable position (abi.ExtInvoker), a interceptor position (abi.ExtHooks), or
// both.
//
// The registry is the mechanism that makes "any language can join" a fact
// rather than a slogan: adding a host means registering one HostSpec and one
// CompileFunc, and nothing else changes — not the kernel, not the evolve tools,
// not the lifecycle manager. Both access positions flow through the same
// registry, so a new host reaches them uniformly.
//
// The HostSpec is why the second half of that claim holds. A host declares how
// its blob is shaped at registration, and the evolve tools generate their
// install description from the registry — so a new host is one the model can
// already learn about and install, with no edit to any description of hosts. A
// host registered without a description would be a host nobody could use, so
// Register refuses one.
//
// 包 host 承载每个语言适配器共享的宿主侧机制：把 Host 标签映射到编译函数的
// 开放注册表，以及每个暴露目录的宿主共享的工具名规范化。
//
// 一个「宿主」是任何能把不透明字节块（.wasm 二进制、Lua 源码字符串、JS 程序、…）
// 变成 Artifact 的语言或传输——Artifact 即工具位置（abi.ExtInvoker）、模块位置
// （abi.ExtHooks）或两者兼有。
//
// 注册表是让「任何语言都能加入」成为事实而非口号的机制：新增宿主 = 注册一个
// HostSpec 与一个 CompileFunc，其余零改动——内核、evolve 工具、lifecycle 管理器
// 都不动。两个接入位置都经同一注册表流通，新宿主对其一致生效。
//
// HostSpec 正是该主张后半句成立的原因。宿主在注册时声明自己的 blob 形状，而
// evolve 工具从注册表生成安装描述——故新宿主已经是一个模型能了解并安装的宿主，
// 无需改动任何描述宿主的文档。无描述的宿主是没人能用的宿主，故 Register 拒绝它。
package host

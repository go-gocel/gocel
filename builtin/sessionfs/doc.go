// Package sessionfs is the filesystem implementation of protocol.SessionStore: one JSON
// document per record in one directory, written atomically so a crash never
// leaves a half-written conversation.
//
// It is one of several possible stores, not the store. A host that keeps
// conversations in a database implements protocol.SessionStore itself and drops this
// package; the rest of the framework cannot tell the difference.
//
// 包 sessionfs 是 protocol.SessionStore 的文件系统实现：一个目录内、每条记录一个 JSON 文档，
// 原子写入，故崩溃绝不留下半写的对话。
//
// 它是若干可能的 store 之一，而非唯一。把对话存在数据库里的宿主自行实现 protocol.SessionStore
// 并弃用本包；框架其余部分分辨不出差别。
//
// Layer: L3 (implementation). Constructed by an assembly root, not the loop.
//
// 层：L3（实现层）。由组装根构造，绝不由循环构造。
//
// Open surface: Store with Open, Load, Save, Delete, List and Dir.
//
// 开放能力：Store，以及 Open、Load、Save、Delete、List、Dir。
//
// May depend on: session, standard library.
//
// Must not: import assembly or internal/*, and must not know what the records
// contain — it moves bytes for a record type it never inspects.
//
// 允许依赖：session、标准库。
//
// 禁止：import assembly 或 internal/*；不得知道记录的内容——它为一个从不检视的类型
// 搬运字节。
//
// Path safety and atomic writes are implemented here rather than shared with a
// host's own filesystem helpers: a core package cannot import an application,
// and a store that reused the application's escaping would be relying on a
// module it must not depend on.
//
// 路径安全与原子写入在此实现，而非与宿主自有的文件系统辅助共享：核心包无法 import
// 应用，而复用应用转义逻辑的 store 等于依赖一个它不该依赖的模块。
package sessionfs

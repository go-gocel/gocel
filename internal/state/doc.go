// Package state implements contract.StateManager: the session's shared key-value state.
//
// It is one of the kernel's mechanisms. Each mechanism lives in its own package
// so a reader can answer "what does this do" from the import path alone, and so
// mechanisms depend on each other only through contract.
//
// 包 state 实现 contract.StateManager：会话共享的键值状态。
//
// 它是内核的一个机制件。每个机制件独占一个包，使读者单看 import 路径即可回答
// 「它做什么」，并使机制件之间只经 contract 互相依赖。
package state

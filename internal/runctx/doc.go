// Package runctx implements contract.RunContext: one turn's identity, workspace, and resources.
//
// It is one of the kernel's mechanisms. Each mechanism lives in its own package
// so a reader can answer "what does this do" from the import path alone, and so
// mechanisms depend on each other only through contract.
//
// 包 runctx 实现 contract.RunContext：单次运行的身份、工作区与资源。
//
// 它是内核的一个机制件。每个机制件独占一个包，使读者单看 import 路径即可回答
// 「它做什么」，并使机制件之间只经 contract 互相依赖。
package runctx

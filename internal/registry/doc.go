// Package registry implements contract.Registry: the mutable callable set the assembly writes through.
//
// It is one of the kernel's mechanisms. Each mechanism lives in its own package
// so a reader can answer "what does this do" from the import path alone, and so
// mechanisms depend on each other only through contract.
//
// 包 registry 实现 contract.Registry：组装写入的可变可调用集。
//
// 它是内核的一个机制件。每个机制件独占一个包，使读者单看 import 路径即可回答
// 「它做什么」，并使机制件之间只经 contract 互相依赖。
package registry

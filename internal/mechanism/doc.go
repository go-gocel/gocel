// Package assembly implements contract.Wiring: materializes the concrete mechanisms and per-run objects.
//
// It is one of the kernel's mechanisms. Each mechanism lives in its own package
// so a reader can answer "what does this do" from the import path alone, and so
// mechanisms depend on each other only through contract.
//
// 包 assembly 实现 contract.Wiring：物化具体机制与 per-run 对象。
//
// 它是内核的一个机制件。每个机制件独占一个包，使读者单看 import 路径即可回答
// 「它做什么」，并使机制件之间只经 contract 互相依赖。
package mechanism

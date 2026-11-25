// Package engine holds the built-in ReAct kernel implementation: it decides
// when to call each capability of contract.Ports (think, call tools, think
// again), while the capabilities themselves are implemented by the sibling
// packages under internal/. The Kernel contract lives in contract; this
// internal package owns the concrete loop, so no code outside this module can
// name the type.
//
// 包 engine 持有内置 ReAct 内核实现：它决定何时调用各项 runtime 能力（想、
// 调工具、再想），而能力本身由 internal/ 下的兄弟包实现。Kernel 契约定义在
// contract；本 internal 包持有具体循环，模块外代码无法命名该类型。
package engine

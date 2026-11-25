// Package internal restricts the subtree beneath it to importers inside this
// module. The kernel implementation lives here: it is reachable only by in-tree
// packages, so nothing outside the module can reach into kernel internals —
// even by accident — and every external consumer must go through the public
// contracts in contract.
//
// The subtree is one package per mechanism, each implementing exactly one
// contract interface:
//
//	channel   contract.Channel         the address-free message channel
//	registry  contract.Registry        the mutable callable set
//	state     contract.StateManager    shared key-value state
//	hooks     contract.Registrar       the interceptor collection
//	conversation contract.Conversation  the live message history
//	runctx    contract.RunContext      one turn's identity and resources
//	executor  contract.Ports           the per-turn capability set
//	assembly  contract.Wiring          materializes all of the above
//	stepindex (no contract)            the loop step cursor, a context value
//	engine    contract.Kernel          the ReAct loop driving Ports
//
// Per-mechanism packages keep the import path honest: "what does this do" is
// answerable from the path, and mechanisms meet only in contract. stepindex
// sits below executor and hooks because both read the step cursor.
//
// Package internal 把其下的子树限制为本模块内的导入者可达。内核实现居于此处：
// 它只对树内包可达，模块外的任何消费者即便无心也无法深入内核内部，只能经由
// contract 中的公开契约。
//
// 子树按机制分包，每包恰好实现一个契约接口（见上表）。stepindex 不在表中，因为
// 它不是契约实现：它是 executor 写入、hooks 读取的步骤游标上下文值，故位于二者
// 之下。
package internal

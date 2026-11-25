package shell

import (
	"github.com/go-gocel/gocel/contract"
	"github.com/go-gocel/gocel/internal/mechanism"
)

// Tests build the same mechanisms a session does, through the public
// contract.Wiring port, so no test reaches into the kernel's internal
// implementation.
//
// 测试经公开的 contract.Wiring 端口构建与会话相同的机制，故没有测试伸入内核的
// 内部实现。
var wiring contract.Wiring = mechanism.Assemble{}

// newRunContext builds a per-run environment through the public wiring port.
func newRunContext(spec contract.RunContextSpec) contract.RunContext {
	return wiring.NewRunContext(spec)
}

package shell

import (
	"context"

	"github.com/go-gocel/gocel/contract"
	"github.com/go-gocel/gocel/internal/mechanism"
	"github.com/go-gocel/gocel/protocol"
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

// capRunContext is a minimal RunContext whose Workspace() returns the given
// non-nil workspace; every other method reports a neutral value.
type capRunContext struct {
	ws contract.Workspace
}

func (c *capRunContext) Invocation() string            { return "inv" }
func (c *capRunContext) SessionID() string             { return "sess" }
func (c *capRunContext) RunPath() string               { return "agent" }
func (c *capRunContext) Workspace() contract.Workspace { return c.ws }
func (c *capRunContext) State() contract.StateManager  { return nil }
func (c *capRunContext) Channel() contract.Channel     { return nil }
func (c *capRunContext) Facts() protocol.RuntimeFacts  { return protocol.RuntimeFacts{} }
func (c *capRunContext) Policy() contract.Policy       { return contract.AllowAllEffects{} }
func (c *capRunContext) Sampler() contract.Sampler     { return nil }
func (c *capRunContext) Phase() contract.Phase         { return contract.PhaseRunning }
func (c *capRunContext) SetPhase(contract.Phase)       {}
func (c *capRunContext) RequestInput(context.Context, protocol.PendingInput) (protocol.Inbound, error) {
	return protocol.Inbound{}, contract.ErrInputUnavailable
}
func (c *capRunContext) Pending() (protocol.PendingInput, bool) {
	return protocol.PendingInput{}, false
}
func (c *capRunContext) Emit(_ context.Context, ev *protocol.Frame) bool { return true }

var _ contract.RunContext = (*capRunContext)(nil)

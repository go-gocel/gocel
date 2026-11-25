package contract_test

import (
	"context"
	"testing"

	"github.com/go-gocel/gocel/contract"
	"github.com/go-gocel/gocel/protocol"
)

// stubRunContext is a minimal L1 RunContext used to pin the Kernel port shape.
type stubRunContext struct {
	frames []*protocol.Frame
}

func (s *stubRunContext) Invocation() string            { return "inv" }
func (s *stubRunContext) SessionID() string             { return "sess" }
func (s *stubRunContext) RunPath() string               { return "agent" }
func (s *stubRunContext) Workspace() contract.Workspace { return nil }
func (s *stubRunContext) State() contract.StateManager  { return nil }
func (s *stubRunContext) Channel() contract.Channel     { return nil }
func (s *stubRunContext) Facts() protocol.RuntimeFacts  { return protocol.RuntimeFacts{} }
func (s *stubRunContext) Policy() contract.Policy       { return contract.AllowAllEffects{} }
func (s *stubRunContext) Sampler() contract.Sampler     { return nil }
func (s *stubRunContext) Phase() contract.Phase         { return contract.PhaseRunning }
func (s *stubRunContext) SetPhase(contract.Phase)       {}
func (s *stubRunContext) RequestInput(context.Context, protocol.PendingInput) (protocol.Inbound, error) {
	return protocol.Inbound{}, contract.ErrInputUnavailable
}
func (s *stubRunContext) Pending() (protocol.PendingInput, bool) {
	return protocol.PendingInput{}, false
}
func (s *stubRunContext) Emit(_ context.Context, ev *protocol.Frame) bool {
	s.frames = append(s.frames, ev)
	return true
}

var _ contract.RunContext = (*stubRunContext)(nil)

// TestKernelPortCarriesRunContextExplicitly pins the P1 contract: the Kernel
// port receives the per-run RunContext explicitly, and a KernelFunc adapts a
// plain function with that shape.
func TestKernelPortCarriesRunContextExplicitly(t *testing.T) {
	rc := &stubRunContext{}
	var seenRunCtx contract.RunContext
	var k contract.Kernel = contract.KernelFunc(func(
		ctx context.Context,
		runCtx contract.RunContext,
		ports contract.Ports,
		input *contract.KernelInput,
	) *protocol.Result {
		seenRunCtx = runCtx
		return &protocol.Result{Reason: protocol.TerminateFinished}
	})

	res := k.Run(context.Background(), rc, nil, nil)
	if seenRunCtx != rc {
		t.Fatalf("kernel did not receive the run context: got %v want %v", seenRunCtx, rc)
	}
	if res == nil || res.Reason != protocol.TerminateFinished {
		t.Fatalf("unexpected result: %+v", res)
	}
}

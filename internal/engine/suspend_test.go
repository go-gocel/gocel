package engine

import (
	"context"
	"errors"
	"testing"

	"github.com/go-gocel/gocel/contract"
	internalchannel "github.com/go-gocel/gocel/internal/channel"
	internalrunctx "github.com/go-gocel/gocel/internal/runctx"
	"github.com/go-gocel/gocel/protocol"
)

// suspendResolver is a persistent-style HITL strategy: it never blocks, it
// records nothing itself and simply reports that the run must suspend.
type suspendResolver struct{ calls int }

func (r *suspendResolver) ResolveInput(context.Context, contract.RunContext, protocol.PendingInput) (protocol.Inbound, error) {
	r.calls++
	return protocol.Inbound{}, contract.ErrInputSuspended
}

// suspendPorts is a Ports whose tool phase asks for input. It fails the model
// call with a tool call so the loop enters the tool phase.
type suspendPorts struct {
	execCalls  int
	modelCalls int
}

func (p *suspendPorts) CallModel(context.Context, contract.RunContext, []*protocol.Message, ...protocol.GenOption) (*protocol.Message, *protocol.TokenUsage, error) {
	p.modelCalls++
	return &protocol.Message{
		Role:      protocol.RoleAssistant,
		ToolCalls: []protocol.Call{{ID: "call-1", Type: "function", Function: protocol.ToolCallFunction{Name: "danger", Arguments: "{}"}}},
	}, nil, nil
}

func (p *suspendPorts) CallModelStream(context.Context, contract.RunContext, []*protocol.Message, ...protocol.GenOption) (protocol.StreamReader, error) {
	return nil, errors.New("stream not used")
}

func (p *suspendPorts) ExecTools(ctx context.Context, runCtx contract.RunContext, _ []*protocol.Call) ([]*protocol.Message, error) {
	p.execCalls++
	_, _ = runCtx.RequestInput(ctx, protocol.PendingInput{Kind: protocol.InputKindApproval, Tool: "danger"})
	return nil, nil
}

func (p *suspendPorts) CountTokens(context.Context, []*protocol.Message, ...protocol.GenOption) (int, error) {
	return 0, nil
}

func (p *suspendPorts) ListTools(context.Context) []contract.Callable { return nil }

func (p *suspendPorts) State() contract.StateManager { return nil }

func (p *suspendPorts) RunStep(ctx context.Context, _ contract.RunContext, info *protocol.StepInfo, body func(context.Context, *protocol.StepInfo) (context.Context, *protocol.StepInfo, error)) (context.Context, *protocol.StepInfo, error) {
	return body(ctx, info)
}

// TestReact_SuspendsAwaitingInput pins the P7 concept: a tool phase that parks
// on a suspending strategy ends the run in the non-terminal awaiting-input
// state — not an error, and with the pending request still authoritative.
func TestReact_SuspendsAwaitingInput(t *testing.T) {
	ports := &suspendPorts{}
	resolver := &suspendResolver{}
	ch := internalchannel.New()
	runCtx := internalrunctx.New("sess", "inv-1", "agent", nil, nil, ch, nil,
		internalrunctx.WithInputResolver(resolver))

	res := New().Run(context.Background(), runCtx, ports, &contract.KernelInput{
		AgentName:    "t",
		Conversation: newMemConversation(),
		Input:        []*protocol.Message{protocol.NewUserMessage("go")},
	})

	if res.Err != nil {
		t.Fatalf("suspension must not be an error, got %v", res.Err)
	}
	if res.Reason != protocol.TerminateAwaitingInput {
		t.Fatalf("Reason = %v, want TerminateAwaitingInput", res.Reason)
	}
	if got := runCtx.Phase(); got != contract.PhaseAwaitingInput {
		t.Fatalf("phase = %q, want %q", got, contract.PhaseAwaitingInput)
	}
	if _, ok := runCtx.Pending(); !ok {
		t.Fatal("pending request must remain recorded while suspended")
	}
	if resolver.calls != 1 {
		t.Fatalf("resolver calls = %d, want 1", resolver.calls)
	}
}

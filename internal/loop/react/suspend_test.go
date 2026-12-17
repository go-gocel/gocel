package react

import (
	"context"
	"errors"
		"github.com/go-gocel/gocel/internal/event"
	loopports "github.com/go-gocel/gocel/internal/loop/ports"
	"github.com/go-gocel/gocel/internal/loop/runctx"
	"github.com/go-gocel/gocel/internal/loop/state"
	"github.com/go-gocel/gocel/internal/model"
	"github.com/go-gocel/gocel/internal/session"
	"github.com/go-gocel/gocel/internal/tools"
	"testing"

	"github.com/go-gocel/gocel/internal/channel"
)

// suspendResolver is a persistent-style HITL strategy: it never blocks, it
// records nothing itself and simply reports that the run must suspend.
type suspendResolver struct{ calls int }

func (r *suspendResolver) ResolveInput(context.Context, runctx.Run, event.PendingInput) (event.Inbound, error) {
	r.calls++
	return event.Inbound{}, runctx.ErrInputSuspended
}

// suspendPorts is a loopports.Ports whose tool phase asks for input. It fails the model
// call with a tool call so the loop enters the tool phase.
type suspendPorts struct {
	execCalls  int
	modelCalls int
}

func (p *suspendPorts) CallModel(context.Context, runctx.RunContext, []*model.Message, ...model.GenOption) (*model.Message, *model.TokenUsage, error) {
	p.modelCalls++
	return &model.Message{
		Role:      model.RoleAssistant,
		ToolCalls: []model.Call{{ID: "call-1", Type: "function", Function: model.ToolCallFunction{Name: "danger", Arguments: "{}"}}},
	}, nil, nil
}

func (p *suspendPorts) CallModelStream(context.Context, runctx.RunContext, []*model.Message, ...model.GenOption) (model.StreamReader, error) {
	return nil, errors.New("stream not used")
}

func (p *suspendPorts) ExecTools(ctx context.Context, runCtx runctx.RunContext, _ []*model.Call) ([]*model.Message, error) {
	p.execCalls++
	_, _ = runCtx.RequestInput(ctx, event.PendingInput{Kind: "approval", Tool: "danger"})
	return nil, nil
}

func (p *suspendPorts) CountTokens(context.Context, []*model.Message, ...model.GenOption) (int, error) {
	return 0, nil
}

func (p *suspendPorts) ListTools(context.Context) []tools.Callable { return nil }

func (p *suspendPorts) State() state.StateManager { return nil }

func (p *suspendPorts) RunStep(ctx context.Context, _ runctx.RunContext, info *loopports.StepInfo, body func(context.Context, *loopports.StepInfo) (context.Context, *loopports.StepInfo, error)) (context.Context, *loopports.StepInfo, error) {
	return body(ctx, info)
}

// TestReact_SuspendsAwaitingInput pins the P7 concept: a tool phase that parks
// on a suspending strategy ends the run in the non-terminal awaiting-input
// state — not an error, and with the pending request still authoritative.
func TestReact_SuspendsAwaitingInput(t *testing.T) {
	ports := &suspendPorts{}
	resolver := &suspendResolver{}
	ch := channel.New()
	runCtx := runctx.NewRunContext(runctx.Params{SessionID: "sess", Invocation: "inv-1", RunPath: "agent", Channel: ch},
		runctx.WithInputResolver(resolver))

	res := NewReact().Run(context.Background(), runCtx, ports, &KernelInput{
		AgentName:    "t",
		Conversation: newMemConversation(),
		Input:        []*model.Message{model.NewUserMessage("go")},
	})

	if res.Err != nil {
		t.Fatalf("suspension must not be an error, got %v", res.Err)
	}
	if res.Reason != session.TerminateAwaitingInput {
		t.Fatalf("Reason = %v, want TerminateAwaitingInput", res.Reason)
	}
	if got := runCtx.Phase(); got != runctx.PhaseAwaitingInput {
		t.Fatalf("phase = %q, want %q", got, runctx.ErrInputSuspended)
	}
	if _, ok := runCtx.Pending(); !ok {
		t.Fatal("pending request must remain recorded while suspended")
	}
	if resolver.calls != 1 {
		t.Fatalf("resolver calls = %d, want 1", resolver.calls)
	}
}

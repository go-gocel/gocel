package engine

import (
	"context"
	"testing"

	"github.com/go-gocel/gocel/contract"
	"github.com/go-gocel/gocel/protocol"
)

// resumePorts records which tool calls the loop hands to the tool phase and
// returns a plain assistant answer on the first model call, so the run can
// finish after the pending tool executes.
type resumePorts struct {
	modelCalls int
	gotCalls   []string
}

func (p *resumePorts) CallModel(_ context.Context, _ contract.RunContext, _ []*protocol.Message, _ ...protocol.GenOption) (*protocol.Message, *protocol.TokenUsage, error) {
	p.modelCalls++
	return &protocol.Message{Role: protocol.RoleAssistant, Content: "done"}, nil, nil
}

func (p *resumePorts) CallModelStream(context.Context, contract.RunContext, []*protocol.Message, ...protocol.GenOption) (protocol.StreamReader, error) {
	return nil, nil
}

func (p *resumePorts) ExecTools(_ context.Context, _ contract.RunContext, calls []*protocol.Call) ([]*protocol.Message, error) {
	msgs := make([]*protocol.Message, 0, len(calls))
	for _, c := range calls {
		p.gotCalls = append(p.gotCalls, c.Function.Name)
		msgs = append(msgs, protocol.NewToolMessage("ok", c.ID, c.Function.Name))
	}
	return msgs, nil
}

func (p *resumePorts) CountTokens(context.Context, []*protocol.Message, ...protocol.GenOption) (int, error) {
	return 0, nil
}

func (p *resumePorts) ListTools(context.Context) []contract.Callable { return nil }

func (p *resumePorts) State() contract.StateManager { return nil }

func (p *resumePorts) RunStep(ctx context.Context, _ contract.RunContext, info *protocol.StepInfo, body func(context.Context, *protocol.StepInfo) (context.Context, *protocol.StepInfo, error)) (context.Context, *protocol.StepInfo, error) {
	return body(ctx, info)
}

// TestReact_ResumesPendingToolCalls pins the P7 resume position: when the
// conversation already carries an assistant tool-call message, the loop
// executes the calls that have no result yet BEFORE calling the model — the
// single-source position rule a resumed run relies on. A call that already has
// a result is not re-executed.
func TestReact_ResumesPendingToolCalls(t *testing.T) {
	conv := newMemConversation()
	conv.Append(
		protocol.NewUserMessage("go"),
		&protocol.Message{
			Role: protocol.RoleAssistant,
			ToolCalls: []protocol.Call{
				{ID: "c1", Type: "function", Function: protocol.ToolCallFunction{Name: "read", Arguments: "{}"}},
				{ID: "c2", Type: "function", Function: protocol.ToolCallFunction{Name: "write", Arguments: "{}"}},
			},
		},
		protocol.NewToolMessage("already done", "c1", "read"),
	)

	ports := &resumePorts{}
	res := New().Run(context.Background(), nil, ports, &contract.KernelInput{
		AgentName:    "t",
		Conversation: conv,
	})

	if res.Err != nil {
		t.Fatalf("Run err = %v", res.Err)
	}
	if res.Reason != protocol.TerminateFinished {
		t.Fatalf("Reason = %v, want TerminateFinished", res.Reason)
	}
	if len(ports.gotCalls) != 1 || ports.gotCalls[0] != "write" {
		t.Fatalf("ExecTools calls = %v, want [write] (c1 already has a result)", ports.gotCalls)
	}
	if ports.modelCalls != 1 {
		t.Fatalf("modelCalls = %d, want 1 (model is called only after the pending call)", ports.modelCalls)
	}
}

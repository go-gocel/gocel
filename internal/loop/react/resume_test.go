package react

import (
	"context"
	loopports "github.com/go-gocel/gocel/internal/loop/ports"
	"github.com/go-gocel/gocel/internal/loop/runctx"
	"github.com/go-gocel/gocel/internal/loop/state"
	"github.com/go-gocel/gocel/internal/model"
	"github.com/go-gocel/gocel/internal/session"
	"github.com/go-gocel/gocel/internal/tools"
	"testing"
)

// resumePorts records which tool calls the loop hands to the tool phase and
// returns a plain assistant answer on the first model call, so the run can
// finish after the pending tool executes.
type resumePorts struct {
	modelCalls int
	gotCalls   []string
}

func (p *resumePorts) CallModel(_ context.Context, _ runctx.RunContext, _ []*model.Message, _ ...model.GenOption) (*model.Message, *model.TokenUsage, error) {
	p.modelCalls++
	return &model.Message{Role: model.RoleAssistant, Content: "done"}, nil, nil
}

func (p *resumePorts) CallModelStream(context.Context, runctx.RunContext, []*model.Message, ...model.GenOption) (model.StreamReader, error) {
	return nil, nil
}

func (p *resumePorts) ExecTools(_ context.Context, _ runctx.RunContext, calls []*model.Call) ([]*model.Message, error) {
	msgs := make([]*model.Message, 0, len(calls))
	for _, c := range calls {
		p.gotCalls = append(p.gotCalls, c.Function.Name)
		msgs = append(msgs, model.NewToolMessage("ok", c.ID, c.Function.Name))
	}
	return msgs, nil
}

func (p *resumePorts) CountTokens(context.Context, []*model.Message, ...model.GenOption) (int, error) {
	return 0, nil
}

func (p *resumePorts) ListTools(context.Context) []tools.Callable { return nil }

func (p *resumePorts) State() state.StateManager { return nil }

func (p *resumePorts) RunStep(ctx context.Context, _ runctx.RunContext, info *loopports.StepInfo, body func(context.Context, *loopports.StepInfo) (context.Context, *loopports.StepInfo, error)) (context.Context, *loopports.StepInfo, error) {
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
		model.NewUserMessage("go"),
		&model.Message{
			Role: model.RoleAssistant,
			ToolCalls: []model.Call{
				{ID: "c1", Type: "function", Function: model.ToolCallFunction{Name: "read", Arguments: "{}"}},
				{ID: "c2", Type: "function", Function: model.ToolCallFunction{Name: "write", Arguments: "{}"}},
			},
		},
		model.NewToolMessage("already done", "c1", "read"),
	)

	ports := &resumePorts{}
	res := NewReact().Run(context.Background(), nil, ports, &KernelInput{
		AgentName:    "t",
		Conversation: conv,
	})

	if res.Err != nil {
		t.Fatalf("Run err = %v", res.Err)
	}
	if res.Reason != session.TerminateFinished {
		t.Fatalf("Reason = %v, want TerminateFinished", res.Reason)
	}
	if len(ports.gotCalls) != 1 || ports.gotCalls[0] != "write" {
		t.Fatalf("ExecTools calls = %v, want [write] (c1 already has a result)", ports.gotCalls)
	}
	if ports.modelCalls != 1 {
		t.Fatalf("modelCalls = %d, want 1 (model is called only after the pending call)", ports.modelCalls)
	}
}

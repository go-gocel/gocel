package react

import (
	"context"
	"errors"
	loopports "github.com/go-gocel/gocel/internal/loop/ports"
	"github.com/go-gocel/gocel/internal/loop/runctx"
	"github.com/go-gocel/gocel/internal/loop/state"
	"github.com/go-gocel/gocel/internal/session"
	"github.com/go-gocel/gocel/internal/toolexec"
	"github.com/go-gocel/gocel/model"
	"github.com/go-gocel/gocel/tools"
	"strings"
	"testing"
)

// stopPorts is a loopports.Ports whose model call or tool phase raises a stop control
// signal, so the loop's orderly-stop path can be pinned at both interceptor
// positions.
//
// stopPorts 是一个 loopports.Ports，其模型调用或工具阶段抛出停止控制信号，使循环的有序停止
// 路径能在两个拦截器位置被钉住。
type stopPorts struct {
	fromModel bool
	fromTools bool
}

func (p *stopPorts) CallModel(context.Context, runctx.RunContext, []*model.Message, ...model.GenOption) (*model.Message, *model.TokenUsage, error) {
	if p.fromModel {
		return nil, nil, toolexec.StopRun("guard: budget")
	}
	return &model.Message{
		Role:      model.RoleAssistant,
		ToolCalls: []model.Call{{ID: "call-1", Type: "function", Function: model.ToolCallFunction{Name: "danger", Arguments: "{}"}}},
	}, nil, nil
}

func (p *stopPorts) CallModelStream(context.Context, runctx.RunContext, []*model.Message, ...model.GenOption) (model.StreamReader, error) {
	return nil, errors.New("stream not used")
}

func (p *stopPorts) ExecTools(context.Context, runctx.RunContext, []*model.Call) ([]*model.Message, error) {
	if p.fromTools {
		return nil, toolexec.StopRun("guard: budget")
	}
	return nil, nil
}

func (p *stopPorts) CountTokens(context.Context, []*model.Message, ...model.GenOption) (int, error) {
	return 0, nil
}

func (p *stopPorts) ListTools(context.Context) []tools.Callable { return nil }

func (p *stopPorts) State() state.StateManager { return nil }

func (p *stopPorts) RunStep(ctx context.Context, _ runctx.RunContext, info *loopports.StepInfo, body func(context.Context, *loopports.StepInfo) (context.Context, *loopports.StepInfo, error)) (context.Context, *loopports.StepInfo, error) {
	return body(ctx, info)
}

// TestReact_StopsOrderly pins ④: a StopError raised by an interceptor — at
// either the model or the tool position — ends the loop with TerminateAborted
// and the reason carried to the caller, distinct from a failure. This is the
// honest replacement for the old step-continue abort: an intentional halt no
// longer masquerades as a crash.
//
// TestReact_StopsOrderly 钉住 ④：拦截器在模型位或工具位抛出的 StopError 以
// TerminateAborted 结束循环，原因传给调用方，区别于失败。这是旧的 step-continue
// 中止的诚实替代：有意停止不再伪装成崩溃。
func TestReact_StopsOrderly(t *testing.T) {
	for _, tc := range []struct {
		name  string
		ports *stopPorts
	}{
		{"model position", &stopPorts{fromModel: true}},
		{"tool position", &stopPorts{fromTools: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runCtx := runctx.NewRunContext(runctx.Params{SessionID: "sess", Invocation: "inv-1", RunPath: "agent"})
			res := NewReact().Run(context.Background(), runCtx, tc.ports, &KernelInput{
				AgentName:    "t",
				Conversation: newMemConversation(),
				Input:        []*model.Message{model.NewUserMessage("go")},
			})

			if res.Reason != session.TerminateAborted {
				t.Fatalf("Reason = %v, want TerminateAborted (err=%v)", res.Reason, res.Err)
			}
			if res.Err == nil || !strings.Contains(res.Err.Error(), "guard: budget") {
				t.Fatalf("Err = %v, want it to carry the stop reason", res.Err)
			}
		})
	}
}

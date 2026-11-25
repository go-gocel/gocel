package engine

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/go-gocel/gocel/contract"
	internalrunctx "github.com/go-gocel/gocel/internal/runctx"
	"github.com/go-gocel/gocel/protocol"
)

// stopPorts is a Ports whose model call or tool phase raises a stop control
// signal, so the loop's orderly-stop path can be pinned at both interceptor
// positions.
//
// stopPorts 是一个 Ports，其模型调用或工具阶段抛出停止控制信号，使循环的有序停止
// 路径能在两个拦截器位置被钉住。
type stopPorts struct {
	fromModel bool
	fromTools bool
}

func (p *stopPorts) CallModel(context.Context, contract.RunContext, []*protocol.Message, ...protocol.GenOption) (*protocol.Message, *protocol.TokenUsage, error) {
	if p.fromModel {
		return nil, nil, contract.StopRun("guard: budget")
	}
	return &protocol.Message{
		Role:      protocol.RoleAssistant,
		ToolCalls: []protocol.Call{{ID: "call-1", Type: "function", Function: protocol.ToolCallFunction{Name: "danger", Arguments: "{}"}}},
	}, nil, nil
}

func (p *stopPorts) CallModelStream(context.Context, contract.RunContext, []*protocol.Message, ...protocol.GenOption) (protocol.StreamReader, error) {
	return nil, errors.New("stream not used")
}

func (p *stopPorts) ExecTools(context.Context, contract.RunContext, []*protocol.Call) ([]*protocol.Message, error) {
	if p.fromTools {
		return nil, contract.StopRun("guard: budget")
	}
	return nil, nil
}

func (p *stopPorts) CountTokens(context.Context, []*protocol.Message, ...protocol.GenOption) (int, error) {
	return 0, nil
}

func (p *stopPorts) ListTools(context.Context) []contract.Callable { return nil }

func (p *stopPorts) State() contract.StateManager { return nil }

func (p *stopPorts) RunStep(ctx context.Context, _ contract.RunContext, info *protocol.StepInfo, body func(context.Context, *protocol.StepInfo) (context.Context, *protocol.StepInfo, error)) (context.Context, *protocol.StepInfo, error) {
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
			runCtx := internalrunctx.New("sess", "inv-1", "agent", nil, nil, nil, nil)
			res := New().Run(context.Background(), runCtx, tc.ports, &contract.KernelInput{
				AgentName:    "t",
				Conversation: newMemConversation(),
				Input:        []*protocol.Message{protocol.NewUserMessage("go")},
			})

			if res.Reason != protocol.TerminateAborted {
				t.Fatalf("Reason = %v, want TerminateAborted (err=%v)", res.Reason, res.Err)
			}
			if res.Err == nil || !strings.Contains(res.Err.Error(), "guard: budget") {
				t.Fatalf("Err = %v, want it to carry the stop reason", res.Err)
			}
		})
	}
}

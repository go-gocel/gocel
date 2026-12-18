package exec

import (
	"context"
	"github.com/go-gocel/gocel/extension"
	"github.com/go-gocel/gocel/internal/loop/ports"
	"github.com/go-gocel/gocel/internal/loop/registry"
	"github.com/go-gocel/gocel/internal/loop/runctx"
	"github.com/go-gocel/gocel/model"
	"testing"
)

// simpleTool is a no-op tool for correlation tests.
type simpleTool struct{}

func (t *simpleTool) Name() string           { return "noop" }
func (t *simpleTool) Description() string    { return "noop test tool" }
func (t *simpleTool) Schema() map[string]any { return map[string]any{"type": "object"} }
func (t *simpleTool) Meta() extension.ToolMeta {
	return extension.ToolMeta{Kind: extension.ToolKindFunction}
}
func (t *simpleTool) Run(context.Context, extension.Run, string) (string, error) {
	return "ok", nil
}

// newCorrRuntime builds an executor whose per-turn RunContext carries the given
// agent name and invocation id, plus a context that carries the same RunContext.
//
// newCorrRuntime 构建执行器：其 per-turn RunContext 携带给定 agent 名与 invocation
// id，并返回携带同一 RunContext 的 context。
func newCorrRuntime(agentName, invocation string, callables ...extension.Callable) (*Executor, runctx.RunContext, context.Context) {
	env := runctx.NewRunContext(runctx.Params{SessionID: "sess", Invocation: invocation, RunPath: agentName})
	rt := NewExecutor(&mockModel{}, registry.NewRegistry(callables),
		WithAgentName(agentName))
	return rt, env, context.Background()
}

// TestModelCallInterceptor_CarriesCorrelation verifies the model-call
// interceptor sees the full InvocationID/AgentName/StepIndex correlation on
// its Call envelope.
func TestModelCallInterceptor_CarriesCorrelation(t *testing.T) {
	rt, env, ctx := newCorrRuntime("agent-a", "inv-a")
	var ctx2 context.Context
	_, _, _ = rt.RunStep(ctx, env, &ports.StepInfo{StepIndex: 2}, func(c context.Context, info *ports.StepInfo) (context.Context, *ports.StepInfo, error) {
		ctx2 = c
		return c, info, nil
	})

	var callInfo *extension.Call
	rt.OnInterceptor(func(ctx context.Context, runCtx extension.Run, call *extension.Call, next extension.Next) (*extension.CallResult, error) {
		if call.Kind == extension.CallKindModel {
			callInfo = call
		}
		return next(ctx, call)
	})

	if _, _, err := rt.CallModel(ctx2, env, []*model.Message{model.NewUserMessage("hi")}); err != nil {
		t.Fatalf("CallModel: %v", err)
	}

	if callInfo == nil {
		t.Fatal("interceptor: call is nil")
	}
	if callInfo.InvocationID != "inv-a" {
		t.Fatalf("InvocationID = %q, want inv-a", callInfo.InvocationID)
	}
	if callInfo.AgentName != "agent-a" {
		t.Fatalf("AgentName = %q, want agent-a", callInfo.AgentName)
	}
	if callInfo.StepIndex != 2 {
		t.Fatalf("StepIndex = %d, want 2", callInfo.StepIndex)
	}
}

// TestToolCallInterceptor_CarriesCorrelation verifies tool interceptors see the
// full correlation on the Call envelope.
func TestToolCallInterceptor_CarriesCorrelation(t *testing.T) {
	rt, env, ctx := newCorrRuntime("agent-b", "inv-b", &simpleTool{})
	var ctx2 context.Context
	_, _, _ = rt.RunStep(ctx, env, &ports.StepInfo{StepIndex: 4}, func(c context.Context, info *ports.StepInfo) (context.Context, *ports.StepInfo, error) {
		ctx2 = c
		return c, info, nil
	})

	var callInfo *extension.Call
	rt.OnInterceptor(func(ctx context.Context, runCtx extension.Run, call *extension.Call, next extension.Next) (*extension.CallResult, error) {
		if call.Kind == extension.CallKindTool {
			callInfo = call
		}
		return next(ctx, call)
	})

	msgs, _ := rt.ExecTools(ctx2, env, []*model.Call{
		{ID: "c1", Type: "function", Function: model.ToolCallFunction{Name: "noop", Arguments: "{}"}},
	})
	if len(msgs) != 1 {
		t.Fatalf("ExecTools returned %d messages, want 1", len(msgs))
	}

	if callInfo == nil {
		t.Fatal("interceptor: call is nil")
	}
	if callInfo.InvocationID != "inv-b" {
		t.Fatalf("InvocationID = %q, want inv-b", callInfo.InvocationID)
	}
	if callInfo.AgentName != "agent-b" {
		t.Fatalf("AgentName = %q, want agent-b", callInfo.AgentName)
	}
	if callInfo.StepIndex != 4 {
		t.Fatalf("StepIndex = %d, want 4", callInfo.StepIndex)
	}
	if callInfo.Name != "noop" || callInfo.ID != "c1" {
		t.Fatalf("call identity = (%q,%q), want (noop,c1)", callInfo.Name, callInfo.ID)
	}
}

// TestModelInterceptor_WithoutStep_HasStepIndexMinusOne verifies calls outside
// a step loop carry StepIndex -1 (unknown) instead of a bogus step number.
func TestModelInterceptor_WithoutStep_HasStepIndexMinusOne(t *testing.T) {
	rt, env, ctx := newCorrRuntime("agent-c", "inv-c")

	var info *extension.Call
	rt.OnInterceptor(func(ctx context.Context, runCtx extension.Run, call *extension.Call, next extension.Next) (*extension.CallResult, error) {
		if call.Kind == extension.CallKindModel {
			info = call
		}
		return next(ctx, call)
	})

	if _, _, err := rt.CallModel(ctx, env, []*model.Message{model.NewUserMessage("hi")}); err != nil {
		t.Fatalf("CallModel: %v", err)
	}
	if info == nil {
		t.Fatal("call is nil")
	}
	if info.StepIndex != -1 {
		t.Fatalf("StepIndex = %d, want -1", info.StepIndex)
	}
	if info.InvocationID != "inv-c" {
		t.Fatalf("InvocationID = %q, want inv-c", info.InvocationID)
	}
	if info.AgentName != "agent-c" {
		t.Fatalf("AgentName = %q, want agent-c", info.AgentName)
	}
}

// Decision identity/observation is covered in decisionprop_internal_test.go,
// which exercises the hooks layer directly and asserts the emitted frame.

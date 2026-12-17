package exec

import (
	"context"
	"github.com/go-gocel/gocel/internal/admission"
	"github.com/go-gocel/gocel/internal/loop/registry"
	"github.com/go-gocel/gocel/internal/model"
	"github.com/go-gocel/gocel/internal/tools"
	"testing"
)

// stubEffectTool declares EffectWrite so interceptors can observe the filled
// effects at the tool-call boundary.
type stubEffectTool struct{}

func (stubEffectTool) Name() string           { return "stub_write" }
func (stubEffectTool) Description() string    { return "stub" }
func (stubEffectTool) Schema() map[string]any { return nil }
func (stubEffectTool) Run(context.Context, tools.Run, string) (string, error) {
	return "ok", nil
}
func (stubEffectTool) Meta() tools.ToolMeta {
	return tools.ToolMeta{Effects: []admission.Effect{admission.EffectWrite}}
}

func TestToolCallInterceptor_ReceivesDeclaredEffects(t *testing.T) {
	reg := registry.NewRegistry([]tools.Callable{stubEffectTool{}})
	rt := NewExecutor(nil, reg)

	var got []admission.Effect
	rt.OnInterceptor(func(ctx context.Context, runCtx tools.Run, call *tools.Call, next tools.Next) (*tools.CallResult, error) {
		if call.Kind == tools.CallKindTool {
			got = call.Effects
		}
		return next(ctx, call)
	})

	rt.ExecTools(context.Background(), execCtx(), []*model.Call{{
		Type:     "function",
		ID:       "c1",
		Function: model.ToolCallFunction{Name: "stub_write", Arguments: "{}"},
	}})

	if len(got) != 1 || got[0] != admission.EffectWrite {
		t.Fatalf("interceptor effects = %v, want [EffectWrite]", got)
	}
}

// stubPlainTool declares nothing: interceptors must observe the conservative
// default (write + exec) — fail-closed for undeclared tools.
type stubPlainTool struct{}

func (stubPlainTool) Name() string           { return "stub_plain" }
func (stubPlainTool) Description() string    { return "stub" }
func (stubPlainTool) Schema() map[string]any { return nil }
func (stubPlainTool) Run(context.Context, tools.Run, string) (string, error) {
	return "ok", nil
}
func (stubPlainTool) Meta() tools.ToolMeta { return tools.ToolMeta{} }

func TestToolCallInterceptor_UndeclaredEffectsFallClosed(t *testing.T) {
	reg := registry.NewRegistry([]tools.Callable{stubPlainTool{}})
	rt := NewExecutor(nil, reg)

	var got []admission.Effect
	rt.OnInterceptor(func(ctx context.Context, runCtx tools.Run, call *tools.Call, next tools.Next) (*tools.CallResult, error) {
		if call.Kind == tools.CallKindTool {
			got = call.Effects
		}
		return next(ctx, call)
	})

	rt.ExecTools(context.Background(), execCtx(), []*model.Call{{
		Type:     "function",
		ID:       "c1",
		Function: model.ToolCallFunction{Name: "stub_plain", Arguments: "{}"},
	}})

	if len(got) != 2 || got[0] != admission.EffectWrite || got[1] != admission.EffectExec {
		t.Fatalf("interceptor effects = %v, want conservative [EffectWrite EffectExec]", got)
	}
}

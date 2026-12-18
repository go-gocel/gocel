package exec

import (
	"context"
	"github.com/go-gocel/gocel/admission"
	"github.com/go-gocel/gocel/extension"
	"github.com/go-gocel/gocel/internal/loop/registry"
	"github.com/go-gocel/gocel/model"
	"testing"
)

// stubEffectTool declares EffectWrite so interceptors can observe the filled
// effects at the tool-call boundary.
type stubEffectTool struct{}

func (stubEffectTool) Name() string           { return "stub_write" }
func (stubEffectTool) Description() string    { return "stub" }
func (stubEffectTool) Schema() map[string]any { return nil }
func (stubEffectTool) Run(context.Context, extension.Run, string) (string, error) {
	return "ok", nil
}
func (stubEffectTool) Meta() extension.ToolMeta {
	return extension.ToolMeta{Effects: []admission.Effect{admission.EffectWrite}}
}

func TestToolCallInterceptor_ReceivesDeclaredEffects(t *testing.T) {
	reg := registry.NewRegistry([]extension.Callable{stubEffectTool{}})
	rt := NewExecutor(nil, reg)

	var got []admission.Effect
	rt.OnInterceptor(func(ctx context.Context, runCtx extension.Run, call *extension.Call, next extension.Next) (*extension.CallResult, error) {
		if call.Kind == extension.CallKindTool {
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
func (stubPlainTool) Run(context.Context, extension.Run, string) (string, error) {
	return "ok", nil
}
func (stubPlainTool) Meta() extension.ToolMeta { return extension.ToolMeta{} }

func TestToolCallInterceptor_UndeclaredEffectsFallClosed(t *testing.T) {
	reg := registry.NewRegistry([]extension.Callable{stubPlainTool{}})
	rt := NewExecutor(nil, reg)

	var got []admission.Effect
	rt.OnInterceptor(func(ctx context.Context, runCtx extension.Run, call *extension.Call, next extension.Next) (*extension.CallResult, error) {
		if call.Kind == extension.CallKindTool {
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

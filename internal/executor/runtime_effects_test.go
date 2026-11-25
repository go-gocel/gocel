package executor

import (
	"context"
	contract "github.com/go-gocel/gocel/contract"
	"testing"

	"github.com/go-gocel/gocel/internal/registry"
	"github.com/go-gocel/gocel/protocol"
)

// stubEffectTool declares EffectWrite so interceptors can observe the filled
// effects at the tool-call boundary.
type stubEffectTool struct{}

func (stubEffectTool) Name() string           { return "stub_write" }
func (stubEffectTool) Description() string    { return "stub" }
func (stubEffectTool) Schema() map[string]any { return nil }
func (stubEffectTool) Run(context.Context, contract.RunContext, string) (string, error) {
	return "ok", nil
}
func (stubEffectTool) Meta() protocol.ToolMeta {
	return protocol.ToolMeta{Effects: []protocol.Effect{protocol.EffectWrite}}
}

func TestToolCallInterceptor_ReceivesDeclaredEffects(t *testing.T) {
	reg := registry.New([]contract.Callable{stubEffectTool{}})
	rt := New(nil, reg)

	var got []protocol.Effect
	rt.OnInterceptor(func(ctx context.Context, runCtx contract.RunContext, call *contract.Call, next contract.Next) (*contract.CallResult, error) {
		if call.Kind == contract.CallKindTool {
			got = call.Effects
		}
		return next(ctx, call)
	})

	rt.ExecTools(context.Background(), execCtx(), []*protocol.Call{{
		Type:     "function",
		ID:       "c1",
		Function: protocol.ToolCallFunction{Name: "stub_write", Arguments: "{}"},
	}})

	if len(got) != 1 || got[0] != protocol.EffectWrite {
		t.Fatalf("interceptor effects = %v, want [EffectWrite]", got)
	}
}

// stubPlainTool declares nothing: interceptors must observe the conservative
// default (write + exec) — fail-closed for undeclared tools.
type stubPlainTool struct{}

func (stubPlainTool) Name() string           { return "stub_plain" }
func (stubPlainTool) Description() string    { return "stub" }
func (stubPlainTool) Schema() map[string]any { return nil }
func (stubPlainTool) Run(context.Context, contract.RunContext, string) (string, error) {
	return "ok", nil
}
func (stubPlainTool) Meta() protocol.ToolMeta { return protocol.ToolMeta{} }

func TestToolCallInterceptor_UndeclaredEffectsFallClosed(t *testing.T) {
	reg := registry.New([]contract.Callable{stubPlainTool{}})
	rt := New(nil, reg)

	var got []protocol.Effect
	rt.OnInterceptor(func(ctx context.Context, runCtx contract.RunContext, call *contract.Call, next contract.Next) (*contract.CallResult, error) {
		if call.Kind == contract.CallKindTool {
			got = call.Effects
		}
		return next(ctx, call)
	})

	rt.ExecTools(context.Background(), execCtx(), []*protocol.Call{{
		Type:     "function",
		ID:       "c1",
		Function: protocol.ToolCallFunction{Name: "stub_plain", Arguments: "{}"},
	}})

	if len(got) != 2 || got[0] != protocol.EffectWrite || got[1] != protocol.EffectExec {
		t.Fatalf("interceptor effects = %v, want conservative [EffectWrite EffectExec]", got)
	}
}

package executor

import (
	"context"
	"errors"
	"strings"
	"testing"

	contract "github.com/go-gocel/gocel/contract"
	"github.com/go-gocel/gocel/internal/registry"
	"github.com/go-gocel/gocel/protocol"
)

// kernelSimpleTool is a no-op tool for tool-hook contract tests.
type kernelSimpleTool struct {
	name string
	desc string
}

func (t *kernelSimpleTool) Name() string           { return t.name }
func (t *kernelSimpleTool) Description() string    { return t.desc }
func (t *kernelSimpleTool) Schema() map[string]any { return map[string]any{"type": "object"} }
func (t *kernelSimpleTool) Meta() protocol.ToolMeta {
	return protocol.ToolMeta{}
}
func (t *kernelSimpleTool) Run(context.Context, contract.RunContext, string) (string, error) {
	return "ok", nil
}

// errModel always fails Generate; it drives the model-error propagation contract.
type errModel struct{}

func (m *errModel) Generate(context.Context, []*protocol.Message, ...protocol.GenOption) (*protocol.Message, *protocol.TokenUsage, error) {
	return nil, nil, errors.New("model failure")
}
func (m *errModel) Stream(context.Context, []*protocol.Message, ...protocol.GenOption) (protocol.StreamReader, error) {
	return nil, errors.New("model failure")
}
func (m *errModel) CountTokens(context.Context, []*protocol.Message, ...protocol.GenOption) (int, error) {
	return 0, nil
}

// TestExecTools_InterceptorBeforeToolCall_Blocks: an interceptor error yields
// a structured, identity-bearing blocked message.
func TestExecTools_InterceptorBeforeToolCall_Blocks(t *testing.T) {
	reg := registry.New([]contract.Callable{&kernelSimpleTool{name: "test_tool", desc: "a test tool"}})
	rt := New(nil, reg)

	rt.OnInterceptor(func(ctx context.Context, runCtx contract.RunContext, call *contract.Call, next contract.Next) (*contract.CallResult, error) {
		return nil, errors.New("blocked by test")
	})

	results, _ := rt.ExecTools(context.Background(), execCtx(), []*protocol.Call{
		{ID: "call_1", Type: "function", Function: protocol.ToolCallFunction{Name: "test_tool", Arguments: "{}"}},
	})
	if len(results) != 1 || results[0] == nil {
		t.Fatalf("expected 1 non-nil result, got %d", len(results))
	}
	msg := results[0]
	if msg.Role != protocol.RoleTool {
		t.Fatalf("role = %v, want tool", msg.Role)
	}
	if !strings.Contains(msg.Content, "blocked by test") {
		t.Fatalf("content = %q, want blocked error", msg.Content)
	}
	if msg.ToolCallID != "call_1" || msg.ToolName != "test_tool" {
		t.Fatalf("identity = (%q,%q), want (call_1,test_tool)", msg.ToolCallID, msg.ToolName)
	}
}

// TestExecTools_InterceptorAfterToolCall_Rejects: an interceptor that inspects
// the result after next and returns an error replaces it with a structured
// rejection message.
func TestExecTools_InterceptorAfterToolCall_Rejects(t *testing.T) {
	reg := registry.New([]contract.Callable{&kernelSimpleTool{name: "test_tool", desc: "a test tool"}})
	rt := New(nil, reg)

	rt.OnInterceptor(func(ctx context.Context, runCtx contract.RunContext, call *contract.Call, next contract.Next) (*contract.CallResult, error) {
		res, err := next(ctx, call)
		if err != nil {
			return res, err
		}
		if res != nil && res.Content == "ok" {
			return nil, errors.New("content check failed")
		}
		return res, nil
	})

	results, _ := rt.ExecTools(context.Background(), execCtx(), []*protocol.Call{
		{ID: "call_1", Type: "function", Function: protocol.ToolCallFunction{Name: "test_tool", Arguments: "{}"}},
	})
	if len(results) != 1 || results[0] == nil {
		t.Fatalf("expected 1 non-nil result, got %d", len(results))
	}
	msg := results[0]
	if !strings.Contains(msg.Content, "content check failed") {
		t.Fatalf("content = %q, want rejection error", msg.Content)
	}
	if msg.ToolCallID != "call_1" || msg.ToolName != "test_tool" {
		t.Fatalf("identity = (%q,%q)", msg.ToolCallID, msg.ToolName)
	}
}

// TestExecTools_InterceptorBlocksPerCall: blocking is per call, not batch-wide
// (E1 deliberate change): a blocked call fails alone while its siblings still
// execute, and every tool_call still receives a message.
func TestExecTools_InterceptorBlocksPerCall(t *testing.T) {
	reg := registry.New([]contract.Callable{
		&kernelSimpleTool{name: "allowed"},
		&kernelSimpleTool{name: "blocked1"},
		&kernelSimpleTool{name: "blocked2"},
	})
	rt := New(nil, reg)

	rt.OnInterceptor(func(ctx context.Context, runCtx contract.RunContext, call *contract.Call, next contract.Next) (*contract.CallResult, error) {
		if call.Name == "allowed" {
			return next(ctx, call)
		}
		return nil, errors.New("blocked: " + call.Name)
	})

	results, _ := rt.ExecTools(context.Background(), execCtx(), []*protocol.Call{
		{ID: "call_a", Type: "function", Function: protocol.ToolCallFunction{Name: "allowed", Arguments: "{}"}},
		{ID: "call_b", Type: "function", Function: protocol.ToolCallFunction{Name: "blocked1", Arguments: "{}"}},
		{ID: "call_c", Type: "function", Function: protocol.ToolCallFunction{Name: "blocked2", Arguments: "{}"}},
	})
	if len(results) != 3 {
		t.Fatalf("expected 3 results, got %d", len(results))
	}
	for i, msg := range results {
		if msg == nil {
			t.Fatalf("results[%d] is nil; every tool_call needs a result", i)
		}
	}
	if results[0].Content != "ok" || results[0].ToolCallID != "call_a" || results[0].ToolName != "allowed" {
		t.Errorf("allowed sibling should still execute, got %+v", results[0])
	}
	if !strings.Contains(results[1].Content, "blocked: blocked1") || results[1].ToolCallID != "call_b" {
		t.Errorf("blocked1 = %+v", results[1])
	}
	if !strings.Contains(results[2].Content, "blocked: blocked2") || results[2].ToolCallID != "call_c" {
		t.Errorf("blocked2 = %+v", results[2])
	}
}

// TestCallModel_ErrorPropagates: a model error surfaces unchanged — there is
// no result hook to wrap it; observation/rewrite lives on the interceptor.
func TestCallModel_ErrorPropagatesUnwrapped(t *testing.T) {
	rt := New(&errModel{}, nil)
	_, _, err := rt.CallModel(context.Background(), nil, []*protocol.Message{protocol.NewUserMessage("test")})
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !strings.Contains(err.Error(), "model failure") {
		t.Fatalf("expected the raw model error, got %q", err.Error())
	}
}

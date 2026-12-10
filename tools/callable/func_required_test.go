package callable_test

import (
	"context"
	"strings"
	"testing"

	"github.com/go-gocel/gocel/tools/callable"

	"github.com/go-gocel/gocel/contract"
)

// TestRequiredArg_EmptyArgsMustFail is the C6 regression: a tool with
// required arguments must reject empty/absent arguments instead of silently
// zero-filling them.
func TestRequiredArg_EmptyArgsMustFail(t *testing.T) {
	tool := callable.MustFromFunc(
		func(ctx context.Context, env contract.RunContext, name string) (string, error) {
			return "hi " + name, nil
		},
		callable.WithName("greet"),
		callable.WithDescription("greet someone"),
	)

	if _, err := tool.Run(context.Background(), nil, "{}"); err == nil || !strings.Contains(err.Error(), "missing required") {
		t.Fatalf("Run({}) = %v, want missing-required error", err)
	}
	if _, err := tool.Run(context.Background(), nil, ""); err == nil || !strings.Contains(err.Error(), "missing required") {
		t.Fatalf("Run(\"\") = %v, want missing-required error", err)
	}
}

// TestRequiredArg_ExplicitNullMustFail pins the same contract for JSON null:
// "required" means a non-null value is present.
func TestRequiredArg_ExplicitNullMustFail(t *testing.T) {
	tool := callable.MustFromFunc(
		func(ctx context.Context, env contract.RunContext, name string) (string, error) {
			return "hi " + name, nil
		},
		callable.WithName("greet"),
		callable.WithDescription("greet someone"),
	)

	if _, err := tool.Run(context.Background(), nil, `{"name":null}`); err == nil || !strings.Contains(err.Error(), "missing required") {
		t.Fatalf("Run({name:null}) = %v, want missing-required error", err)
	}
}

// TestStructArgs_EmptyArgsPass pins the non-regression side: struct-param
// tools with omitempty fields keep their zero-fill behavior for empty
// arguments (struct optionality is schema-level, not runtime-required).
func TestStructArgs_EmptyArgsPass(t *testing.T) {
	type opts struct {
		A string `json:"a,omitempty"`
		B string `json:"b,omitempty"`
	}
	optional := callable.MustFromFunc(
		func(ctx context.Context, env contract.RunContext, o opts) (string, error) { return o.A + o.B, nil },
		callable.WithName("concat"),
		callable.WithDescription("concat"),
	)
	out, err := optional.Run(context.Background(), nil, "{}")
	if err != nil {
		t.Fatalf("Run({}) on struct tool = %v, want nil", err)
	}
	if out != "" {
		t.Fatalf("out = %q, want empty concat", out)
	}
}

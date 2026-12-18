package callable_test

import (
	"context"
	"github.com/go-gocel/gocel/admission"
	"github.com/go-gocel/gocel/extension"
	"github.com/go-gocel/gocel/internal/toolexec"
	"reflect"
	"testing"

	"github.com/go-gocel/gocel/internal/toolexec/callable"
)

func noopToolFn(ctx context.Context, env extension.Run) string { return "" }

// TestWithToolEffects_Declared reports declarations verbatim — read-only
// tools must be able to declare their (lack of) mutating classes.
func TestWithToolEffects_Declared(t *testing.T) {
	ft, err := callable.FromFunc(noopToolFn, callable.WithName("ro"),
		callable.WithEffects(admission.EffectRead, admission.EffectNetwork))
	if err != nil {
		t.Fatalf("FromFunc: %v", err)
	}
	got := ft.Meta().Effects
	want := []admission.Effect{admission.EffectRead, admission.EffectNetwork}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ToolMeta().Effects = %v, want %v", got, want)
	}
	if eff := toolexec.EffectiveEffects(ft); !reflect.DeepEqual(eff, want) {
		t.Fatalf("EffectiveEffects = %v, want declared %v", eff, want)
	}
}

// TestWithToolEffects_AbsentKeepsConservativeFallback locks the fail-closed
// default: an undeclared Func is still treated as write + exec.
func TestWithToolEffects_AbsentKeepsConservativeFallback(t *testing.T) {
	ft, err := callable.FromFunc(noopToolFn, callable.WithName("undeclared"))
	if err != nil {
		t.Fatalf("FromFunc: %v", err)
	}
	if ft.Meta().Effects != nil {
		t.Fatalf("undeclared Effects = %v, want nil (conservative)", ft.Meta().Effects)
	}
	eff := toolexec.EffectiveEffects(ft)
	want := []admission.Effect{admission.EffectWrite, admission.EffectExec}
	if !reflect.DeepEqual(eff, want) {
		t.Fatalf("EffectiveEffects = %v, want conservative %v", eff, want)
	}
}

// TestWithToolEffects_CopiesInput guards against aliasing: later mutation of
// the caller's slice must not change the tool's declaration.
func TestWithToolEffects_CopiesInput(t *testing.T) {
	in := []admission.Effect{admission.EffectRead}
	ft, err := callable.FromFunc(noopToolFn, callable.WithName("aliased"), callable.WithEffects(in...))
	if err != nil {
		t.Fatalf("FromFunc: %v", err)
	}
	in[0] = admission.EffectWrite
	if got := ft.Meta().Effects[0]; got != admission.EffectRead {
		t.Fatalf("declaration aliased caller slice: got %v", got)
	}
}

package toolexec

import (
	"context"
	"github.com/go-gocel/gocel/admission"
	"github.com/go-gocel/gocel/extension"
	"testing"
)

// metaCallable is a Callable whose Meta is the only thing under test.
type metaCallable struct{ meta extension.ToolMeta }

func (metaCallable) Name() string                                               { return "t" }
func (metaCallable) Description() string                                        { return "" }
func (metaCallable) Schema() map[string]any                                     { return nil }
func (metaCallable) Run(context.Context, extension.Run, string) (string, error) { return "", nil }
func (c metaCallable) Meta() extension.ToolMeta                                 { return c.meta }

// TestProvidedEffectsDeclaredByExternalHost: for an external tool, provided is
// exactly what the host declared at registration — never the tool's own claim.
func TestProvidedEffectsDeclaredByExternalHost(t *testing.T) {
	read := admission.NewEffectSet(admission.EffectRead)
	c := metaCallable{meta: extension.ToolMeta{Kind: extension.ToolKindExternal, Provided: read}}
	if got := ProvidedEffects(c); got != read {
		t.Fatalf("external provided = %v, want %v", got, read)
	}
}

// TestProvidedEffectsIsAllForInProcessTools: with no host boundary, the process
// physically provides every effect.
func TestProvidedEffectsIsAllForInProcessTools(t *testing.T) {
	c := metaCallable{meta: extension.ToolMeta{Kind: extension.ToolKindFunction}}
	if got := ProvidedEffects(c); got != admission.AllEffects() {
		t.Fatalf("function provided = %v, want all", got)
	}
}

// TestProvidedEffectsZeroForExternalWithNoneDeclared: a host that declares
// nothing provides nothing (fail-closed), not "everything".
func TestProvidedEffectsZeroForExternalWithNoneDeclared(t *testing.T) {
	c := metaCallable{meta: extension.ToolMeta{Kind: extension.ToolKindExternal}}
	if got := ProvidedEffects(c); got != 0 {
		t.Fatalf("undeclared external provided = %v, want none", got)
	}
}

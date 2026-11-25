package contract_test

import (
	"context"
	"testing"

	"github.com/go-gocel/gocel/contract"

	"github.com/go-gocel/gocel/protocol"
)

// metaCallable is a Callable whose Meta is the only thing under test.
type metaCallable struct{ meta protocol.ToolMeta }

func (metaCallable) Name() string                                                     { return "t" }
func (metaCallable) Description() string                                              { return "" }
func (metaCallable) Schema() map[string]any                                           { return nil }
func (metaCallable) Run(context.Context, contract.RunContext, string) (string, error) { return "", nil }
func (c metaCallable) Meta() protocol.ToolMeta                                        { return c.meta }

// TestProvidedEffectsDeclaredByExternalHost: for an external tool, provided is
// exactly what the host declared at registration — never the tool's own claim.
func TestProvidedEffectsDeclaredByExternalHost(t *testing.T) {
	read := protocol.NewEffectSet(protocol.EffectRead)
	c := metaCallable{meta: protocol.ToolMeta{Kind: protocol.ToolKindExternal, Provided: read}}
	if got := contract.ProvidedEffects(c); got != read {
		t.Fatalf("external provided = %v, want %v", got, read)
	}
}

// TestProvidedEffectsIsAllForInProcessTools: with no host boundary, the process
// physically provides every effect.
func TestProvidedEffectsIsAllForInProcessTools(t *testing.T) {
	c := metaCallable{meta: protocol.ToolMeta{Kind: protocol.ToolKindFunction}}
	if got := contract.ProvidedEffects(c); got != protocol.AllEffects() {
		t.Fatalf("function provided = %v, want all", got)
	}
}

// TestProvidedEffectsZeroForExternalWithNoneDeclared: a host that declares
// nothing provides nothing (fail-closed), not "everything".
func TestProvidedEffectsZeroForExternalWithNoneDeclared(t *testing.T) {
	c := metaCallable{meta: protocol.ToolMeta{Kind: protocol.ToolKindExternal}}
	if got := contract.ProvidedEffects(c); got != 0 {
		t.Fatalf("undeclared external provided = %v, want none", got)
	}
}

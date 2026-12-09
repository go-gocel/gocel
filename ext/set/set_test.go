package set_test

import (
	"context"
	"testing"

	"github.com/go-gocel/gocel/contract"
	"github.com/go-gocel/gocel/ext/set"
	"github.com/go-gocel/gocel/internal/mechanism"
	"github.com/go-gocel/gocel/protocol"
)

// setCallable is a minimal named callable for registry assertions.
type setCallable struct{ name string }

func (c setCallable) Name() string            { return c.name }
func (c setCallable) Description() string     { return "" }
func (c setCallable) Schema() map[string]any  { return nil }
func (c setCallable) Meta() protocol.ToolMeta { return protocol.ToolMeta{} }
func (c setCallable) Run(context.Context, contract.RunContext, string) (string, error) {
	return "", nil
}

// setExtension is a minimal extension recording its hooks registration and
// release.
type setExtension struct {
	name       string
	tools      []contract.Callable
	detached   bool
	released   int
	releaseErr error
	onRegister func(contract.Registrar) func()
}

func (e *setExtension) Name() string                   { return e.name }
func (e *setExtension) Callables() []contract.Callable { return e.tools }
func (e *setExtension) RegisterHooks(rt contract.Registrar) func() {
	if e.onRegister != nil {
		return e.onRegister(rt)
	}
	return func() { e.detached = true }
}
func (e *setExtension) Release() error {
	e.released++
	return e.releaseErr
}

// setWiring hands out the two primitives a Set needs, through the public
// assembly port.
var setWiring contract.Wiring = mechanism.Assemble{}

func newTestSet(t *testing.T) (*set.Set, contract.Registry) {
	t.Helper()
	reg := setWiring.NewRegistry()
	extSet, err := set.NewSet(reg, setWiring.NewHooks(nil))
	if err != nil {
		t.Fatalf("NewSet: %v", err)
	}
	return extSet, reg
}

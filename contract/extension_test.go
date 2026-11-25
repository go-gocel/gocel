package contract_test

import (
	"context"
	"testing"

	"github.com/go-gocel/gocel/contract"

	"github.com/go-gocel/gocel/protocol"
)

// stubTool is a minimal Callable whose only meaningful field is its name/source.
type stubTool struct {
	name string
	meta protocol.ToolMeta
}

func (t stubTool) Name() string            { return t.name }
func (t stubTool) Description() string     { return "" }
func (t stubTool) Schema() map[string]any  { return nil }
func (t stubTool) Meta() protocol.ToolMeta { return t.meta }
func (t stubTool) Run(context.Context, contract.RunContext, string) (string, error) {
	return "", nil
}

// stubHooks registers one interceptor; it only makes the interceptor position present.
func stubHooks(r contract.Registrar) func() { return r.OnInterceptor(nil) }

func TestNewExtensionDescribesPositions(t *testing.T) {
	e := contract.NewExtension("read",
		[]contract.Callable{stubTool{name: "read", meta: protocol.ToolMeta{Source: protocol.HostGo}}},
		stubHooks,
	)
	info := contract.Describe(e)
	if info.Name != "read" {
		t.Fatalf("name = %q", info.Name)
	}
	if info.Kind != contract.ExtensionKindNative {
		t.Fatalf("kind = %q, want native", info.Kind)
	}
	if info.Source != protocol.HostGo {
		t.Fatalf("source = %q, want go", info.Source)
	}
	if len(info.Positions) != 2 || info.Positions[0] != contract.PositionCallable || info.Positions[1] != contract.PositionInterceptor {
		t.Fatalf("positions = %v, want [callable interceptor]", info.Positions)
	}
	if len(info.Callables) != 1 || info.Callables[0] != "read" {
		t.Fatalf("tools = %v", info.Callables)
	}
}

func TestNewExtensionNoHooksHasNoHooksPosition(t *testing.T) {
	info := contract.Describe(contract.NewExtension("x", nil, nil))
	if len(info.Positions) != 0 {
		t.Fatalf("nil registrar must not create a interceptor position: %v", info.Positions)
	}
}

func TestNewExtensionExternalSource(t *testing.T) {
	e := contract.NewExtension("ext/wasm",
		[]contract.Callable{stubTool{name: "ext/wasm", meta: protocol.ToolMeta{Source: protocol.Host("wasm")}}},
		nil,
	)
	info := contract.Describe(e)
	if info.Kind != contract.ExtensionKindExternal {
		t.Fatalf("kind = %q, want external", info.Kind)
	}
	if info.Source != protocol.Host("wasm") {
		t.Fatalf("source = %q, want wasm", info.Source)
	}
}

func TestRegisterHooksDetaches(t *testing.T) {
	hooks := &countRegistrar{}
	e := contract.NewExtension("x", nil, stubHooks)
	e.RegisterHooks(hooks)
	if hooks.calls != 1 {
		t.Fatalf("hook registrations = %d, want 1", hooks.calls)
	}
}

// countRegistrar counts the register calls that flow through it.
type countRegistrar struct{ calls int }

func (c *countRegistrar) OnInterceptor(contract.Interceptor) func() { c.calls++; return func() {} }

var _ contract.Registrar = (*countRegistrar)(nil)

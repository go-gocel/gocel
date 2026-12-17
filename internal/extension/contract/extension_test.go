package contract

import (
	"context"
	"github.com/go-gocel/gocel/internal/tools"
	"testing"
)

// stubTool is a minimal Callable whose only meaningful field is its name/source.
type stubTool struct {
	name string
	meta tools.ToolMeta
}

func (t stubTool) Name() string           { return t.name }
func (t stubTool) Description() string    { return "" }
func (t stubTool) Schema() map[string]any { return nil }
func (t stubTool) Meta() tools.ToolMeta   { return t.meta }
func (t stubTool) Run(context.Context, tools.Run, string) (string, error) {
	return "", nil
}

// stubHooks registers one interceptor; it only makes the interceptor position present.
func stubHooks(h Home) func() { return h.Registrar.OnInterceptor(nil) }

func TestNewExtensionDescribesPositions(t *testing.T) {
	e := NewExtension("read",
		[]tools.Callable{stubTool{name: "read", meta: tools.ToolMeta{Source: tools.HostGo}}},
		stubHooks,
	)
	info := Describe(e)
	if info.Name != "read" {
		t.Fatalf("name = %q", info.Name)
	}
	if info.Kind != ExtensionKindNative {
		t.Fatalf("kind = %q, want native", info.Kind)
	}
	if info.Source != tools.HostGo {
		t.Fatalf("source = %q, want go", info.Source)
	}
	if len(info.Positions) != 2 || info.Positions[0] != PositionCallable || info.Positions[1] != PositionInterceptor {
		t.Fatalf("positions = %v, want [callable interceptor]", info.Positions)
	}
	if len(info.Callables) != 1 || info.Callables[0] != "read" {
		t.Fatalf("tools = %v", info.Callables)
	}
}

func TestNewExtensionNoHooksHasNoHooksPosition(t *testing.T) {
	info := Describe(NewExtension("x", nil, nil))
	if len(info.Positions) != 0 {
		t.Fatalf("nil registrar must not create a interceptor position: %v", info.Positions)
	}
}

func TestNewExtensionExternalSource(t *testing.T) {
	e := NewExtension("ext/wasm",
		[]tools.Callable{stubTool{name: "ext/wasm", meta: tools.ToolMeta{Source: tools.Host("wasm")}}},
		nil,
	)
	info := Describe(e)
	if info.Kind != ExtensionKindExternal {
		t.Fatalf("kind = %q, want external", info.Kind)
	}
	if info.Source != tools.Host("wasm") {
		t.Fatalf("source = %q, want wasm", info.Source)
	}
}

func TestAttachBindsHooks(t *testing.T) {
	hooks := &countRegistrar{}
	e := NewExtension("x", nil, stubHooks)
	e.Attach(Home{Registrar: hooks})
	if hooks.calls != 1 {
		t.Fatalf("hook registrations = %d, want 1", hooks.calls)
	}
}

// countRegistrar counts the register calls that flow through it.
type countRegistrar struct{ calls int }

func (c *countRegistrar) OnInterceptor(tools.Interceptor) func() { c.calls++; return func() {} }

var _ Registrar = (*countRegistrar)(nil)

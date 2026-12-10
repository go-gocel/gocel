package host

import (
	"context"
	"errors"
	"testing"

	"github.com/go-gocel/gocel/contract"
	"github.com/go-gocel/gocel/extension/abi"
	"github.com/go-gocel/gocel/protocol"
)

type fakeInvoker struct{ tag string }

func (f *fakeInvoker) Invoke(context.Context, contract.RunContext, string) (string, error) {
	return f.tag, nil
}

func TestRegistryCompileDispatchesByHost(t *testing.T) {
	r := NewRegistry()
	r.Register(HostSpec{Tag: protocol.Host("lua"), Provided: protocol.AllEffects(), Blob: "test blob"}, func(_ context.Context, _ contract.RunContext, code []byte) (Artifact, error) {
		return Artifact{Callables: []CallableSpec{{Inv: &fakeInvoker{tag: "lua:" + string(code)}}}}, nil
	})
	r.Register(HostSpec{Tag: protocol.Host("js"), Provided: protocol.AllEffects(), Blob: "test blob"}, func(_ context.Context, _ contract.RunContext, code []byte) (Artifact, error) {
		return Artifact{Callables: []CallableSpec{{Inv: &fakeInvoker{tag: "js:" + string(code)}}}}, nil
	})

	art, err := r.Compile(context.Background(), nil, protocol.Host("lua"), []byte("x"))
	if err != nil {
		t.Fatalf("Compile err = %v", err)
	}
	got, _ := art.Callables[0].Inv.Invoke(context.Background(), nil, "")
	if got != "lua:x" {
		t.Fatalf("Invoke = %q, want lua:x", got)
	}
}

func TestRegistryStampsProvidedOnEveryCallable(t *testing.T) {
	r := NewRegistry()
	provided := protocol.NewEffectSet(protocol.EffectRead)
	r.Register(HostSpec{Tag: protocol.Host("sandbox"), Provided: provided, Blob: "test blob"}, func(context.Context, contract.RunContext, []byte) (Artifact, error) {
		return Artifact{Callables: []CallableSpec{
			{Ext: abi.ExtCallable{Name: "a"}, Inv: &fakeInvoker{tag: "a"}},
			{Ext: abi.ExtCallable{Name: "b"}, Inv: &fakeInvoker{tag: "b"}},
		}}, nil
	})

	art, err := r.Compile(context.Background(), nil, protocol.Host("sandbox"), nil)
	if err != nil {
		t.Fatalf("Compile err = %v", err)
	}
	for i, c := range art.Callables {
		if c.Ext.Provided != provided {
			t.Fatalf("callable %d provided = %v, want %v", i, c.Ext.Provided, provided)
		}
	}
}

func TestRegistryCompileUnknownHost(t *testing.T) {
	r := NewRegistry()
	_, err := r.Compile(context.Background(), nil, protocol.Host("nope"), nil)
	if err == nil {
		t.Fatal("Compile must fail for an unregistered host")
	}
}

func TestRegistryRegisterOverwrites(t *testing.T) {
	r := NewRegistry()
	r.Register(HostSpec{Tag: protocol.Host("h"), Provided: protocol.AllEffects(), Blob: "test blob"}, func(context.Context, contract.RunContext, []byte) (Artifact, error) {
		return Artifact{Callables: []CallableSpec{{Inv: &fakeInvoker{tag: "v1"}}}}, nil
	})
	r.Register(HostSpec{Tag: protocol.Host("h"), Provided: protocol.AllEffects(), Blob: "test blob"}, func(context.Context, contract.RunContext, []byte) (Artifact, error) {
		return Artifact{Callables: []CallableSpec{{Inv: &fakeInvoker{tag: "v2"}}}}, nil
	})

	art, err := r.Compile(context.Background(), nil, protocol.Host("h"), nil)
	if err != nil {
		t.Fatalf("Compile err = %v", err)
	}
	got, _ := art.Callables[0].Inv.Invoke(context.Background(), nil, "")
	if got != "v2" {
		t.Fatalf("Invoke = %q, want v2 (last writer wins)", got)
	}
}

func TestRegistryHas(t *testing.T) {
	r := NewRegistry()
	if r.Has(protocol.Host("wasm")) {
		t.Fatal("Has must be false before Register")
	}
	r.Register(HostSpec{Tag: protocol.Host("wasm"), Provided: protocol.AllEffects(), Blob: "test blob"}, func(context.Context, contract.RunContext, []byte) (Artifact, error) {
		return Artifact{Callables: []CallableSpec{{Inv: &fakeInvoker{}}}}, nil
	})
	if !r.Has(protocol.Host("wasm")) {
		t.Fatal("Has must be true after Register")
	}
}

func TestRegistryCompilePropagatesError(t *testing.T) {
	r := NewRegistry()
	boom := errors.New("compile boom")
	r.Register(HostSpec{Tag: protocol.Host("h"), Provided: protocol.AllEffects(), Blob: "test blob"}, func(context.Context, contract.RunContext, []byte) (Artifact, error) {
		return Artifact{}, boom
	})
	_, err := r.Compile(context.Background(), nil, protocol.Host("h"), nil)
	if !errors.Is(err, boom) {
		t.Fatalf("Compile err = %v, want boom", err)
	}
}

// TestRegistryCompileRejectsEmptyArtifact proves the single entry point
// fail-closes on an artifact that carries no position at all.
//
// TestRegistryCompileRejectsEmptyArtifact 证明唯一入口对不含任何位置的产物
// fail-closed。
func TestRegistryCompileRejectsEmptyArtifact(t *testing.T) {
	r := NewRegistry()
	r.Register(HostSpec{Tag: protocol.Host("h"), Provided: protocol.AllEffects(), Blob: "test blob"}, func(context.Context, contract.RunContext, []byte) (Artifact, error) {
		return Artifact{}, nil
	})
	_, err := r.Compile(context.Background(), nil, protocol.Host("h"), nil)
	if err == nil {
		t.Fatal("Compile must reject an artifact with no tool or interceptor position")
	}
}

// TestRegistryCompileMultiToolArtifact proves a single host blob may expand
// into many tool positions (the MCP / skill shape).
func TestRegistryCompileMultiToolArtifact(t *testing.T) {
	r := NewRegistry()
	r.Register(HostSpec{Tag: protocol.Host("catalog"), Provided: protocol.AllEffects(), Blob: "test blob"}, func(context.Context, contract.RunContext, []byte) (Artifact, error) {
		return Artifact{Callables: []CallableSpec{
			{Ext: abi.ExtCallable{Name: "a"}, Inv: &fakeInvoker{tag: "a"}},
			{Ext: abi.ExtCallable{Name: "b"}, Inv: &fakeInvoker{tag: "b"}},
		}}, nil
	})
	art, err := r.Compile(context.Background(), nil, protocol.Host("catalog"), nil)
	if err != nil {
		t.Fatalf("Compile err = %v", err)
	}
	if len(art.Callables) != 2 {
		t.Fatalf("Tools len = %d, want 2", len(art.Callables))
	}
}

// TestRegistryCompileRejectsNilInvoker proves a callable position without an
// executable half fails closed at the single entry point.
func TestRegistryCompileRejectsNilInvoker(t *testing.T) {
	r := NewRegistry()
	r.Register(HostSpec{Tag: protocol.Host("broken"), Provided: protocol.AllEffects(), Blob: "test blob"}, func(context.Context, contract.RunContext, []byte) (Artifact, error) {
		return Artifact{Callables: []CallableSpec{{Ext: abi.ExtCallable{Name: "a"}}}}, nil
	})
	if _, err := r.Compile(context.Background(), nil, protocol.Host("broken"), nil); err == nil {
		t.Fatal("a tool with no invoker must be rejected")
	}
}

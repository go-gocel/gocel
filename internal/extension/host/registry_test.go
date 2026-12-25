package host

import (
	"bytes"
	"context"
	"errors"
	"github.com/go-gocel/gocel/admission"
	"github.com/go-gocel/gocel/extension"
	"github.com/go-gocel/gocel/internal/obs"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/go-gocel/gocel/internal/extension/abi"
)

type fakeInvoker struct{ tag string }

func (f *fakeInvoker) Invoke(context.Context, extension.Run, string) (string, error) {
	return f.tag, nil
}

func TestRegistryCompileDispatchesByHost(t *testing.T) {
	r := NewRegistry()
	r.Register(HostSpec{Tag: extension.Host("lua"), Provided: admission.AllEffects(), Blob: "test blob"}, func(_ context.Context, _ extension.Run, code []byte) (Artifact, error) {
		return Artifact{Callables: []CallableSpec{{Inv: &fakeInvoker{tag: "lua:" + string(code)}}}}, nil
	})
	r.Register(HostSpec{Tag: extension.Host("js"), Provided: admission.AllEffects(), Blob: "test blob"}, func(_ context.Context, _ extension.Run, code []byte) (Artifact, error) {
		return Artifact{Callables: []CallableSpec{{Inv: &fakeInvoker{tag: "js:" + string(code)}}}}, nil
	})

	art, err := r.Compile(context.Background(), nil, extension.Host("lua"), []byte("x"))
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
	provided := admission.NewEffectSet(admission.EffectRead)
	r.Register(HostSpec{Tag: extension.Host("sandbox"), Provided: provided, Blob: "test blob"}, func(context.Context, extension.Run, []byte) (Artifact, error) {
		return Artifact{Callables: []CallableSpec{
			{Ext: abi.ExtCallable{Name: "a"}, Inv: &fakeInvoker{tag: "a"}},
			{Ext: abi.ExtCallable{Name: "b"}, Inv: &fakeInvoker{tag: "b"}},
		}}, nil
	})

	art, err := r.Compile(context.Background(), nil, extension.Host("sandbox"), nil)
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
	_, err := r.Compile(context.Background(), nil, extension.Host("nope"), nil)
	if err == nil {
		t.Fatal("Compile must fail for an unregistered host")
	}
}

func TestRegistryRegisterOverwrites(t *testing.T) {
	r := NewRegistry()
	r.Register(HostSpec{Tag: extension.Host("h"), Provided: admission.AllEffects(), Blob: "test blob"}, func(context.Context, extension.Run, []byte) (Artifact, error) {
		return Artifact{Callables: []CallableSpec{{Inv: &fakeInvoker{tag: "v1"}}}}, nil
	})
	r.Register(HostSpec{Tag: extension.Host("h"), Provided: admission.AllEffects(), Blob: "test blob"}, func(context.Context, extension.Run, []byte) (Artifact, error) {
		return Artifact{Callables: []CallableSpec{{Inv: &fakeInvoker{tag: "v2"}}}}, nil
	})

	art, err := r.Compile(context.Background(), nil, extension.Host("h"), nil)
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
	if r.Has(extension.Host("wasm")) {
		t.Fatal("Has must be false before Register")
	}
	r.Register(HostSpec{Tag: extension.Host("wasm"), Provided: admission.AllEffects(), Blob: "test blob"}, func(context.Context, extension.Run, []byte) (Artifact, error) {
		return Artifact{Callables: []CallableSpec{{Inv: &fakeInvoker{}}}}, nil
	})
	if !r.Has(extension.Host("wasm")) {
		t.Fatal("Has must be true after Register")
	}
}

func TestRegistryCompilePropagatesError(t *testing.T) {
	r := NewRegistry()
	boom := errors.New("compile boom")
	r.Register(HostSpec{Tag: extension.Host("h"), Provided: admission.AllEffects(), Blob: "test blob"}, func(context.Context, extension.Run, []byte) (Artifact, error) {
		return Artifact{}, boom
	})
	_, err := r.Compile(context.Background(), nil, extension.Host("h"), nil)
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
	r.Register(HostSpec{Tag: extension.Host("h"), Provided: admission.AllEffects(), Blob: "test blob"}, func(context.Context, extension.Run, []byte) (Artifact, error) {
		return Artifact{}, nil
	})
	_, err := r.Compile(context.Background(), nil, extension.Host("h"), nil)
	if err == nil {
		t.Fatal("Compile must reject an artifact with no tool or interceptor position")
	}
}

// TestRegistryCompileMultiToolArtifact proves a single host blob may expand
// into many tool positions (the MCP / skill shape).
func TestRegistryCompileMultiToolArtifact(t *testing.T) {
	r := NewRegistry()
	r.Register(HostSpec{Tag: extension.Host("catalog"), Provided: admission.AllEffects(), Blob: "test blob"}, func(context.Context, extension.Run, []byte) (Artifact, error) {
		return Artifact{Callables: []CallableSpec{
			{Ext: abi.ExtCallable{Name: "a"}, Inv: &fakeInvoker{tag: "a"}},
			{Ext: abi.ExtCallable{Name: "b"}, Inv: &fakeInvoker{tag: "b"}},
		}}, nil
	})
	art, err := r.Compile(context.Background(), nil, extension.Host("catalog"), nil)
	if err != nil {
		t.Fatalf("Compile err = %v", err)
	}
	if len(art.Callables) != 2 {
		t.Fatalf("Tools len = %d, want 2", len(art.Callables))
	}
}

// TestRegistryReloadArtifactsStampProvided proves the registration-time
// declaration stays authoritative for hot-swapped catalogs: the Reload
// recompile path never re-enters the registry, so Compile must wrap publish
// and stamp Provided on every refreshed artifact (regression: MCP
// tools/list_changed produced unstamped callables, which the kernel then
// fail-closed denied).
func TestRegistryReloadArtifactsStampProvided(t *testing.T) {
	r := NewRegistry()
	provided := admission.NewEffectSet(admission.EffectRead)
	r.Register(HostSpec{Tag: extension.Host("catalog"), Provided: provided, Blob: "test blob"}, func(context.Context, extension.Run, []byte) (Artifact, error) {
		return Artifact{
			Callables: []CallableSpec{{Ext: abi.ExtCallable{Name: "a"}, Inv: &fakeInvoker{tag: "a"}}},
			Reload: func(ctx context.Context, publish func(Artifact)) {
				publish(Artifact{Callables: []CallableSpec{
					{Ext: abi.ExtCallable{Name: "b"}, Inv: &fakeInvoker{tag: "b"}},
				}})
				<-ctx.Done()
			},
		}, nil
	})

	art, err := r.Compile(context.Background(), nil, extension.Host("catalog"), nil)
	if err != nil {
		t.Fatalf("Compile err = %v", err)
	}
	if art.Reload == nil {
		t.Fatal("Compile must preserve the Reload seam")
	}

	published := make(chan Artifact, 1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go art.Reload(ctx, func(fresh Artifact) { published <- fresh })
	select {
	case fresh := <-published:
		for i, c := range fresh.Callables {
			if c.Ext.Provided != provided {
				t.Fatalf("reloaded callable %d provided = %v, want %v", i, c.Ext.Provided, provided)
			}
		}
	case <-time.After(time.Second):
		t.Fatal("no refreshed artifact published within 1s")
	}
}

// TestRegistryCompileRejectsNilInvoker proves a callable position without an
// executable half fails closed at the single entry point.
func TestRegistryCompileRejectsNilInvoker(t *testing.T) {
	r := NewRegistry()
	r.Register(HostSpec{Tag: extension.Host("broken"), Provided: admission.AllEffects(), Blob: "test blob"}, func(context.Context, extension.Run, []byte) (Artifact, error) {
		return Artifact{Callables: []CallableSpec{{Ext: abi.ExtCallable{Name: "a"}}}}, nil
	})
	if _, err := r.Compile(context.Background(), nil, extension.Host("broken"), nil); err == nil {
		t.Fatal("a tool with no invoker must be rejected")
	}
}

func TestRegistryCompileLogsThroughContext(t *testing.T) {
	r := NewRegistry()
	r.Register(HostSpec{Tag: extension.Host("lua"), Provided: admission.AllEffects(), Blob: "test blob"}, func(context.Context, extension.Run, []byte) (Artifact, error) {
		return Artifact{Callables: []CallableSpec{{Inv: &fakeInvoker{tag: "ok"}}}}, nil
	})
	var buf bytes.Buffer
	ctx := obs.ContextWithLogger(context.Background(), slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	if _, err := r.Compile(ctx, nil, extension.Host("lua"), []byte("x")); err != nil {
		t.Fatalf("Compile: %v", err)
	}
	if !strings.Contains(buf.String(), "host compile finished") {
		t.Fatalf("host compile diagnostics missing from context logger output: %q", buf.String())
	}
}

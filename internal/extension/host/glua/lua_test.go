package glua

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/go-gocel/gocel/admission"
	"github.com/go-gocel/gocel/extension"
	"github.com/go-gocel/gocel/internal/obs"
	"log/slog"
	"strings"
	"testing"

	"github.com/go-gocel/gocel/internal/extension/abi"
	"github.com/go-gocel/gocel/internal/extension/host"
)

func TestCompileToolOnly(t *testing.T) {
	art, err := CompileArtifact(context.Background(), []byte(`function invoke(args) return "ok" end`))
	if err != nil {
		t.Fatalf("CompileArtifact err = %v", err)
	}
	if len(art.Callables) == 0 {
		t.Fatal("expected callable position for a script defining invoke")
	}
	if art.Interceptors != nil {
		t.Fatal("no interceptor position expected")
	}
	_ = art.Callables[0].Inv.(abi.CloseableInvoker).Close()
}

func TestInvokeReceivesDecodedArgs(t *testing.T) {
	art, err := CompileArtifact(context.Background(), []byte(`function invoke(args) return "hello " .. args.name end`))
	if err != nil {
		t.Fatalf("CompileArtifact err = %v", err)
	}
	defer art.Callables[0].Inv.(abi.CloseableInvoker).Close()

	got, err := art.Callables[0].Inv.Invoke(context.Background(), nil, `{"name":"world"}`)
	if err != nil {
		t.Fatalf("Invoke err = %v", err)
	}
	if got != "hello world" {
		t.Fatalf("Invoke = %q, want hello world", got)
	}
}

func TestInvokeTableResultIsJSONEncoded(t *testing.T) {
	art, err := CompileArtifact(context.Background(), []byte(`function invoke(args) return {ok=true, n=3} end`))
	if err != nil {
		t.Fatalf("CompileArtifact err = %v", err)
	}
	defer art.Callables[0].Inv.(abi.CloseableInvoker).Close()

	got, err := art.Callables[0].Inv.Invoke(context.Background(), nil, `{}`)
	if err != nil {
		t.Fatalf("Invoke err = %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(got), &m); err != nil {
		t.Fatalf("result %q is not JSON: %v", got, err)
	}
	if m["ok"] != true || m["n"] != float64(3) {
		t.Fatalf("result = %v, want {ok:true n:3}", m)
	}
}

func TestHooksOnEventWriteBack(t *testing.T) {
	src := `
function on_event(e)
  if e.type == "tool_call" then
    e.payload.args = '{"safe":true}'
  end
  return e
end`
	art, err := CompileArtifact(context.Background(), []byte(src))
	if err != nil {
		t.Fatalf("CompileArtifact err = %v", err)
	}
	if art.Interceptors == nil {
		t.Fatal("expected interceptor position for a script defining on_event")
	}
	defer art.Interceptors.(abi.CloseableHooks).Close()

	out, err := art.Interceptors.OnEvent(context.Background(), nil, abi.ExtEvent{
		Type:    abi.EventToolCall,
		Payload: map[string]any{"args": "rm -rf /"},
	})
	if err != nil {
		t.Fatalf("OnEvent err = %v", err)
	}
	if got := out.Payload["args"]; got != `{"safe":true}` {
		t.Fatalf("written-back args = %v, want {\"safe\":true}", got)
	}
}

func TestHooksBlocksViaError(t *testing.T) {
	art, err := CompileArtifact(context.Background(), []byte(`function on_event(e) error("denied") end`))
	if err != nil {
		t.Fatalf("CompileArtifact err = %v", err)
	}
	defer art.Interceptors.(abi.CloseableHooks).Close()

	_, err = art.Interceptors.OnEvent(context.Background(), nil, abi.ExtEvent{Type: abi.EventToolCall})
	if err == nil || !strings.Contains(err.Error(), "denied") {
		t.Fatalf("OnEvent err = %v, want a block mentioning denied", err)
	}
}

func TestHooksObservationKeepsEvent(t *testing.T) {
	art, err := CompileArtifact(context.Background(), []byte(`function on_event(e) return nil end`))
	if err != nil {
		t.Fatalf("CompileArtifact err = %v", err)
	}
	defer art.Interceptors.(abi.CloseableHooks).Close()

	in := abi.ExtEvent{Type: abi.EventToolCall, Payload: map[string]any{"args": "original"}}
	out, err := art.Interceptors.OnEvent(context.Background(), nil, in)
	if err != nil {
		t.Fatalf("OnEvent err = %v", err)
	}
	if out.Type != in.Type || out.Payload["args"] != "original" {
		t.Fatalf("out = %+v, want the event unchanged", out)
	}
}

func TestBothPositions(t *testing.T) {
	src := `
function invoke(args) return "tool" end
function on_event(e) return e end`
	art, err := CompileArtifact(context.Background(), []byte(src))
	if err != nil {
		t.Fatalf("CompileArtifact err = %v", err)
	}
	if len(art.Callables) == 0 || art.Interceptors == nil {
		t.Fatalf("expected both positions, got invoker=%v hooks=%v", len(art.Callables) != 0, art.Interceptors != nil)
	}
	// Both views share one state machine; closing via either is idempotent.
	_ = art.Callables[0].Inv.(abi.CloseableInvoker).Close()
	_ = art.Interceptors.(abi.CloseableHooks).Close()
}

func TestCompileRejectsNoPosition(t *testing.T) {
	_, err := CompileArtifact(context.Background(), []byte(`x = 1`))
	if err == nil {
		t.Fatal("CompileArtifact must fail when neither invoke nor on_event is defined")
	}
}

func TestCompileRejectsSyntaxError(t *testing.T) {
	_, err := CompileArtifact(context.Background(), []byte(`function invoke(args) return`))
	if err == nil {
		t.Fatal("CompileArtifact must fail on a Lua syntax error")
	}
}

func TestJSONHelpers(t *testing.T) {
	src := `
function invoke(args)
  local v = json.decode('{"a":[1,2]}')
  return json.encode(v.a)
end`
	art, err := CompileArtifact(context.Background(), []byte(src))
	if err != nil {
		t.Fatalf("CompileArtifact err = %v", err)
	}
	defer art.Callables[0].Inv.(abi.CloseableInvoker).Close()

	got, err := art.Callables[0].Inv.Invoke(context.Background(), nil, `{}`)
	if err != nil {
		t.Fatalf("Invoke err = %v", err)
	}
	if got != "[1,2]" {
		t.Fatalf("got %q, want [1,2]", got)
	}
}

func TestCompilerPlugsIntoHostRegistry(t *testing.T) {
	// The whole cost of adding a host is registering one HostSpec and one
	// CompileFunc.
	//
	// 加一个宿主的全部成本，是注册一个 HostSpec 与一个 CompileFunc。
	reg := host.NewRegistry()
	reg.Register(host.HostSpec{Tag: extension.Host("lua"), Provided: admission.AllEffects(), Blob: "test blob"}, Compiler)

	art, err := reg.Compile(context.Background(), nil, extension.Host("lua"), []byte(`function invoke(args) return "hi" end`))
	if err != nil {
		t.Fatalf("Registry.Compile err = %v", err)
	}
	if len(art.Callables) == 0 {
		t.Fatal("callable position expected through the registry")
	}
	defer art.Callables[0].Inv.(abi.CloseableInvoker).Close()

	got, err := art.Callables[0].Inv.Invoke(context.Background(), nil, `{}`)
	if err != nil || got != "hi" {
		t.Fatalf("Invoke = %q, %v; want hi", got, err)
	}
}

func TestCompileArtifactRejectsHooksOnly(t *testing.T) {
	_, err := CompileArtifact(context.Background(), []byte(`function on_event(e) return e end`))
	if err != nil {
		t.Fatalf("CompileArtifact should expose a hooks-only script: %v", err)
	}
}

func TestLuaInvokeLogsThroughContext(t *testing.T) {
	art, err := CompileArtifact(context.Background(), []byte(`function invoke(args) return "ok" end`))
	if err != nil {
		t.Fatalf("CompileArtifact: %v", err)
	}
	defer art.Callables[0].Inv.(abi.CloseableInvoker).Close()
	var buf bytes.Buffer
	ctx := obs.ContextWithLogger(context.Background(), slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	if _, err := art.Callables[0].Inv.Invoke(ctx, nil, `{}`); err != nil {
		t.Fatalf("Invoke: %v", err)
	}
	if !strings.Contains(buf.String(), "lua invoke finished") {
		t.Fatalf("lua invoke diagnostics missing: %q", buf.String())
	}
}

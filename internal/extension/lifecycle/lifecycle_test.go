package lifecycle

import (
	"context"
	"errors"
	admission "github.com/go-gocel/gocel/internal/admission"
	"github.com/go-gocel/gocel/internal/loop/hooks"
	tools "github.com/go-gocel/gocel/internal/tools"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-gocel/gocel/internal/extension/abi"
	extcontract "github.com/go-gocel/gocel/internal/extension/contract"
	"github.com/go-gocel/gocel/internal/extension/host"
)

// fakeInvoker returns a canned result; it optionally records Close.
type fakeInvoker struct {
	result string
	err    error
	closed atomic.Bool
}

func (f *fakeInvoker) Invoke(context.Context, tools.Run, string) (string, error) {
	return f.result, f.err
}
func (f *fakeInvoker) Close() error {
	f.closed.Store(true)
	return nil
}

// panicInvoker panics on Invoke; probe must reject it.
type panicInvoker struct{}

func (panicInvoker) Invoke(context.Context, tools.Run, string) (string, error) {
	panic("boom")
}

// bizErrInvoker returns a business error; probe must tolerate it.
type bizErrInvoker struct{}

func (bizErrInvoker) Invoke(context.Context, tools.Run, string) (string, error) {
	return "", errors.New("bad args")
}

// fakeSink records catalog refreshes pushed by Reload.
type fakeSink struct {
	mu        sync.Mutex
	callables []tools.Callable
}

func (s *fakeSink) ReplaceExtensionCallables(_ context.Context, _ string, callables []tools.Callable) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.callables = append([]tools.Callable(nil), callables...)
	return nil
}
func (s *fakeSink) Install(context.Context, extcontract.Extension) error { return nil }
func (s *fakeSink) Uninstall(context.Context, string) error             { return nil }
func (s *fakeSink) List() []extcontract.ExtensionInfo                   { return nil }

func (s *fakeSink) installed() []tools.Callable {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]tools.Callable(nil), s.callables...)
}

// fakeHooks counts probe events and can report Close.
type fakeHooks struct {
	events atomic.Int32
	closed atomic.Bool
}

func (m *fakeHooks) OnEvent(context.Context, tools.Run, abi.ExtEvent) (abi.ExtEvent, error) {
	m.events.Add(1)
	return abi.ExtEvent{}, nil
}
func (m *fakeHooks) Close() error {
	m.closed.Store(true)
	return nil
}

func TestQualifyNameAndTool(t *testing.T) {
	if got := QualifyName("demo"); got != "ext__demo" {
		t.Fatalf("QualifyName(demo) = %q", got)
	}
	if got := QualifyName("ext__demo"); got != "ext__demo" {
		t.Fatalf("QualifyName must be idempotent, got %q", got)
	}
	if got := QualifyTool("demo", "echo"); got != "ext__demo__echo" {
		t.Fatalf("QualifyTool = %q, want ext__demo__echo", got)
	}
}

func TestCompileAnonymousSingleToolUsesFallback(t *testing.T) {
	inv := &fakeInvoker{result: "ok"}
	art := host.Artifact{Callables: []host.CallableSpec{{Ext: abi.ExtCallable{}, Inv: inv}}}
	ext, err := CompileExtension(context.Background(), "demo", art, abi.ExtCallable{
		Description: "fallback desc",
		Source:      "wasm",
		Effects:     []admission.Effect{admission.EffectRead},
	})
	if err != nil {
		t.Fatalf("CompileExtension: %v", err)
	}
	if ext.Name() != "ext__demo" {
		t.Fatalf("name = %q", ext.Name())
	}
	tools := ext.Callables()
	if len(tools) != 1 || tools[0].Name() != "ext__demo" {
		t.Fatalf("tools = %v", tools)
	}
	if tools[0].Description() != "fallback desc" || tools[0].Meta().Source != "wasm" {
		t.Fatalf("fallback metadata not applied: %+v", tools[0].Meta())
	}
	if len(tools[0].Meta().Effects) != 1 || tools[0].Meta().Effects[0] != admission.EffectRead {
		t.Fatalf("fallback effects not applied: %v", tools[0].Meta().Effects)
	}
}

func TestCompileNamedToolsAreQualified(t *testing.T) {
	art := host.Artifact{Callables: []host.CallableSpec{
		{Ext: abi.ExtCallable{Name: "echo"}, Inv: &fakeInvoker{}},
		{Ext: abi.ExtCallable{Name: "add"}, Inv: &fakeInvoker{}},
	}}
	ext, err := CompileExtension(context.Background(), "demo", art, abi.ExtCallable{})
	if err != nil {
		t.Fatalf("CompileExtension: %v", err)
	}
	got := []string{ext.Callables()[0].Name(), ext.Callables()[1].Name()}
	want := []string{"ext__demo__echo", "ext__demo__add"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("tool names = %v, want %v", got, want)
		}
	}
}

func TestCompileRejectsDuplicateToolNames(t *testing.T) {
	art := host.Artifact{Callables: []host.CallableSpec{
		{Ext: abi.ExtCallable{Name: "dup"}, Inv: &fakeInvoker{}},
		{Ext: abi.ExtCallable{Name: "dup"}, Inv: &fakeInvoker{}},
	}}
	if _, err := CompileExtension(context.Background(), "demo", art, abi.ExtCallable{}); err == nil {
		t.Fatal("expected duplicate-name rejection")
	}
}

func TestCompileRejectsEmptyName(t *testing.T) {
	if _, err := CompileExtension(context.Background(), "", host.Artifact{}, abi.ExtCallable{}); err == nil {
		t.Fatal("expected empty-name rejection")
	}
}

func TestCompileRejectsNoPosition(t *testing.T) {
	if _, err := CompileExtension(context.Background(), "demo", host.Artifact{}, abi.ExtCallable{}); err == nil {
		t.Fatal("expected no-position rejection")
	}
}

func TestCompileRejectsPanickingAnonymousInvoker(t *testing.T) {
	art := host.Artifact{Callables: []host.CallableSpec{{Ext: abi.ExtCallable{}, Inv: panicInvoker{}}}}
	if _, err := CompileExtension(context.Background(), "demo", art, abi.ExtCallable{}); err == nil || !strings.Contains(err.Error(), "panicked") {
		t.Fatalf("err = %v, want probe panic rejection", err)
	}
}

func TestCompileToleratesBusinessErrorProbe(t *testing.T) {
	art := host.Artifact{Callables: []host.CallableSpec{{Ext: abi.ExtCallable{}, Inv: bizErrInvoker{}}}}
	if _, err := CompileExtension(context.Background(), "demo", art, abi.ExtCallable{}); err != nil {
		t.Fatalf("business error must be tolerated, got %v", err)
	}
}

func TestCompileDoesNotProbeNamedTools(t *testing.T) {
	art := host.Artifact{Callables: []host.CallableSpec{{Ext: abi.ExtCallable{Name: "danger"}, Inv: panicInvoker{}}}}
	ext, err := CompileExtension(context.Background(), "demo", art, abi.ExtCallable{})
	if err != nil {
		t.Fatalf("named tools must not be probed, got %v", err)
	}
	if ext.Callables()[0].Name() != "ext__demo__danger" {
		t.Fatalf("name = %q", ext.Callables()[0].Name())
	}
}

func TestReleaseClosesInvokersAndModule(t *testing.T) {
	inv := &fakeInvoker{}
	mod := &fakeHooks{}
	art := host.Artifact{
		Callables:    []host.CallableSpec{{Ext: abi.ExtCallable{}, Inv: inv}},
		Interceptors: mod,
	}
	ext, err := CompileExtension(context.Background(), "demo", art, abi.ExtCallable{})
	if err != nil {
		t.Fatalf("CompileExtension: %v", err)
	}
	detach := ext.Attach(extcontract.Home{Registrar: hooks.NewHooks(nil)})
	if detach == nil {
		t.Fatal("interceptor position must register a detach closure")
	}
	detach()
	if mod.events.Load() == 0 {
		t.Fatal("module was not probed")
	}
	if err := ext.Release(); err != nil {
		t.Fatalf("Release: %v", err)
	}
	if !inv.closed.Load() {
		t.Fatal("invoker not closed on Release")
	}
	if !mod.closed.Load() {
		t.Fatal("module not closed on Release")
	}
}

func TestReloadHotSwapsThroughSink(t *testing.T) {
	sink := &fakeSink{}
	reloaded := make(chan struct{})
	var once sync.Once
	reload := func(ctx context.Context, emit func(host.Artifact)) {
		emit(host.Artifact{Callables: []host.CallableSpec{{Ext: abi.ExtCallable{Name: "next"}, Inv: &fakeInvoker{}}}})
		once.Do(func() { close(reloaded) })
		<-ctx.Done()
	}
	art := host.Artifact{
		Callables: []host.CallableSpec{{Ext: abi.ExtCallable{}, Inv: &fakeInvoker{}}},
		Reload:    reload,
	}
	ext, err := CompileExtension(context.Background(), "demo", art, abi.ExtCallable{})
	if err != nil {
		t.Fatalf("CompileExtension: %v", err)
	}
	ext.Attach(extcontract.Home{Set: sink})
	select {
	case <-reloaded:
	case <-time.After(2 * time.Second):
		t.Fatal("reload seam did not fire")
	}

	// Wait for the sink to observe the refreshed catalog.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if got := sink.installed(); len(got) == 1 && got[0].Name() == "ext__demo__next" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if got := sink.installed(); len(got) != 1 || got[0].Name() != "ext__demo__next" {
		t.Fatalf("sink did not receive refreshed catalog: %v", got)
	}
	if err := ext.Release(); err != nil {
		t.Fatalf("Release: %v", err)
	}
}

func TestReloadStopsOnRelease(t *testing.T) {
	sink := &fakeSink{}
	stopped := make(chan struct{})
	reload := func(ctx context.Context, _ func(host.Artifact)) {
		<-ctx.Done()
		close(stopped)
	}
	art := host.Artifact{
		Callables: []host.CallableSpec{{Ext: abi.ExtCallable{}, Inv: &fakeInvoker{}}},
		Reload:    reload,
	}
	ext, err := CompileExtension(context.Background(), "demo", art, abi.ExtCallable{})
	if err != nil {
		t.Fatalf("CompileExtension: %v", err)
	}
	ext.Attach(extcontract.Home{Set: sink})
	if err := ext.Release(); err != nil {
		t.Fatalf("Release: %v", err)
	}
	select {
	case <-stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("Release did not stop the reload watcher")
	}
}

func TestReloadClosesReplacedInvokers(t *testing.T) {
	sink := &fakeSink{}
	old := &fakeInvoker{}
	fresh := &fakeInvoker{}
	reload := func(ctx context.Context, emit func(host.Artifact)) {
		emit(host.Artifact{Callables: []host.CallableSpec{{Ext: abi.ExtCallable{Name: "next"}, Inv: fresh}}})
		<-ctx.Done()
	}
	art := host.Artifact{
		Callables: []host.CallableSpec{{Ext: abi.ExtCallable{}, Inv: old}},
		Reload:    reload,
	}
	ext, err := CompileExtension(context.Background(), "demo", art, abi.ExtCallable{})
	if err != nil {
		t.Fatalf("CompileExtension: %v", err)
	}
	ext.Attach(extcontract.Home{Set: sink})
	defer ext.Release()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if old.closed.Load() {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !old.closed.Load() {
		t.Fatal("replaced invoker was not closed after reload")
	}
	if fresh.closed.Load() {
		t.Fatal("fresh invoker was closed prematurely")
	}
}

package set_test

import (
	"github.com/go-gocel/gocel/extension/contract"
	"context"
	"strings"
	"testing"

	"github.com/go-gocel/gocel/contract"
	"github.com/go-gocel/gocel/extension/set"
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

// TestSetInstallRejectsForeignCallableName pins that an extension may not
// shadow a callable another installed extension owns. Same-name reinstall
// (replace-in-place) stays allowed; what is rejected is a silent
// cross-extension takeover. The set is the one owner of the extension→callable
// membership, so the rule lives here and not in the assembly root.
//
// TestSetInstallRejectsForeignCallableName 固定：扩展不得遮蔽其他已装扩展拥有的
// callable。同名重装（原地替换）仍允许；被拒绝的是静默的跨扩展抢占。集合是
// 扩展→callable 成员关系的唯一拥有者，故规则在此，而非组装根。
func TestSetInstallRejectsForeignCallableName(t *testing.T) {
	ctx := context.Background()
	s, _ := newTestSet(t)
	mk := func(extName, callableName string) contract.Extension {
		return &setExtension{name: extName, tools: []contract.Callable{setCallable{name: callableName}}}
	}

	if err := s.Install(ctx, mk("one", "dup")); err != nil {
		t.Fatalf("Install(one): %v", err)
	}
	if err := s.Install(ctx, mk("one", "dup")); err != nil {
		t.Fatalf("reinstall of same extension must replace in place: %v", err)
	}

	err := s.Install(ctx, mk("two", "dup"))
	if err == nil || !strings.Contains(err.Error(), `callable "dup"`) || !strings.Contains(err.Error(), `"one"`) {
		t.Fatalf("Install(two) err = %v, want cross-extension takeover rejected", err)
	}
	if names := s.List()[0].Callables; len(names) != 1 || names[0] != "dup" {
		t.Fatalf("rejected install mutated the set: %v", names)
	}
	if _, ok := s.Get("two"); ok {
		t.Fatal("rejected install left extension \"two\" installed")
	}
}

// TestSetReplaceExtensionCallablesRejectsForeignCallableName pins that the
// reload entry point enforces the same ownership rule as Install: a refreshed
// catalog may re-expose the extension's own names, never a name another
// installed extension owns. Without the check, reg.Apply's blind upsert would
// let extension B silently take over extension A's tool while List() still
// reports A as the owner.
//
// TestSetReplaceExtensionCallablesRejectsForeignCallableName 固定：重载入口与 Install
// 遵守同一归属规则——刷新后的目录可重新暴露扩展自己的名字，绝不能是其他已装扩展
// 拥有的名字。若无此检查，reg.Apply 的盲 upsert 会让扩展 B 静默接管扩展 A 的工具，
// 而 List() 仍报告 A 是拥有者。
func TestSetReplaceExtensionCallablesRejectsForeignCallableName(t *testing.T) {
	ctx := context.Background()
	s, _ := newTestSet(t)
	mk := func(extName string, callables ...string) contract.Extension {
		tools := make([]contract.Callable, 0, len(callables))
		for _, c := range callables {
			tools = append(tools, setCallable{name: c})
		}
		return &setExtension{name: extName, tools: tools}
	}

	if err := s.Install(ctx, mk("one", "a")); err != nil {
		t.Fatalf("Install(one): %v", err)
	}
	if err := s.Install(ctx, mk("two", "b")); err != nil {
		t.Fatalf("Install(two): %v", err)
	}

	// Same extension growing its own catalog is the supported reload.
	if err := s.ReplaceExtensionCallables(ctx, "two", []contract.Callable{setCallable{name: "b"}, setCallable{name: "c"}}); err != nil {
		t.Fatalf("legitimate reload rejected: %v", err)
	}

	err := s.ReplaceExtensionCallables(ctx, "two", []contract.Callable{setCallable{name: "b"}, setCallable{name: "a"}})
	if err == nil || !strings.Contains(err.Error(), `callable "a"`) || !strings.Contains(err.Error(), `"one"`) {
		t.Fatalf("takeover err = %v, want cross-extension takeover rejected", err)
	}

	byName := map[string][]string{}
	for _, info := range s.List() {
		byName[info.Name] = info.Callables
	}
	if got := byName["two"]; len(got) != 2 || got[0] != "b" || got[1] != "c" {
		t.Fatalf("rejected reload mutated the set: two=%v", got)
	}
	if got := byName["one"]; len(got) != 1 || got[0] != "a" {
		t.Fatalf("rejected reload stole from one: one=%v", got)
	}
}

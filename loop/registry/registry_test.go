package registry

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"

	contract "github.com/go-gocel/gocel/contract"
	"github.com/go-gocel/gocel/protocol"
)

// namedTool is a trivial tool used to exercise registry semantics.
type namedTool struct{ name string }

func (t *namedTool) Name() string           { return t.name }
func (t *namedTool) Description() string    { return "test" }
func (t *namedTool) Schema() map[string]any { return nil }
func (t *namedTool) Meta() protocol.ToolMeta {
	return protocol.ToolMeta{}
}
func (t *namedTool) Run(context.Context, contract.RunContext, string) (string, error) {
	return "ok", nil
}

// TestRegistry_EmptyIsLegal is the C7 regression: an empty tool set
// must be a clean no-op, never a panic.
func TestRegistry_EmptyIsLegal(t *testing.T) {
	reg := New(nil)
	if got := reg.List(context.Background()); len(got) != 0 {
		t.Fatalf("List = %d tools, want 0", len(got))
	}
	if got := reg.Get(context.Background(), "missing"); got != nil {
		t.Fatalf("Get(missing) = %v, want nil", got)
	}
}

// TestRegistry_AddApplyRemove pins the mutable registry contract: Add
// rejects duplicates, Apply set-replaces (upsert + remove) atomically, Remove
// deletes.
func TestRegistry_AddApplyRemove(t *testing.T) {
	ctx := context.Background()
	reg := New(nil)

	if err := reg.Add(ctx, &namedTool{name: "a"}); err != nil {
		t.Fatalf("Add: %v", err)
	}
	if err := reg.Add(ctx, &namedTool{name: "a"}); err == nil || !strings.Contains(err.Error(), "already") {
		t.Fatalf("duplicate Add err = %v, want already-registered", err)
	}
	if reg.Get(ctx, "a") == nil {
		t.Fatal("Get(a) = nil after Add")
	}

	b := &namedTool{name: "a"}
	if err := reg.Apply(ctx, []contract.Callable{b, &namedTool{name: "b"}}, nil); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if reg.Get(ctx, "a") != contract.Callable(b) {
		t.Fatal("Apply did not upsert a")
	}
	if reg.Get(ctx, "b") == nil {
		t.Fatal("Apply did not add b")
	}

	if err := reg.Apply(ctx, nil, []string{"a"}); err != nil {
		t.Fatalf("Apply remove: %v", err)
	}
	if reg.Get(ctx, "a") != nil {
		t.Fatal("tool still present after Apply remove")
	}

	if err := reg.Remove(ctx, "b"); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if reg.Get(ctx, "b") != nil {
		t.Fatal("tool still present after Remove")
	}
	if err := reg.Remove(ctx, "b"); !strings.Contains(err.Error(), "not found") {
		t.Fatalf("Remove(missing) err = %v, want not-found", err)
	}
}

// TestRegistry_ApplySameNameInBothListsRemoves pins Apply's precedence when one
// name appears in both lists: upsert runs first, remove second, so the name is
// gone. Pinning that order turns an accident of statement order into a stated
// contract — without it a future reordering would silently change which
// callables survive, and callers that batch an update with a deletion would
// keep a tool they asked to drop.
//
// TestRegistry_ApplySameNameInBothListsRemoves 锁定 Apply 在同一个名字同时出现在两个
// 列表时的优先顺序：先执行 upsert，再执行 remove，故该名字最终被删除。锁定这个顺序
// 把目前只是语句顺序的偶然结果变成明确的契约——否则将来重排会静默改变哪些可调用对象
// 存活，而把更新与删除放在同一批的调用方会留下一个它要求删除的工具。
func TestRegistry_ApplySameNameInBothListsRemoves(t *testing.T) {
	ctx := context.Background()
	reg := New(nil)
	if err := reg.Add(ctx, &namedTool{name: "x"}); err != nil {
		t.Fatalf("Add: %v", err)
	}

	// Same name in both lists: upsert a replacement, then remove it.
	if err := reg.Apply(ctx, []contract.Callable{&namedTool{name: "x"}}, []string{"x"}); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if got := reg.Get(ctx, "x"); got != nil {
		t.Fatalf("Get(x) = %v, want nil: remove wins over upsert for the same name", got)
	}
	if n := len(reg.List(ctx)); n != 0 {
		t.Fatalf("List length = %d, want 0", n)
	}
}

// TestRegistry_ApplyIsAtomicForReaders pins that a concurrent reader never
// observes the intermediate state of an Apply — not the freshly-upserted
// callable before the removal lands, and not a partially-applied batch. Apply
// holds the write lock for both lists, so every reader sees either the state
// before the call or the state after it.
//
// TestRegistry_ApplyIsAtomicForReaders 锁定并发读者绝不会观察到 Apply 的中间态——既
// 不会看到刚刚 upsert 而尚未 remove 的可调用对象，也不会看到部分应用的批次。Apply 对
// 两个列表持有写锁，故每个读者看到的要么是调用前、要么是调用后的状态。
func TestRegistry_ApplyIsAtomicForReaders(t *testing.T) {
	ctx := context.Background()
	reg := New(nil)

	// Seed a tool that a reader can look for.
	if err := reg.Add(ctx, &namedTool{name: "seed"}); err != nil {
		t.Fatalf("Add: %v", err)
	}

	const iterations = 200
	done := make(chan struct{})
	var observedIntermediate atomic.Bool

	go func() {
		defer close(done)
		for i := 0; i < iterations; i++ {
			// A batch that upserts "gone" and removes it in the same call: the
			// intermediate state contains "gone", the final state does not.
			if err := reg.Apply(ctx,
				[]contract.Callable{&namedTool{name: "gone"}},
				[]string{"gone"},
			); err != nil {
				return
			}
		}
	}()

	for i := 0; i < iterations; i++ {
		if reg.Get(ctx, "gone") != nil {
			observedIntermediate.Store(true)
			break
		}
	}
	<-done

	if observedIntermediate.Load() {
		t.Fatal("a reader observed the upserted callable before its removal landed: Apply is not atomic")
	}
	if reg.Get(ctx, "seed") == nil {
		t.Fatal("the seeded tool vanished: Apply disturbed unrelated state")
	}
}

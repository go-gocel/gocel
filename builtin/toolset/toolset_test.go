package toolset_test

import (
	"testing"

	"github.com/go-gocel/gocel/builtin/toolset"
)

// TestGeneralOffersTheDefaultSet pins the default tool set, in order, with no
// duplicate names. The order is part of the contract (a caller may render or
// diff the offered tools) and a duplicate name would fail registration, so both
// must fail here rather than reach a model.
//
// TestGeneralOffersTheDefaultSet 固定默认工具集及其顺序，且名称不重复。顺序属于
// 契约的一部分（调用方可能据此展示或对比工具清单），而重名会导致注册失败，故两者都
// 必须在此失败，而不是抵达模型。
func TestGeneralOffersTheDefaultSet(t *testing.T) {
	got := toolset.General()
	want := []string{"read", "write", "edit", "grep", "find", "terminal"}

	if len(got) != len(want) {
		t.Fatalf("General() offers %d tools, want %d", len(got), len(want))
	}
	seen := make(map[string]bool, len(got))
	for i, name := range want {
		if got[i].Name() != name {
			t.Fatalf("General()[%d] = %q, want %q", i, got[i].Name(), name)
		}
		if seen[name] {
			t.Fatalf("General() offers %q more than once", name)
		}
		seen[name] = true
	}
}

package abi

import (
	"context"
	"testing"

	"github.com/go-gocel/gocel/contract"
	"github.com/go-gocel/gocel/protocol"
)

type invokerFunc func(context.Context, string) (string, error)

func (f invokerFunc) Invoke(ctx context.Context, _ contract.RunContext, argsJSON string) (string, error) {
	return f(ctx, argsJSON)
}

func TestAdaptToolRunsWithEnvAndReportsMeta(t *testing.T) {
	tl := AdaptCallable(ExtCallable{Name: "echo", Source: "lua"}, invokerFunc(func(_ context.Context, args string) (string, error) {
		return "echo:" + args, nil
	}))
	out, err := tl.Run(context.Background(), nil, `{"a":1}`)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out != `echo:{"a":1}` {
		t.Fatalf("out = %q", out)
	}
	if tl.Meta().Source != "lua" {
		t.Fatalf("source = %q", tl.Meta().Source)
	}
	if tl.Name() != "echo" {
		t.Fatalf("name = %q", tl.Name())
	}
}

// TestParseEffectsUsesCanonicalVocabulary proves the adapter accepts the new
// evolve class and the canonical user_data name (plus its input alias), and
// that an unknown name is rejected at the boundary (contract-first) instead of
// being silently dropped.
//
// TestParseEffectsUsesCanonicalVocabulary 证明适配器接受新的 evolve 类与规范名
// user_data（及其输入别名），且在边界拒绝未知名字（契约优先），而非静默丢弃。
func TestParseEffectsUsesCanonicalVocabulary(t *testing.T) {
	got, err := ParseEffects([]string{"evolve", "read", "userdata"})
	if err != nil {
		t.Fatalf("ParseEffects: %v", err)
	}
	want := []protocol.Effect{protocol.EffectEvolve, protocol.EffectRead, protocol.EffectUserData}
	if len(got) != len(want) {
		t.Fatalf("ParseEffects = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("ParseEffects = %v, want %v", got, want)
		}
	}
	if _, err := ParseEffects([]string{"read", "nonsense"}); err == nil {
		t.Fatal("an unknown effect name must be rejected, not silently ignored")
	}
}

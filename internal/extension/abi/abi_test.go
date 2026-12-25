package abi

import (
	"bytes"
	"context"
	"github.com/go-gocel/gocel/admission"
	"github.com/go-gocel/gocel/extension"
	"github.com/go-gocel/gocel/internal/obs"
	"log/slog"
	"strings"
	"testing"
)

type invokerFunc func(context.Context, string) (string, error)

func (f invokerFunc) Invoke(ctx context.Context, _ extension.Run, argsJSON string) (string, error) {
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

// TestParseEffectsUsesCanonicalVocabulary proves the adapter accepts the
// canonical effect names (including the user_data input alias), and that an
// unknown name is rejected at the boundary (contract-first) instead of being
// silently dropped.
//
// TestParseEffectsUsesCanonicalVocabulary 证明适配器接受规范效应名（含 user_data
// 的输入别名），且在边界拒绝未知名字（契约优先），而非静默丢弃。
func TestParseEffectsUsesCanonicalVocabulary(t *testing.T) {
	got, err := ParseEffects([]string{"write", "read", "userdata"})
	if err != nil {
		t.Fatalf("ParseEffects: %v", err)
	}
	want := []admission.Effect{admission.EffectWrite, admission.EffectRead, admission.EffectUserData}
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

func TestAdaptCallableLogsHostInvocationThroughContext(t *testing.T) {
	var buf bytes.Buffer
	ctx := obs.ContextWithLogger(context.Background(), slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	tl := AdaptCallable(ExtCallable{Name: "echo", Source: "lua"}, invokerFunc(func(_ context.Context, args string) (string, error) {
		return args, nil
	}))
	if _, err := tl.Run(ctx, nil, `{"a":1}`); err != nil {
		t.Fatalf("Run: %v", err)
	}
	out := buf.String()
	if !strings.Contains(out, "extension host invoke started") || !strings.Contains(out, "extension host invoke finished") {
		t.Fatalf("host invocation diagnostics missing from context logger output: %q", out)
	}
}

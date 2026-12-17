package callable_test

import (
	"context"
	"github.com/go-gocel/gocel/internal/channel"
	"github.com/go-gocel/gocel/internal/event"
	"github.com/go-gocel/gocel/internal/tools"
	"github.com/go-gocel/gocel/internal/workspace"
	"testing"

	"github.com/go-gocel/gocel/internal/tools/callable"
)

// testEnv is a minimal tools.Run implementation for tool tests.
type testEnv struct{}

func (testEnv) Invocation() string             { return "inv" }
func (testEnv) RunPath() string                { return "agent" }
func (testEnv) Workspace() workspace.Workspace { return nil }
func (testEnv) Channel() channel.Channel       { return nil }
func (testEnv) Sampler() tools.Sampler         { return nil }
func (testEnv) Emit(context.Context, *event.Frame) bool {
	return false
}
func TestNewRequiresEnvParameter(t *testing.T) {
	if _, err := callable.New("bad", func(ctx context.Context) string { return "x" }); err == nil {
		t.Fatal("expected error for missing env parameter")
	}
}

func TestNewInjectsEnvAndHidesItFromSchema(t *testing.T) {
	var got tools.Run
	ft, err := callable.New("probe",
		func(ctx context.Context, env tools.Run, args struct {
			N int `json:"n"`
		}) string {
			got = env
			return "ok"
		},
		callable.WithDescription("probe"),
	)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	out, err := ft.Run(context.Background(), testEnv{}, `{"n":1}`)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out != "ok" {
		t.Fatalf("out = %q", out)
	}
	if got == nil {
		t.Fatal("env was not injected")
	}
	props, _ := ft.Schema()["properties"].(map[string]any)
	if _, ok := props["env"]; ok {
		t.Fatal("env must not appear in the JSON schema")
	}
	if _, ok := props["n"]; !ok {
		t.Fatalf("expected n property, got %v", props)
	}
}

func TestFuncMeta(t *testing.T) {
	ft, err := callable.New("m", func(ctx context.Context, env tools.Run) string { return "" },
		callable.WithDescription("desc"), callable.WithSource("go"))
	if err != nil {
		t.Fatal(err)
	}
	m := ft.Meta()
	if m.Source != "go" {
		t.Fatalf("source = %q", m.Source)
	}
}

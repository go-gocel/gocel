package callable_test

import (
	"context"
	"testing"

	"github.com/go-gocel/gocel/contract"
	"github.com/go-gocel/gocel/ext/callable"
	"github.com/go-gocel/gocel/protocol"
)

// testEnv is a minimal contract.RunContext implementation for tool tests.
type testEnv struct{}

func (testEnv) Invocation() string              { return "inv" }
func (testEnv) SessionID() string               { return "sess" }
func (testEnv) RunPath() string                 { return "agent" }
func (testEnv) Workspace() contract.Workspace { return nil }
func (testEnv) State() contract.StateManager    { return nil }
func (testEnv) Channel() contract.Channel       { return nil }
func (testEnv) Facts() protocol.RuntimeFacts    { return protocol.RuntimeFacts{} }
func (testEnv) Policy() contract.Policy         { return contract.AllowAllEffects{} }
func (testEnv) Sampler() contract.Sampler       { return nil }
func (testEnv) Phase() contract.Phase           { return contract.PhaseRunning }
func (testEnv) SetPhase(contract.Phase)         {}
func (testEnv) RequestInput(context.Context, protocol.PendingInput) (protocol.Inbound, error) {
	return protocol.Inbound{}, contract.ErrInputUnavailable
}
func (testEnv) Pending() (protocol.PendingInput, bool) { return protocol.PendingInput{}, false }
func (testEnv) Emit(context.Context, *protocol.Frame) bool {
	return false
}

func TestNewRequiresEnvParameter(t *testing.T) {
	if _, err := callable.New("bad", func(ctx context.Context) string { return "x" }); err == nil {
		t.Fatal("expected error for missing env parameter")
	}
}

func TestNewInjectsEnvAndHidesItFromSchema(t *testing.T) {
	var got contract.RunContext
	ft, err := callable.New("probe",
		func(ctx context.Context, env contract.RunContext, args struct {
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
	ft, err := callable.New("m", func(ctx context.Context, env contract.RunContext) string { return "" },
		callable.WithDescription("desc"), callable.WithSource("go"))
	if err != nil {
		t.Fatal(err)
	}
	m := ft.Meta()
	if m.Source != "go" {
		t.Fatalf("source = %q", m.Source)
	}
}

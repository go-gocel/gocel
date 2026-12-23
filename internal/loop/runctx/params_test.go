package runctx

import (
	"testing"

	"github.com/go-gocel/gocel/channel"
	"github.com/go-gocel/gocel/internal/loop/state"
	"github.com/go-gocel/gocel/workspace"
)

// TestNewRunContextParamsLandOnAccessors pins the Params contract: each field
// is readable through the accessor named for it, with no positional
// translation in between.
//
// TestNewRunContextParamsLandOnAccessors 固定 Params 契约：每个字段都可经以其命名的
// 访问器读出，中间没有任何位置翻译。
func TestNewRunContextParamsLandOnAccessors(t *testing.T) {
	ws, err := workspace.Open(t.TempDir())
	if err != nil {
		t.Fatalf("workspace.Open: %v", err)
	}
	st := state.NewStateManager()
	ch := channel.New()
	env := NewRunContext(Params{
		SessionID:  "sess",
		Invocation: "inv",
		RunPath:    "agent",
		Workspace:  ws,
		State:      st,
		Channel:    ch,
	})
	if env.SessionID() != "sess" || env.Invocation() != "inv" || env.RunPath() != "agent" {
		t.Fatalf("identity: %q %q %q", env.SessionID(), env.Invocation(), env.RunPath())
	}
	if env.Workspace() != ws || env.State() != st || env.Channel() != ch {
		t.Fatal("resources did not land on their accessors")
	}
}

// TestNewRunContextZeroParams pins that the zero Params yields a usable run
// context and the policy default is the permissive one.
//
// TestNewRunContextZeroParams 固定零值 Params 产出可用的运行环境，策略默认为宽松。
func TestNewRunContextZeroParams(t *testing.T) {
	env := NewRunContext(Params{})
	if env.Policy() == nil {
		t.Fatal("zero Params: Policy() = nil, want the AllowAll default")
	}
	if env.Phase() != PhaseRunning {
		t.Fatalf("zero Params: Phase() = %q, want running", env.Phase())
	}
}

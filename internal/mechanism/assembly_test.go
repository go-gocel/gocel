package mechanism_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/go-gocel/gocel/contract"
	"github.com/go-gocel/gocel/extension/abi"
	"github.com/go-gocel/gocel/internal/mechanism"
	"github.com/go-gocel/gocel/protocol"
)

// recordingModule records every ExtEvent its OnEvent receives.
type recordingModule struct {
	mu     sync.Mutex
	events []abi.ExtEvent
}

func (m *recordingModule) OnEvent(_ context.Context, _ contract.RunContext, evt abi.ExtEvent) (abi.ExtEvent, error) {
	m.mu.Lock()
	m.events = append(m.events, evt)
	m.mu.Unlock()
	return abi.ExtEvent{}, nil
}

// TestNewHooksIsFrameSource pins the wiring defect: a module's on_event
// observes agent/step lifecycle through contract.FrameSource, so the
// registrar the assembly root produces must expose the session channel.
// Before the fix hooks.Hooks implemented only Registrar, so observeFrames
// (ext/abi) always took its no-op branch and no module ever received a
// lifecycle event in production.
func TestNewHooksIsFrameSource(t *testing.T) {
	w := mechanism.Assemble{}
	ch := w.NewChannel()
	hooks := w.NewHooks(ch)

	src, ok := hooks.(contract.FrameSource)
	if !ok {
		t.Fatalf("Assemble.NewHooks(ch) = %T, does not implement contract.FrameSource", hooks)
	}
	if src.Channel() != ch {
		t.Fatalf("FrameSource.Channel() = %p, want the channel passed to NewHooks (%p)", src.Channel(), ch)
	}
}

// TestModuleObservesLifecycleFrames drives the real path end to end: a
// module registers on the assembled registrar, the engine publishes a
// step_start frame on the session channel, and the module's on_event
// receives it.
func TestModuleObservesLifecycleFrames(t *testing.T) {
	w := mechanism.Assemble{}
	ch := w.NewChannel()
	m := &recordingModule{}

	detach := abi.AdaptHooks(m).RegisterHooks(w.NewHooks(ch))
	defer detach()

	ch.Publish(&protocol.Frame{
		Kind:       protocol.FrameMark,
		Mark:       protocol.MarkStepStart,
		Invocation: "inv-1",
		RunPath:    "agent",
		Meta:       map[string]any{"step_index": 3},
	})

	// Events iterate on a goroutine; wait for the observation to land.
	deadline := waitUpTo(t, func() bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		return len(m.events) > 0
	})
	if !deadline {
		t.Fatalf("module received no lifecycle event; OnEvent is never called through the assembled registrar")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if got := m.events[0].Type; got != abi.EventStepStart {
		t.Fatalf("event type = %q, want %q", got, abi.EventStepStart)
	}
}

func waitUpTo(t *testing.T, cond func() bool) bool {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return true
		}
		time.Sleep(5 * time.Millisecond)
	}
	return cond()
}

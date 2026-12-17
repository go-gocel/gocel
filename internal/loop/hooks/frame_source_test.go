package hooks_test

import (
	"context"
	"github.com/go-gocel/gocel/internal/channel"
	"github.com/go-gocel/gocel/internal/event"
	"github.com/go-gocel/gocel/internal/extension/abi"
	extcontract "github.com/go-gocel/gocel/internal/extension/contract"
	"github.com/go-gocel/gocel/internal/loop/hooks"
	"github.com/go-gocel/gocel/internal/tools"
	"sync"
	"testing"
	"time"
)

// recordingModule records every ExtEvent its OnEvent receives.
type recordingModule struct {
	mu     sync.Mutex
	events []abi.ExtEvent
}

func (m *recordingModule) OnEvent(_ context.Context, _ tools.Run, evt abi.ExtEvent) (abi.ExtEvent, error) {
	m.mu.Lock()
	m.events = append(m.events, evt)
	m.mu.Unlock()
	return abi.ExtEvent{}, nil
}

// TestNewHooksIsFrameSource pins the wiring promise: a module's on_event
// observes agent/step lifecycle through extcontract.FrameSource, so the
// registrar the assembly root produces must expose the session channel.
// Before the fix hooks.Hooks implemented only Registrar, so observeFrames
// (ext/abi) always took its no-op branch and no module ever received a
// lifecycle event in production.
func TestNewHooksIsFrameSource(t *testing.T) {
	ch := channel.New()
	reg := hooks.NewHooks(ch)

	var src extcontract.FrameSource = reg
	_ = src // compile-time: the session registrar must expose the frame source
	// The source streams what the channel carries: publish one event and read
	// it back through the source.
	ch.Publish(&channel.Event{Payload: &event.Frame{Kind: event.FrameMark, Mark: event.MarkAgentStart}})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var seen *event.Frame
	for ev := range src.Events(ctx) {
		if fr, ok := ev.Payload.(*event.Frame); ok {
			seen = fr
		}
		break
	}
	if seen == nil || seen.Mark != event.MarkAgentStart {
		t.Fatalf("FrameSource.Events did not deliver the published frame")
	}
}

// TestModuleObservesLifecycleFrames drives the real path end to end: a
// module registers on the session's registrar, the engine publishes a
// step_start frame on the session channel, and the module's on_event
// receives it.
func TestModuleObservesLifecycleFrames(t *testing.T) {
	ch := channel.New()
	reg := hooks.NewHooks(ch)
	m := &recordingModule{}

	detach := abi.AdaptHooks(m).RegisterHooks(reg)
	defer detach()

	ch.Publish(&channel.Event{Payload: &event.Frame{
		Kind:       event.FrameMark,
		Mark:       event.MarkStepStart,
		Invocation: "inv-1",
		RunPath:    "agent",
		Meta:       map[string]any{"step_index": 3},
	}})

	// Events iterate on a goroutine; wait for the observation to land.
	deadline := waitUpTo(t, func() bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		return len(m.events) > 0
	})
	if !deadline {
		t.Fatalf("module received no lifecycle event; OnEvent is never called through the session registrar")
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

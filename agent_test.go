package gocel

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/go-gocel/gocel/protocol"
)

// recordingModel is a ChatModel fake that records the messages each Generate
// call receives and returns a fixed assistant message. It models a provider
// that answers without requesting tools, so a run ends after a single step.
type recordingModel struct {
	mu    sync.Mutex
	calls [][]*protocol.Message
}

func (m *recordingModel) CountTokens(_ context.Context, _ []*protocol.Message, _ ...protocol.GenOption) (int, error) {
	return 0, nil
}

func (m *recordingModel) Generate(_ context.Context, msgs []*protocol.Message, _ ...protocol.GenOption) (*protocol.Message, *protocol.TokenUsage, error) {
	m.mu.Lock()
	m.calls = append(m.calls, append([]*protocol.Message(nil), msgs...))
	m.mu.Unlock()
	return protocol.NewAssistantMessage("done"), nil, nil
}

func (m *recordingModel) Stream(_ context.Context, _ []*protocol.Message, _ ...protocol.GenOption) (protocol.StreamReader, error) {
	return nil, errors.New("recordingModel: Stream not expected")
}

func (m *recordingModel) snapshot() [][]*protocol.Message {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([][]*protocol.Message(nil), m.calls...)
}

// firstCall returns the messages of the model's first Generate call.
func (m *recordingModel) firstCall(t *testing.T) []*protocol.Message {
	t.Helper()
	calls := m.snapshot()
	if len(calls) == 0 {
		t.Fatal("model was never called")
	}
	return calls[0]
}

func mustAgent(t *testing.T, m protocol.ChatModel, opts ...Option) *Agent {
	t.Helper()
	a, err := New(append([]Option{WithModel(m)}, opts...)...)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return a
}

// TestAgentCallable_DoesNotClearSystemPrompt pins that running an agent as a
// tool does not blank the system prompt. The pre-fix path called run() with an
// empty AgentInput.SystemPrompt, which ran conv.SetSystemPrompt("") and dropped
// the agent's charter from the model context. The model must see the charter as
// the leading system message.
func TestAgentCallable_DoesNotClearSystemPrompt(t *testing.T) {
	m := &recordingModel{}
	child := mustAgent(t, m, WithSystemPrompt("child-charter"))

	callable := child.Callables()[0]
	if _, err := callable.Run(context.Background(), nil, `{"message":"hi"}`); err != nil {
		t.Fatalf("Run: %v", err)
	}

	msgs := m.firstCall(t)
	if len(msgs) == 0 {
		t.Fatal("model received no messages")
	}
	first := msgs[0]
	if first.Role != protocol.RoleSystem {
		t.Fatalf("first message role = %q, want %q; system prompt was cleared", first.Role, protocol.RoleSystem)
	}
	if first.Content != "child-charter" {
		t.Fatalf("first message content = %q, want %q", first.Content, "child-charter")
	}
}

// TestAgentCallable_DoesNotShareHistoryBetweenCalls pins that two calls of the
// same agent-as-tool do not share a conversation. The pre-fix path reused
// c.agent.conversation across calls, so the second call inherited the first
// call's transcript. Each call must see only its own user message (plus the
// charter).
func TestAgentCallable_DoesNotShareHistoryBetweenCalls(t *testing.T) {
	m := &recordingModel{}
	child := mustAgent(t, m, WithSystemPrompt("child-charter"))
	callable := child.Callables()[0]

	if _, err := callable.Run(context.Background(), nil, `{"message":"first"}`); err != nil {
		t.Fatalf("first Run: %v", err)
	}
	if _, err := callable.Run(context.Background(), nil, `{"message":"second"}`); err != nil {
		t.Fatalf("second Run: %v", err)
	}

	calls := m.snapshot()
	if len(calls) != 2 {
		t.Fatalf("model called %d times, want 2", len(calls))
	}
	second := calls[1]
	for _, msg := range second {
		if msg.Role == protocol.RoleUser && msg.Content == "first" {
			t.Fatalf("second call inherited first call's user message; conversation was shared")
		}
	}
	// The second call must still carry its own user message.
	var sawSecond bool
	for _, msg := range second {
		if msg.Role == protocol.RoleUser && msg.Content == "second" {
			sawSecond = true
		}
	}
	if !sawSecond {
		t.Fatal("second call did not carry its own user message")
	}
}

package conversation_test

import (
	"context"
	"testing"

	"github.com/go-gocel/gocel/internal/conversation"
	"github.com/go-gocel/gocel/protocol"
)

// TestMemory_AppendThenContext pins the commit-then-read contract: what the
// loop appends is exactly what the next model call reads back, in order.
func TestMemory_AppendThenContext(t *testing.T) {
	conv := conversation.New()
	conv.Append(protocol.NewUserMessage("a"), protocol.NewUserMessage("b"))
	conv.Append(protocol.NewAssistantMessage("c"))

	got := conv.Context(context.Background())
	want := []string{"a", "b", "c"}
	if len(got) != len(want) {
		t.Fatalf("context length = %d, want %d", len(got), len(want))
	}
	for i, w := range want {
		if got[i].Content != w {
			t.Fatalf("context[%d].Content = %q, want %q", i, got[i].Content, w)
		}
	}
}

// TestMemory_ContextIsCopy pins that a reader cannot mutate durable history
// through the slice it was handed — interceptors rewrite the model call, never
// the conversation.
func TestMemory_ContextIsCopy(t *testing.T) {
	conv := conversation.New()
	conv.Append(protocol.NewUserMessage("keep"))

	got := conv.Context(context.Background())
	got[0] = protocol.NewUserMessage("mutated")

	if after := conv.Context(context.Background()); after[0].Content != "keep" {
		t.Fatalf("history mutated through Context: %q", after[0].Content)
	}
}

// TestMemory_EmptyContext pins that an empty history yields an empty list, not
// nil — "no messages" is a fact, not an absence.
func TestMemory_EmptyContext(t *testing.T) {
	if got := conversation.New().Context(context.Background()); got == nil || len(got) != 0 {
		t.Fatalf("empty context = %#v, want empty non-nil", got)
	}
}

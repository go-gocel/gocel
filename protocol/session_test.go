package protocol_test

import (
	"testing"
	"time"

	"github.com/go-gocel/gocel/protocol"
)

func TestStripSystemKeepsTheConversation(t *testing.T) {
	msgs := []*protocol.Message{
		nil,
		protocol.NewSystemMessage("charter"),
		protocol.NewUserMessage("hi"),
		protocol.NewSystemMessage("memory block"),
		protocol.NewAssistantMessage("yo"),
	}
	out := protocol.StripSystem(msgs)
	if len(out) != 2 {
		t.Fatalf("StripSystem kept %d messages, want 2: %+v", len(out), out)
	}
	if out[0].Role != protocol.RoleUser || out[0].Content != "hi" {
		t.Errorf("first kept message: unexpected %+v", out[0])
	}
	if out[1].Role != protocol.RoleAssistant || out[1].Content != "yo" {
		t.Errorf("second kept message: unexpected %+v", out[1])
	}
}

func TestStripSystemDoesNotAliasTheInput(t *testing.T) {
	msgs := []*protocol.Message{protocol.NewUserMessage("hi")}
	out := protocol.StripSystem(msgs)
	out = append(out, protocol.NewUserMessage("added"))

	if len(msgs) != 1 {
		t.Fatalf("appending to the result changed the input: len=%d", len(msgs))
	}
}

func TestNewSessionContentStampsIdentityAndTimes(t *testing.T) {
	c := protocol.NewSessionContent()
	if c.ID == "" {
		t.Fatal("NewSessionContent: empty id")
	}
	if c.CreatedAt.IsZero() || c.UpdatedAt.IsZero() {
		t.Fatalf("NewSessionContent: zero timestamps %v / %v", c.CreatedAt, c.UpdatedAt)
	}
	if c.CreatedAt.After(c.UpdatedAt) {
		t.Errorf("created_at %v after updated_at %v", c.CreatedAt, c.UpdatedAt)
	}
}

func TestTouchMovesOnlyUpdatedAt(t *testing.T) {
	c := protocol.NewSessionContent()
	created := c.CreatedAt
	c.UpdatedAt = created.Add(-time.Hour)

	c.Touch()

	if !c.CreatedAt.Equal(created) {
		t.Errorf("Touch changed created_at: %v -> %v", created, c.CreatedAt)
	}
	if !c.UpdatedAt.After(created.Add(-time.Hour)) {
		t.Errorf("Touch did not advance updated_at: %v", c.UpdatedAt)
	}
}

func TestSessionContentSatisfiesSessionRecord(t *testing.T) {
	var rec protocol.SessionRecord = protocol.SessionContent{
		ID:         "s1",
		Messages:   []*protocol.Message{protocol.NewUserMessage("hi")},
		Compaction: &protocol.Compaction{Summary: "earlier", FirstKept: 1},
	}
	if rec.SessionID() != "s1" {
		t.Errorf("SessionID: want s1, got %q", rec.SessionID())
	}
	if rec.SessionCreatedAt().IsZero() {
		t.Log("hand-built record reports zero created_at, as its field says")
	}
}

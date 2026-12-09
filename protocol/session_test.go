package protocol_test

import (
	"testing"
	"time"

	"github.com/go-gocel/gocel/protocol"
)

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

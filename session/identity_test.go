package session

import (
	"strings"
	"testing"
)

func TestSessionID(t *testing.T) {
	id1 := SessionID()
	id2 := SessionID()
	if !strings.HasPrefix(id1, "sess_") {
		t.Fatalf("SessionID %q does not start with sess_", id1)
	}
	if !strings.HasPrefix(id2, "sess_") {
		t.Fatalf("SessionID %q does not start with sess_", id2)
	}
	if id1 == id2 {
		t.Fatal("SessionIDs should be unique")
	}
}

func TestInvocationID(t *testing.T) {
	id1 := NewInvocationID()
	id2 := NewInvocationID()
	if !strings.HasPrefix(id1, "inv_") {
		t.Fatalf("NewInvocationID %q does not start with inv_", id1)
	}
	if id1 == id2 {
		t.Fatal("invocation IDs should be unique")
	}
}

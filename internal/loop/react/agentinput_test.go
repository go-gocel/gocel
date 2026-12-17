package react

import (
	"testing"

	"github.com/go-gocel/gocel/internal/model"
)

func TestAgentInput(t *testing.T) {
	in := &AgentInput{
		Messages:     []*model.Message{model.NewUserMessage("hi")},
		SystemPrompt: "be helpful",
		StreamMode:   true,
		MaxSteps:     10,
		Meta:         map[string]any{"k": "v"},
	}
	if len(in.Messages) != 1 {
		t.Fatal("messages mismatch")
	}
	if in.SystemPrompt != "be helpful" {
		t.Fatal("system prompt mismatch")
	}
	if !in.StreamMode {
		t.Fatal("expected streaming mode enabled")
	}
	if in.MaxSteps != 10 {
		t.Fatal("max steps mismatch")
	}
}

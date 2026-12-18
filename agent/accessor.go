package agent

import (
	"context"
	"iter"

	"github.com/go-gocel/gocel/channel"
	"github.com/go-gocel/gocel/conversation"
	"github.com/go-gocel/gocel/event"
	"github.com/go-gocel/gocel/extension"
	"github.com/go-gocel/gocel/model"
)

// ── Accessors ──────────────────────────────────────────────────────────────

// NewConversation creates the conversation state a turn drives: the window
// policy, derived from the agent's model and toolset.
func (a *Agent) NewConversation() conversation.Conversation {
	return a.newConversation()
}

// Registry returns the agent's callable set — the runtime mutation handle:
// Apply atomically replaces membership, and the next model call sees the new
// set.
func (a *Agent) Registry() extension.Registry { return a.registry }

// Channel returns the session's channel: the event stream and the input
// stream. Frames travel inside its envelopes; Events unwraps them.
func (a *Agent) Channel() channel.Channel { return a.channel }

// Events streams the session's frames: what the channel still replays, then
// live. Envelopes carrying anything else are skipped.
func (a *Agent) Events(ctx context.Context) iter.Seq[*event.Frame] {
	return func(yield func(*event.Frame) bool) {
		if a.channel == nil {
			return
		}
		for ev := range a.channel.Events(ctx) {
			if fr, ok := ev.Payload.(*event.Frame); ok && !yield(fr) {
				return
			}
		}
	}
}

// TurnInput builds one turn's input from a user message.
func (a *Agent) TurnInput(text string) Input {
	return Input{Messages: []*model.Message{model.NewUserMessage(text)}}
}

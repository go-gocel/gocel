package agent

import (
	"context"
	"iter"

	"github.com/go-gocel/gocel/internal/channel"
	"github.com/go-gocel/gocel/internal/event"
	extcontract "github.com/go-gocel/gocel/internal/extension/contract"
	"github.com/go-gocel/gocel/internal/loop/conversation"
	"github.com/go-gocel/gocel/internal/loop/react"
	"github.com/go-gocel/gocel/internal/model"
	"github.com/go-gocel/gocel/internal/tools"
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
func (a *Agent) Registry() tools.Registry { return a.registry }

// Registrar returns the agent's hook collection.
func (a *Agent) Registrar() extcontract.Registrar { return a.hooks }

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

// Seq is the channel's watermark, read before a turn starts.
func (a *Agent) Seq() uint64 { return a.channel.Seq() }

// TurnInput builds one turn's input from a user message.
func (a *Agent) TurnInput(text string) react.AgentInput {
	return react.AgentInput{Messages: []*model.Message{model.NewUserMessage(text)}}
}

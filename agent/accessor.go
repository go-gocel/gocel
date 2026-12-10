package agent

import "github.com/go-gocel/gocel/contract"

// ── Accessors ──────────────────────────────────────────────────────────────

// NewConversation creates a fresh in-memory conversation.
func (a *Agent) NewConversation() contract.Conversation {
	return mechanism.Assemble{}.NewConversation()
}

// Registry returns the agent's callable set.
func (a *Agent) Registry() contract.Registry { return a.registry }

// Registrar returns the agent's hook collection.
func (a *Agent) Registrar() contract.Registrar { return a.hooks }

// Channel returns the frame stream the agent publishes to.
func (a *Agent) Channel() contract.Channel { return a.channel }

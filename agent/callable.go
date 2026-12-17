package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	extcontract "github.com/go-gocel/gocel/internal/extension/contract"
	react "github.com/go-gocel/gocel/internal/loop/react"
	"github.com/go-gocel/gocel/internal/model"
	"strings"

	"github.com/go-gocel/gocel/internal/tools"
)

// ── Agent as Extension ─────────────────────────────────────────────────────

// agentToolDocumentation is the description the model sees for a published
// agent. It states the call contract — one task, one turn.
const agentToolDocumentation = "Run this agent on a task and return its final answer. " +
	"Pass the task as the message; the agent works in the session's context."

var errEmptyAgentMessage = errors.New("gocel: agent tool: empty message")

// Extension returns the agent as a extcontract.Extension — a native extension
// whose one callable is this agent. It is the top-level export: a host
// installs one Extension and the model gains the agent as a tool.
func (a *Agent) Extension() extcontract.Extension {
	return extcontract.NewExtension(a.name, a.Callables(), nil)
}

// Callables returns the agent's callable position: one callable that runs a
// single turn and returns the agent's final answer as text.
func (a *Agent) Callables() []tools.Callable {
	return []tools.Callable{&agentCallable{agent: a}}
}

// agentCallable is the Callable view of an Agent.
type agentCallable struct{ agent *Agent }

var _ tools.Callable = (*agentCallable)(nil)

func (c *agentCallable) Name() string        { return c.agent.name }
func (c *agentCallable) Description() string { return agentToolDocumentation }
func (c *agentCallable) Schema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"message": map[string]any{
				"type":        "string",
				"description": "The task for the agent.",
			},
		},
		"required": []any{"message"},
	}
}
func (c *agentCallable) Meta() tools.ToolMeta {
	return tools.ToolMeta{
		Kind:   tools.ToolKindAgent,
		Source: tools.HostGo,
	}
}

func (c *agentCallable) Run(ctx context.Context, _ tools.Run, argsJSON string) (string, error) {
	message, err := decodeAgentArgs(argsJSON)
	if err != nil {
		return "", err
	}
	res, err := c.agent.RunTurn(ctx, c.agent.NewConversation(), react.AgentInput{
		Messages: []*model.Message{model.NewUserMessage(message)},
	})
	if err != nil {
		return "", err
	}
	if res.Err != nil {
		return "", res.Err
	}
	return res.Content, nil
}

func decodeAgentArgs(argsJSON string) (string, error) {
	var args struct {
		Message string `json:"message"`
	}
	if err := json.Unmarshal([]byte(argsJSON), &args); err != nil {
		return "", fmt.Errorf("gocel: agent tool: decode args: %w", err)
	}
	if strings.TrimSpace(args.Message) == "" {
		return "", errEmptyAgentMessage
	}
	return args.Message, nil
}

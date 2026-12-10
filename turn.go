package gocel

import (
	"context"
	"errors"

	"github.com/go-gocel/gocel/contract"
	"github.com/go-gocel/gocel/internal/loop"
	"github.com/go-gocel/gocel/model"
)

// ── Turn execution ────────────────────────────────────────────────────────

// RunTurn executes one turn over conv.
func (a *Agent) RunTurn(ctx context.Context, conv contract.Conversation, input protocol.AgentInput) (*protocol.Result, error) {
	if conv == nil {
		return nil, errors.New("gocel: Agent.RunTurn: nil conversation")
	}
	if input.SystemPrompt == "" {
		input.SystemPrompt = a.systemPrompt
	}
	if input.MaxSteps <= 0 {
		input.MaxSteps = a.maxSteps
	}
	return a.run(ctx, conv, input), nil
}

// run drives one turn over conv with the agent's per-turn objects.
func (a *Agent) run(ctx context.Context, conv contract.Conversation, input protocol.AgentInput) *protocol.Result {
	conv.SetSystemPrompt(input.SystemPrompt)

	m := mechanism.Assemble{}
	kernelInput := &contract.KernelInput{
		AgentName:    a.name,
		Conversation: conv,
		Input:        input.Messages,
		MaxSteps:     input.MaxSteps,
		StreamMode:   input.StreamMode,
	}
	return a.kernel.Run(ctx, a.newRunContext(m), a.newPorts(m), kernelInput)
}

// newPorts builds this turn's Ports from the session pieces the agent holds.
func (a *Agent) newPorts(m mechanism.Assemble) contract.Ports {
	return m.NewPorts(contract.PortsSpec{
		Model:     a.model,
		Registry:  a.registry,
		Hooks:     a.hooks,
		AgentName: a.name,
		State:     a.state,
	})
}

// newRunContext builds this turn's explicit environment.
func (a *Agent) newRunContext(m mechanism.Assemble) contract.RunContext {
	return m.NewRunContext(contract.RunContextSpec{
		SessionID:   protocol.SessionID(),
		Invocation:  protocol.SessionID(),
		RunPath:     a.name,
		Workspace:   a.workspace,
		State:       a.state,
		Channel:     a.channel,
		Environment: a.environment,
		Sampler:     m.NewSampler(a.model, a.hooks),
		Policy:      a.policy,

		InputResolver: a.inputResolver,
	})
}

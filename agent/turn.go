package agent

import (
	"context"
	"errors"
	"github.com/go-gocel/gocel/loop/conversation"
	"github.com/go-gocel/gocel/loop/exec"
	"github.com/go-gocel/gocel/loop/ports"
	react "github.com/go-gocel/gocel/loop/react"
	"github.com/go-gocel/gocel/loop/runctx"
	"github.com/go-gocel/gocel/session"
)

// ── Turn execution ────────────────────────────────────────────────────────

// RunTurn executes one turn over conv.
func (a *Agent) RunTurn(ctx context.Context, conv conversation.Conversation, input react.AgentInput) (*session.Result, error) {
	if conv == nil {
		return nil, errors.New("gocel: Agent.RunTurn: nil conversation")
	}
	a.mu.RLock()
	cfg := a.cfg
	a.mu.RUnlock()
	if input.SystemPrompt == "" {
		input.SystemPrompt = cfg.systemPrompt
	}
	if input.MaxSteps <= 0 {
		input.MaxSteps = cfg.maxSteps
	}
	return a.run(ctx, conv, input), nil
}

// run drives one turn over conv with the agent's per-turn objects.
func (a *Agent) run(ctx context.Context, conv conversation.Conversation, input react.AgentInput) *session.Result {
	conv.SetSystemPrompt(input.SystemPrompt)

	kernelInput := &react.KernelInput{
		AgentName:    a.name,
		Conversation: conv,
		Input:        input.Messages,
		MaxSteps:     input.MaxSteps,
		StreamMode:   input.StreamMode,
	}
	return a.kernel.Run(ctx, a.newRunContext(), a.newPorts(), kernelInput)
}

// newPorts builds this turn's Ports from the session pieces the agent holds.
func (a *Agent) newPorts() ports.Ports {
	return exec.NewExecutor(a.model, a.registry,
		exec.WithHooks(a.hooks),
		exec.WithAgentName(a.name),
		exec.WithStateManager(a.state),
	)
}

// newRunContext builds this turn's explicit environment. The sampler is the
// agent's one model through the interceptor chain, wired unconditionally: a
// run without it could not answer a sampling request.
func (a *Agent) newRunContext() runctx.RunContext {
	a.mu.RLock()
	cfg := a.cfg
	a.mu.RUnlock()
	var opts []runctx.RunContextOption
	opts = append(opts, runctx.WithSampler(exec.NewSampler(a.model, a.hooks)))
	if cfg.policy != nil {
		opts = append(opts, runctx.WithPolicy(cfg.policy))
	}
	if cfg.inputResolver != nil {
		opts = append(opts, runctx.WithInputResolver(cfg.inputResolver))
	}
	return runctx.NewRunContext(
		session.SessionID(), session.SessionID(), a.name,
		cfg.workspace, a.state, a.channel, cfg.environment, opts...,
	)
}

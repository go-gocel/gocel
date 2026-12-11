package agent

import (
	"context"
	"errors"
	"github.com/go-gocel/gocel/loop/conversation"
	"github.com/go-gocel/gocel/loop/ports"
	react "github.com/go-gocel/gocel/loop/react"
	"github.com/go-gocel/gocel/loop/runctx"
	"github.com/go-gocel/gocel/session"

	"github.com/go-gocel/gocel/loop"
	"github.com/go-gocel/gocel/turn"
)

// ── Turn execution ────────────────────────────────────────────────────────

// RunTurn executes one turn over conv.
func (a *Agent) RunTurn(ctx context.Context, conv conversation.Conversation, input react.AgentInput) (*session.Result, error) {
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
func (a *Agent) run(ctx context.Context, conv conversation.Conversation, input react.AgentInput) *session.Result {
	conv.SetSystemPrompt(input.SystemPrompt)

	m := loop.Assemble{}
	kernelInput := &react.KernelInput{
		AgentName:    a.name,
		Conversation: conv,
		Input:        input.Messages,
		MaxSteps:     input.MaxSteps,
		StreamMode:   input.StreamMode,
	}
	return a.kernel.Run(ctx, a.newRunContext(m), a.newPorts(m), kernelInput)
}

// newPorts builds this turn's Ports from the session pieces the agent holds.
func (a *Agent) newPorts(m loop.Assemble) ports.Ports {
	return m.NewPorts(loop.PortsSpec{
		Model:     a.model,
		Registry:  a.registry,
		Hooks:     a.hooks,
		AgentName: a.name,
		State:     a.state,
	})
}

// newRunContext builds this turn's explicit environment.
func (a *Agent) newRunContext(m loop.Assemble) runctx.RunContext {
	return m.NewRunContext(loop.RunContextSpec{
		SessionID:   session.SessionID(),
		Invocation:  session.SessionID(),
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

// Agent satisfies turn.Driver — the shape a call to turn.Run drives. The
// assertion lives here so the two stay pinned: turn owns the interface, agent
// owns the implementation, and neither knows the other's inside.
//
// Agent 满足 turn.Driver —— turn.Run 驱动的形状。断言放在这里，使二者钉在一起：
// turn 拥有接口，agent 拥有实现，双方都不必知道对方内部。
var _ turn.Driver = (*Agent)(nil)

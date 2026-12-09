package gocel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/go-gocel/gocel/builtin/toolset"
	"github.com/go-gocel/gocel/contract"
	"github.com/go-gocel/gocel/ext/set"
	"github.com/go-gocel/gocel/internal/mechanism"
	"github.com/go-gocel/gocel/protocol"
)

// Agent is a fully assembled, runnable agent. It owns the session mechanisms
// (kernel, registry, hooks, state, channel, conversation) directly — there is
// no intermediate assembly layer.
//
// Agent 是一个完全装配、可运行的 agent。它直接持有会话机制——不存在中间组装层。
type Agent struct {
	name  string
	model protocol.ChatModel

	kernel       contract.Kernel
	registry     contract.Registry
	hooks        contract.Registrar
	state        contract.StateManager
	channel      contract.Channel

	exts *set.Set

	workspace     contract.Workspace
	policy        contract.Policy
	systemPrompt  string
	maxSteps      int
	facts         func() protocol.RuntimeFacts
	sampler       contract.Sampler
	inputResolver contract.InputResolver
}

type agentConfig struct {
	name          string
	model         protocol.ChatModel
	workspace     contract.Workspace
	extensions    []contract.Extension
	policy        contract.Policy
	systemPrompt  string
	maxSteps      int
	facts         func() protocol.RuntimeFacts
	sampler       contract.Sampler
	inputResolver contract.InputResolver
}

type Option func(*agentConfig)

// WithName sets the agent's identity. Default: "gocel".
func WithName(name string) Option {
	return func(c *agentConfig) { c.name = name }
}

// WithModel sets the chat model. Required.
func WithModel(m protocol.ChatModel) Option {
	return func(c *agentConfig) { c.model = m }
}

// With installs extensions. When none are given, the general toolset is
// installed by default.
func With(exts ...contract.Extension) Option {
	return func(c *agentConfig) { c.extensions = append(c.extensions, exts...) }
}

// WithWorkspace sets the filesystem sandbox.
func WithWorkspace(w contract.Workspace) Option {
	return func(c *agentConfig) { c.workspace = w }
}

// WithPolicy sets the effect-permission policy.
func WithPolicy(p contract.Policy) Option {
	return func(c *agentConfig) { c.policy = p }
}

// WithSystemPrompt sets the charter prepended to every model context.
func WithSystemPrompt(s string) Option {
	return func(c *agentConfig) { c.systemPrompt = s }
}

// WithMaxSteps caps steps per turn. 0 means unlimited steps (default).
func WithMaxSteps(n int) Option {
	return func(c *agentConfig) { c.maxSteps = n }
}

// WithRuntimeFacts supplies the session facts the model sees.
func WithRuntimeFacts(f func() protocol.RuntimeFacts) Option {
	return func(c *agentConfig) { c.facts = f }
}

// WithSampler supplies a model for sub-system completions.
func WithSampler(s contract.Sampler) Option {
	return func(c *agentConfig) { c.sampler = s }
}

// WithInputResolver supplies the human-in-the-loop strategy.
func WithInputResolver(r contract.InputResolver) Option {
	return func(c *agentConfig) { c.inputResolver = r }
}

// New assembles an Agent. Only WithModel is required.
func New(opts ...Option) (*Agent, error) {
	cfg := agentConfig{name: "gocel", maxSteps: 0}
	for _, o := range opts {
		o(&cfg)
	}
	if cfg.model == nil {
		return nil, errors.New("gocel: model is required")
	}
	if len(cfg.extensions) == 0 {
		cfg.extensions = []contract.Extension{
			contract.NewExtension("builtin", toolset.General(), nil),
		}
	}

	m := mechanism.Assemble{}
	// The channel exists before the hook collection: the registrar handed to
	// extensions observes lifecycle frames on it, so it must be built over
	// the session's own channel.
	channel := m.NewChannel()
	a := &Agent{
		name:  cfg.name,
		model: cfg.model,

		kernel:       m.NewKernel(),
		registry:     m.NewRegistry(),
		hooks:        m.NewHooks(channel),
		state:        m.NewStateManager(),
		channel:      channel,

		workspace:     cfg.workspace,
		policy:        cfg.policy,
		systemPrompt:  cfg.systemPrompt,
		maxSteps:      cfg.maxSteps,
		facts:         cfg.facts,
		sampler:       cfg.sampler,
		inputResolver: cfg.inputResolver,
	}

	ctx := context.Background()
	exts, err := set.NewSet(a.registry, a.hooks)
	if err != nil {
		return nil, err
	}
	a.exts = exts
	for _, ext := range cfg.extensions {
		if err := a.rejectForeignCallableNames(ctx, ext); err != nil {
			_ = ext.Release()
			return nil, err
		}
		if err := a.exts.Install(ctx, ext); err != nil {
			return nil, err
		}
	}

	return a, nil
}

// rejectForeignCallableNames fails when one of ext's callable names is already
// owned by a DIFFERENT installed extension. Same-name reinstall (the set's
// documented replace-in-place semantics) stays allowed; what is rejected is a
// silent cross-extension takeover, where a later extension would quietly
// shadow a tool the model already sees from another. Admission is the
// assembly root's job: ext/set intentionally knows nothing about other
// extensions' tool ownership.
func (a *Agent) rejectForeignCallableNames(ctx context.Context, ext contract.Extension) error {
	installed := a.exts.List()
	owner := make(map[string]string, len(installed))
	for _, info := range installed {
		for _, n := range info.Callables {
			owner[n] = info.Name
		}
	}
	for _, c := range ext.Callables() {
		if c == nil {
			continue
		}
		if o, taken := owner[c.Name()]; taken && o != ext.Name() {
			return fmt.Errorf("gocel: extension %q: callable %q already registered by extension %q",
				ext.Name(), c.Name(), o)
		}
	}
	return nil
}

// Close tears the agent down, releasing every installed extension. It is the
// single teardown seam: the extension set releases in reverse installation
// order and detaches any hooks, mirroring how it was installed.
func (a *Agent) Close() error {
	if a.exts == nil {
		return nil
	}
	return a.exts.Release()
}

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
		SessionID:  protocol.SessionID(),
		Invocation: protocol.SessionID(),
		RunPath:    a.name,
		Workspace:  a.workspace,
		State:      a.state,
		Channel:    a.channel,
		Facts:      a.facts,
		Sampler:    a.sampler,
		Policy:     a.policy,

		InputResolver: a.inputResolver,
	})
}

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

// ── Agent as Extension ─────────────────────────────────────────────────────

// agentToolDocumentation is the description the model sees for a published
// agent. It states the call contract — one task, one turn.
const agentToolDocumentation = "Run this agent on a task and return its final answer. " +
	"Pass the task as the message; the agent works in the session's context."

var errEmptyAgentMessage = errors.New("gocel: agent tool: empty message")

// Extension returns the agent as a contract.Extension — a native extension
// whose one callable is this agent. It is the top-level export: a host
// installs one Extension and the model gains the agent as a tool.
func (a *Agent) Extension() contract.Extension {
	return contract.NewExtension(a.name, a.Callables(), nil)
}

// Callables returns the agent's callable position: one callable that runs a
// single turn and returns the agent's final answer as text.
func (a *Agent) Callables() []contract.Callable {
	return []contract.Callable{&agentCallable{agent: a}}
}

// agentCallable is the Callable view of an Agent.
type agentCallable struct{ agent *Agent }

var _ contract.Callable = (*agentCallable)(nil)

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
func (c *agentCallable) Meta() protocol.ToolMeta {
	return protocol.ToolMeta{
		Kind:   protocol.ToolKindAgent,
		Source: protocol.HostGo,
	}
}

func (c *agentCallable) Run(ctx context.Context, _ contract.RunContext, argsJSON string) (string, error) {
	message, err := decodeAgentArgs(argsJSON)
	if err != nil {
		return "", err
	}
	res, err := c.agent.RunTurn(ctx, c.agent.NewConversation(), protocol.AgentInput{
		SystemPrompt: c.agent.systemPrompt,
		Messages:     []*protocol.Message{protocol.NewUserMessage(message)},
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

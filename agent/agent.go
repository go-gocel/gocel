package agent

import (
	"context"
	"errors"
	"github.com/go-gocel/gocel/admission"
	"github.com/go-gocel/gocel/bundle"
	"github.com/go-gocel/gocel/channel"
	extcontract "github.com/go-gocel/gocel/extension/contract"
	"github.com/go-gocel/gocel/input"
	react "github.com/go-gocel/gocel/loop/react"
	"github.com/go-gocel/gocel/loop/state"
	"github.com/go-gocel/gocel/tools"
	"github.com/go-gocel/gocel/workspace"

	"github.com/go-gocel/gocel/extension/set"
	"github.com/go-gocel/gocel/loop"
	"github.com/go-gocel/gocel/model"
)

type Agent struct {
	name  string
	model model.ChatModel

	kernel   react.Kernel
	registry tools.Registry
	hooks    extcontract.Registrar
	state    state.StateManager
	channel  channel.Channel

	exts *set.Set

	workspace     workspace.Workspace
	policy        admission.Policy
	systemPrompt  string
	maxSteps      int
	environment   func() map[string]any
	inputResolver input.InputResolver
}

type agentConfig struct {
	name          string
	model         model.ChatModel
	workspace     workspace.Workspace
	extensions    []extcontract.Extension
	policy        admission.Policy
	systemPrompt  string
	maxSteps      int
	environment   func() map[string]any
	inputResolver input.InputResolver
}

func New(opts ...Option) (*Agent, error) {
	cfg := agentConfig{name: "gocel", maxSteps: 0}
	for _, o := range opts {
		o(&cfg)
	}
	if cfg.model == nil {
		return nil, errors.New("gocel: model is required")
	}
	if len(cfg.extensions) == 0 {
		cfg.extensions = []extcontract.Extension{
			extcontract.NewExtension("builtin", bundle.DefaultTools(), nil),
		}
	}

	m := loop.Assemble{}
	// The channel exists before the hook collection: the registrar handed to
	// extensions observes lifecycle frames on it, so it must be built over
	// the session's own channel.
	channel := m.NewChannel()
	a := &Agent{
		name:  cfg.name,
		model: cfg.model,

		kernel:   m.NewKernel(),
		registry: m.NewRegistry(),
		hooks:    m.NewHooks(channel),
		state:    m.NewStateManager(),
		channel:  channel,

		workspace:     cfg.workspace,
		policy:        cfg.policy,
		systemPrompt:  cfg.systemPrompt,
		maxSteps:      cfg.maxSteps,
		environment:   cfg.environment,
		inputResolver: cfg.inputResolver,
	}

	ctx := context.Background()
	exts, err := set.NewSet(a.registry, a.hooks)
	if err != nil {
		return nil, err
	}
	a.exts = exts
	// Install owns admission: it rejects a callable name another installed
	// extension owns (cross-extension takeover) and releases ext on failure,
	// so New hands ownership over with the call and never releases twice.
	//
	// 准入由 Install 负责：它拒绝接管其他已装扩展拥有的 callable 名（跨扩展抢占），
	// 失败时释放 ext，故 New 随调用移交所有权，绝不重复释放。
	for _, ext := range cfg.extensions {
		if err := a.exts.Install(ctx, ext); err != nil {
			return nil, err
		}
	}

	return a, nil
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

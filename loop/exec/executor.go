package exec

import (
	"context"
	extcontract "github.com/go-gocel/gocel/extension/contract"
	"github.com/go-gocel/gocel/loop/hooks"
	"github.com/go-gocel/gocel/loop/ports"
	"github.com/go-gocel/gocel/loop/state"
	"github.com/go-gocel/gocel/model"
	"github.com/go-gocel/gocel/tools"
)

// Executor is the thin per-turn Ports implementation. It borrows the
// model, registry, hook collection and state, and holds this turn's RunContext
// for identity stamping. Construct cost is trivial; one Executor exists per
// turn (including nested turns).
//
// Executor 是 per-turn 薄 Ports 实现。它借用
// model/registry/hook 集合/state。构造成本极低；每个 turn（含嵌套）一个 Executor。
type Executor struct {
	model     model.ChatModel
	tools     tools.Registry
	state     state.StateManager
	hooks     hooks.HookRegistry
	agentName string
}

var _ ports.Ports = (*Executor)(nil)

// New creates a new Executor. The model must be a model.ChatModel.
//
// New 创建 Executor。model 必须是 model.ChatModel。
func NewExecutor(m model.ChatModel, tools tools.Registry, opts ...ExecutorOption) *Executor {
	rt := &Executor{
		model: m,
		tools: tools,
		state: state.NewStateManager(),
		hooks: hooks.NewHooks(nil),
	}
	for _, opt := range opts {
		opt(rt)
	}
	return rt
}

// ExecutorOption configures an Executor during construction.
// ExecutorOption 在构造期间配置 Executor。
type ExecutorOption func(*Executor)

// WithHooks attaches the session's hook collection. It takes the Registrar
// modules see and narrows it here — the one place — so a foreign registrar
// fails loudly instead of silently dropping every registered interceptor.
//
// WithHooks 附加会话的钩子集合。它接收模块看到的 Registrar 并在此收窄——仅此一处
// ——使外来注册器显式失败，而不是无声丢弃全部已注册拦截器。
func WithHooks(r extcontract.Registrar) ExecutorOption {
	h, ok := r.(hooks.HookRegistry)
	if !ok && r != nil {
		panic("exec: WithHooks: registrar must be the collection returned by hooks.NewHooks")
	}
	return func(rt *Executor) {
		if h != nil {
			rt.hooks = h
		}
	}
}

// WithAgentName sets the agent name used to stamp hook correlation.
// WithAgentName 设置用于盖钩子关联的 agent 名。
func WithAgentName(name string) ExecutorOption {
	return func(rt *Executor) { rt.agentName = name }
}

// WithStateManager attaches a shared state.StateManager instead of the default
// in-memory one.
//
// WithStateManager 附加共享 state.StateManager 以替代默认内存实现。
func WithStateManager(sm state.StateManager) ExecutorOption {
	return func(rt *Executor) {
		if sm != nil {
			rt.state = sm
		}
	}
}

// State returns the shared state manager of this contract.
func (rt *Executor) State() state.StateManager {
	if rt == nil {
		return nil
	}
	return rt.state
}

// CountTokens counts the tokens of the given messages using the model.
func (rt *Executor) CountTokens(ctx context.Context, msgs []*model.Message, opts ...model.GenOption) (int, error) {
	if rt == nil || rt.model == nil {
		return 0, ErrNilModel
	}
	return rt.model.CountTokens(ctx, msgs, opts...)
}

// ListTools returns the tools registered in this contract.
func (rt *Executor) ListTools(ctx context.Context) []tools.Callable {
	if rt == nil || rt.tools == nil {
		return nil
	}
	return rt.tools.List(ctx)
}

// ── Registration (extcontract.Registrar) ──────────────────────────────────

func (rt *Executor) OnInterceptor(fn tools.Interceptor) func() {
	return rt.hooks.OnInterceptor(fn)
}

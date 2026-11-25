package executor

import (
	"context"

	contract "github.com/go-gocel/gocel/contract"
	"github.com/go-gocel/gocel/internal/hooks"
	"github.com/go-gocel/gocel/internal/state"
	"github.com/go-gocel/gocel/protocol"
)

// Executor is the thin per-turn Ports implementation. It borrows the
// model, registry, hook collection and state, and holds this turn's RunContext
// for identity stamping. Construct cost is trivial; one Executor exists per
// turn (including nested turns).
//
// Executor 是 per-turn 薄 Ports 实现。它借用
// model/registry/hook 集合/state。构造成本极低；每个 turn（含嵌套）一个 Executor。
type Executor struct {
	model     protocol.ChatModel
	tools     contract.Registry
	state     contract.StateManager
	hooks     hooks.Registry
	agentName string
}

var _ contract.Ports = (*Executor)(nil)

// New creates a new Executor. The model must be a protocol.ChatModel.
//
// New 创建 Executor。model 必须是 protocol.ChatModel。
func New(m protocol.ChatModel, tools contract.Registry, opts ...Option) *Executor {
	rt := &Executor{
		model: m,
		tools: tools,
		state: state.New(),
		hooks: hooks.New(),
	}
	for _, opt := range opts {
		opt(rt)
	}
	return rt
}

// Option configures an Executor during construction.
// Option 在构造期间配置 Executor。
type Option func(*Executor)

// WithHooks attaches the session's hook collection.
// WithHooks 附加会话的钩子集合。
func WithHooks(h hooks.Registry) Option {
	return func(rt *Executor) {
		if h != nil {
			rt.hooks = h
		}
	}
}

// WithAgentName sets the agent name used to stamp hook correlation.
// WithAgentName 设置用于盖钩子关联的 agent 名。
func WithAgentName(name string) Option {
	return func(rt *Executor) { rt.agentName = name }
}

// WithStateManager attaches a shared StateManager instead of the default
// in-memory one.
//
// WithStateManager 附加共享 StateManager 以替代默认内存实现。
func WithStateManager(sm contract.StateManager) Option {
	return func(rt *Executor) {
		if sm != nil {
			rt.state = sm
		}
	}
}

// WithInterceptors adds interceptor-chain entries at construction time, in
// onion order (first added is outermost).
//
// WithInterceptors 在构造期加入拦截器链条目，按洋葱顺序（先加者居最外层）。
func WithInterceptors(fns ...contract.Interceptor) Option {
	return func(rt *Executor) {
		for _, fn := range fns {
			rt.hooks.OnInterceptor(fn)
		}
	}
}

// State returns the shared state manager of this contract.
func (rt *Executor) State() contract.StateManager {
	if rt == nil {
		return nil
	}
	return rt.state
}

// SetAgentName sets the agent name used for hook correlation.
func (rt *Executor) SetAgentName(name string) {
	if rt != nil {
		rt.agentName = name
	}
}

// CountTokens counts the tokens of the given messages using the model.
func (rt *Executor) CountTokens(ctx context.Context, msgs []*protocol.Message, opts ...protocol.GenOption) (int, error) {
	if rt == nil || rt.model == nil {
		return 0, contract.ErrNilModel
	}
	return rt.model.CountTokens(ctx, msgs, opts...)
}

// ListTools returns the tools registered in this contract.
func (rt *Executor) ListTools(ctx context.Context) []contract.Callable {
	if rt == nil || rt.tools == nil {
		return nil
	}
	return rt.tools.List(ctx)
}

// ── Registration (contract.Registrar) ──────────────────────────────────

func (rt *Executor) OnInterceptor(fn contract.Interceptor) func() {
	return rt.hooks.OnInterceptor(fn)
}

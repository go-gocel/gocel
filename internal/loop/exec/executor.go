package exec

import (
	"context"
	"github.com/go-gocel/gocel/extension"
	"github.com/go-gocel/gocel/internal/loop/hooks"
	"github.com/go-gocel/gocel/internal/loop/ports"
	"github.com/go-gocel/gocel/internal/loop/state"
	"github.com/go-gocel/gocel/internal/obs"
	"github.com/go-gocel/gocel/model"
	"log/slog"
	"time"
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
	tools     extension.Registry
	state     state.StateManager
	hooks     hooks.HookRegistry
	agentName string
}

var _ ports.Ports = (*Executor)(nil)

// New creates a new Executor. The model must be a model.ChatModel.
//
// New 创建 Executor。model 必须是 model.ChatModel。
func NewExecutor(m model.ChatModel, tools extension.Registry, opts ...ExecutorOption) *Executor {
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

// WithHooks attaches the session's hook collection. It takes the collection
// by its own type rather than as the Registrar modules see: a registrar that
// cannot supply the ordered interceptor snapshot the Executor reads cannot
// reach the chain at all, which the compiler enforces.
//
// WithHooks 附加会话的钩子集合。它以集合自身的类型而非模块看到的 Registrar 接收：
// 无法提供 Executor 所读有序拦截器快照的 registrar 根本到不了拦截器链，这由编译器
// 保证。
func WithHooks(h hooks.HookRegistry) ExecutorOption {
	return func(rt *Executor) { rt.hooks = h }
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
	return func(rt *Executor) { rt.state = sm }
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
	start := time.Now()
	rt.logRun(nil, ctx, slog.LevelDebug, "token count started",
		slog.Any(obs.KeyModel, modelName(rt.model)),
		slog.Any(obs.KeyMessageCount, len(msgs)))
	n, err := rt.model.CountTokens(ctx, msgs, opts...)
	attrs := []slog.Attr{slog.Any(obs.KeyModel, modelName(rt.model)), slog.Any(obs.KeyTokens, n), elapsed(start)}
	attrs = append(attrs, obs.Err(err)...)
	if err != nil {
		rt.logRun(nil, ctx, slog.LevelWarn, "token count failed", attrs...)
	} else {
		rt.logRun(nil, ctx, slog.LevelDebug, "token count finished", attrs...)
	}
	return n, err
}

// ListTools returns the tools registered in this contract.
func (rt *Executor) ListTools(ctx context.Context) []extension.Callable {
	if rt == nil || rt.tools == nil {
		return nil
	}
	list := rt.tools.List(ctx)
	rt.logRun(nil, ctx, slog.LevelDebug, "tools listed", slog.Any(obs.KeyCount, len(list)))
	return list
}

// ── Registration (extcontract.Registrar) ──────────────────────────────────

func (rt *Executor) OnInterceptor(fn extension.Interceptor) func() {
	return rt.hooks.OnInterceptor(fn)
}

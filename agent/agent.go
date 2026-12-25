package agent

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-gocel/gocel/admission"
	"github.com/go-gocel/gocel/channel"
	"github.com/go-gocel/gocel/conversation"
	"github.com/go-gocel/gocel/extension"
	"github.com/go-gocel/gocel/hitl"
	"github.com/go-gocel/gocel/internal/extension/set"
	"github.com/go-gocel/gocel/internal/loop/hooks"
	react "github.com/go-gocel/gocel/internal/loop/react"
	"github.com/go-gocel/gocel/internal/loop/registry"
	"github.com/go-gocel/gocel/internal/loop/state"
	"github.com/go-gocel/gocel/internal/obs"
	"github.com/go-gocel/gocel/model"
	"github.com/go-gocel/gocel/workspace"
	"log/slog"
)

// Agent is one running agent: a kernel, its extension set and the session
// pieces, plus the configuration those were built from. The configuration is
// a runtime fact, not a construction argument: New applies the initial batch
// and Apply changes the reapplicable parts later (see Apply).
//
// Agent 是一个运行中的 agent：内核、扩展集与会话部件，以及它们据以构建的配置。
// 配置是运行时事实而非构造参数：New 应用首批，Apply 此后变更可重应用的部分
// （见 Apply）。
type Agent struct {
	mu sync.RWMutex // guards cfg and the reapplicable fields below

	name  string
	model model.ChatModel

	kernel   react.Kernel
	registry extension.Registry
	hooks    *hooks.Hooks
	state    state.StateManager
	channel  channel.Channel

	exts *set.Set

	// loggerRef mirrors cfg.logger for background collaborators that outlive
	// a single turn (host catalog reload) and need the current logger without
	// taking the agent lock.
	//
	// loggerRef 镜像 cfg.logger，供跨越单轮存在的后台协作者（宿主目录重载）在
	// 不获取 agent 锁的情况下读取当前 logger。
	loggerRef atomic.Pointer[slog.Logger]

	// cfg is the current configuration. name/model are mirrored in the
	// struct above because they are construction facts; the remaining cfg
	// fields are runtime state that Apply reconciles into effect.
	// cfg 是当前配置。name/model 在上方结构体中镜像，因为它们是构造事实；cfg 的
	// 其余字段是运行时状态，经 Apply 对账后生效。
	cfg agentConfig
}

// agentConfig is what Options write. Its fields split by whether they may
// change on a running agent:
//
//   - construction facts (name, model, workspace): they bind the session —
//     the window budget derives from the model, the sandbox from the
//     workspace, the event stream from the name — so changing them would
//     invalidate a live conversation. Apply refuses.
//   - runtime state (extensions, policy, systemPrompt, maxSteps,
//     inputResolver, logger): each takes effect on the next turn.
//
// agentConfig 是 Option 写入的对象。字段按能否在运行中的 agent 上变更划分：
//
//   - 构造事实（name、model、workspace）：它们绑定会话——窗口预算由 model 推导，
//     沙箱由 workspace 决定，事件流以 name 标识——变更会使活会话失效。Apply 拒绝。
//   - 运行时状态（extensions、policy、systemPrompt、maxSteps、
//     inputResolver）：下一轮生效。
type agentConfig struct {
	name      string
	model     model.ChatModel
	workspace workspace.Workspace

	extensions    []extension.Extension
	policy        admission.Policy
	systemPrompt  string
	maxSteps      int
	inputResolver hitl.InputResolver
	conversation  func(model.ChatModel) conversation.Conversation
	logger        *slog.Logger
}

func New(opts ...Option) (*Agent, error) {
	cfg := agentConfig{name: "gocel", maxSteps: 0, logger: obs.Or(nil)}
	for _, o := range opts {
		o(&cfg)
	}
	if cfg.model == nil {
		return nil, errors.New("gocel: model is required")
	}
	if cfg.logger == nil {
		return nil, errors.New("gocel: logger must not be nil")
	}

	ch := channel.New()
	a := &Agent{
		name:  cfg.name,
		model: cfg.model,

		kernel:   react.NewReact(),
		registry: registry.NewRegistry(nil),
		hooks:    hooks.NewHooks(ch),
		state:    state.NewStateManager(),
		channel:  ch,
	}
	a.loggerRef.Store(cfg.logger)
	exts, err := set.NewSet(a.registry, a.hooks, func() *slog.Logger { return a.loggerRef.Load() })
	if err != nil {
		return nil, err
	}
	a.exts = exts

	// Construction is the first reconciliation: an empty runtime meets the
	// initial configuration. Extensions are installed here; the construction
	// facts are simply recorded (there is nothing to refuse against).
	//
	// 构造即首次对账：空运行时遇见初始配置。扩展在此安装；构造事实只记录
	// （没有可拒绝的对照）。
	a.cfg = agentConfig{name: cfg.name, model: cfg.model, workspace: cfg.workspace, logger: cfg.logger}
	if err := a.reconcile(cfg); err != nil {
		_ = a.Close()
		return nil, err
	}
	modelName := ""
	if named, ok := cfg.model.(model.NamedModel); ok {
		modelName = named.Name()
	}
	obs.Log(cfg.logger, context.Background(), slog.LevelInfo, "agent initialized",
		slog.Any(obs.KeyAgent, cfg.name),
		slog.Any(obs.KeyModel, modelName),
		slog.Any("max_steps", cfg.maxSteps),
		slog.Any("has_workspace", cfg.workspace != nil),
		slog.Any("policy", policyName(cfg.policy)),
		slog.Any("extensions", len(a.exts.List())))
	return a, nil
}

func policyName(p admission.Policy) string {
	if p == nil {
		return "<default allow>"
	}
	return fmt.Sprintf("%T", p)
}

// Apply applies options to the running agent. Options whose fields are
// runtime state (WithExtension, WithPolicy, WithSystemPrompt, WithMaxSteps,
// WithInputResolver, WithLogger) take effect on the next turn; options
// that change a construction fact (WithModel, WithName, WithWorkspace) are
// refused, because they would invalidate the live session. The check is per
// field, not per option: Apply never names options, it reconciles the new
// configuration against the current one.
//
// Installing an extension at run time is allowed but not recommended: it
// changes the tool set, which invalidates the provider's prefix cache from
// the next turn on. Prefer sedimenting a capability as a file (a skill, a
// script) the agent reads and runs with its existing tools, and let the next
// New install it.
//
// Apply 把选项应用到运行中的 agent。字段属运行时状态的选项（WithExtension、
// WithPolicy、WithSystemPrompt、WithMaxSteps、WithInputResolver、WithLogger）
// 下一轮生效；改变构造事实的选项（WithModel、WithName、WithWorkspace）被拒绝，
// 因为它们会使活会话失效。检查按字段而非按选项：Apply 不点名任何选项，只把
// 新配置与当前配置对账。
//
// 运行时安装扩展允许但不建议：它改变工具集，使提供方前缀缓存自下一轮起失效。
// 建议把能力沉淀为文件（技能、脚本），agent 用既有工具读取并执行，下次 New 时安装。
func (a *Agent) Apply(opts ...Option) error {
	// The whole reconcile happens under the write lock: two concurrent
	// Apply calls would otherwise each reconcile against the same stale
	// snapshot and the later commit would drop the earlier one's installs.
	// Options write into a copy of the current configuration, never into
	// the live one, so a refused change leaves the agent untouched. (The
	// copy shares the extensions backing array; appends only ever move
	// next's len, never the live slice's, so a refusal cannot leak an
	// extension into the live config.)
	a.mu.Lock()
	defer a.mu.Unlock()
	next := a.cfg
	for _, o := range opts {
		o(&next)
	}
	if next.model != a.model {
		return errors.New("gocel: Agent.Apply: the model is a construction fact and cannot change on a running agent")
	}
	if next.name != a.name {
		return errors.New("gocel: Agent.Apply: the name is a construction fact and cannot change on a running agent")
	}
	if next.workspace != a.cfg.workspace {
		return errors.New("gocel: Agent.Apply: the workspace is a construction fact and cannot change on a running agent")
	}
	if next.logger == nil {
		return errors.New("gocel: Agent.Apply: logger must not be nil")
	}
	start := time.Now()
	if err := a.reconcile(next); err != nil {
		obs.Log(a.cfg.logger, context.Background(), slog.LevelWarn, "agent apply failed",
			slog.Any(obs.KeyError, err.Error()), obs.Duration(start))
		return err
	}
	obs.Log(a.cfg.logger, context.Background(), slog.LevelInfo, "agent options applied",
		slog.Any(obs.KeyAgent, a.name),
		slog.Any("requested_extensions", len(next.extensions)),
		obs.Duration(start))
	return nil
}

// reconcile brings the runtime state fields of next into effect. The set
// is the authority on which extensions are installed; next.extensions is
// only what this batch asks for, so an extension the set already holds under
// the same name is left alone (re-applying the same WithExtension is a
// no-op) and anything else is installed through the one install path. The
// scalar fields are replaced wholesale once every install succeeded. Caller
// holds the write lock.
//
// reconcile 使 next 的运行时状态字段生效。集合是「哪些扩展已安装」的权威，
// next.extensions 只是本批的请求：集合中已有同名扩展则保持不动（重复应用同一
// WithExtension 是 no-op），其余经唯一安装路径安装。全部安装成功后标量字段整体
// 替换。调用方持有写锁。
func (a *Agent) reconcile(next agentConfig) error {
	installed := make(map[string]bool, len(a.cfg.extensions))
	for _, e := range a.cfg.extensions {
		if e != nil {
			installed[e.Name()] = true
		}
	}
	// Install owns admission: it rejects a callable name another installed
	// extension owns (cross-extension takeover) and releases ext on failure,
	// so reconcile hands ownership over with the call and never releases twice.
	//
	// 准入由 Install 负责：它拒绝接管其他已装扩展拥有的 callable 名（跨扩展抢占），
	// 失败时释放 ext，故 reconcile 随调用移交所有权，绝不重复释放。
	ctx := obs.ContextWithLogger(context.Background(), next.logger)
	for _, ext := range next.extensions {
		if ext != nil && installed[ext.Name()] {
			obs.Log(next.logger, ctx, slog.LevelDebug, "extension already installed",
				slog.Any("extension", ext.Name()))
			continue
		}
		if err := a.exts.Install(ctx, ext); err != nil {
			obs.Log(next.logger, ctx, slog.LevelError, "extension install failed",
				append([]slog.Attr{slog.Any("extension", extensionName(ext))}, obs.Err(err)...)...)
			return err
		}
	}
	a.cfg = next
	a.loggerRef.Store(next.logger)
	return nil
}

// Close tears the agent down, releasing every installed extension. It is the
// single teardown seam: the extension set releases in reverse installation
// order and detaches any hooks, mirroring how it was installed.
func (a *Agent) Close() error {
	if a.exts == nil {
		return nil
	}
	start := time.Now()
	a.mu.RLock()
	lg := a.cfg.logger
	a.mu.RUnlock()
	err := a.exts.Release()
	attrs := []slog.Attr{slog.Any(obs.KeyAgent, a.name), obs.Duration(start)}
	attrs = append(attrs, obs.Err(err)...)
	if err != nil {
		obs.Log(lg, context.Background(), slog.LevelWarn, "agent closed with errors", attrs...)
	} else {
		obs.Log(lg, context.Background(), slog.LevelInfo, "agent closed", attrs...)
	}
	return err
}

func extensionName(e extension.Extension) string {
	if e == nil {
		return ""
	}
	return e.Name()
}

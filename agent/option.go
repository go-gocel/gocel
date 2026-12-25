package agent

import (
	"context"

	"github.com/go-gocel/gocel/admission"
	"github.com/go-gocel/gocel/conversation"
	"github.com/go-gocel/gocel/extension"
	"github.com/go-gocel/gocel/hitl"
	"github.com/go-gocel/gocel/model"
	"github.com/go-gocel/gocel/workspace"
	"log/slog"
)

type Option func(*agentConfig)

// WithName sets the agent's identity. Default: "gocel".
func WithName(name string) Option {
	return func(c *agentConfig) { c.name = name }
}

// WithModel sets the chat model. Required.
func WithModel(m model.ChatModel) Option {
	return func(c *agentConfig) { c.model = m }
}

// WithExtension installs extensions — named bundles of callables (tools the
// model can call) plus optional lifecycle hooks. The framework installs
// nothing on its own: what runs is exactly what the caller imports and names
// here.
//
// It is the single extension seam, used at two moments. At construction New
// installs every extension given. At run time Agent.Apply(WithExtension(...))
// installs more — allowed, but not recommended: an install changes the tool
// set, which invalidates the provider's prefix cache from the next turn on.
// A capability the agent works out mid-session is better sedimented as a
// file (a skill, a script) it reads and runs with its existing tools, and
// installed by the next New.
//
// WithExtension 安装扩展——命名的可调用（模型可调用的工具）与可选生命周期钩子。
// 框架不自行安装任何东西：运行的就是调用方在此 import 并命名的东西。
//
// 它是唯一的扩展缝，用于两个时刻。构造时 New 安装给出的全部扩展。运行时
// Agent.Apply(WithExtension(...)) 可再装——允许但不建议：安装改变工具集，使
// 提供方前缀缓存自下一轮起失效。会话中琢磨出的能力更适合沉淀为文件（技能、
// 脚本），由 agent 用既有工具读取执行，下次 New 时安装。
func WithExtension(exts ...extension.Extension) Option {
	return func(c *agentConfig) { c.extensions = append(c.extensions, exts...) }
}

// WithLogger installs the diagnostic slog logger and the minimum level the
// core emits. The core never writes to a file or standard output on its own:
// without WithLogger nothing is emitted (a discard logger). The sink owns
// destination and format; the level parameter drops records below level
// before they reach the sink.
//
// Logger is runtime state: Apply may replace both logger and level, and the
// next turn sees them. A nil logger is rejected at New/Apply.
//
// WithLogger 安装诊断 slog logger 与核心发出的最低级别。核心自身不向文件或标准
// 输出写日志：未提供时零输出（丢弃 logger）。落点拥有目的地与格式；level 参数在
// 记录到达落点前丢弃低于 level 的记录。
//
// logger 是运行时状态：Apply 可替换 logger 与级别，下一轮生效。nil logger 在
// New/Apply 被拒绝。
func WithLogger(l *slog.Logger, level slog.Level) Option {
	return func(c *agentConfig) {
		c.logger = withMinLevel(l, level)
	}
}

// minLevelHandler drops records below min before delegating to next.
type minLevelHandler struct {
	next slog.Handler
	min  slog.Level
}

func (h minLevelHandler) Enabled(ctx context.Context, l slog.Level) bool {
	return l >= h.min && h.next.Enabled(ctx, l)
}

func (h minLevelHandler) Handle(ctx context.Context, r slog.Record) error {
	return h.next.Handle(ctx, r)
}

func (h minLevelHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return minLevelHandler{next: h.next.WithAttrs(attrs), min: h.min}
}

func (h minLevelHandler) WithGroup(name string) slog.Handler {
	return minLevelHandler{next: h.next.WithGroup(name), min: h.min}
}

func withMinLevel(l *slog.Logger, min slog.Level) *slog.Logger {
	if l == nil {
		return nil
	}
	return slog.New(minLevelHandler{next: l.Handler(), min: min})
}

// WithWorkspace sets the filesystem sandbox.
func WithWorkspace(w workspace.Workspace) Option {
	return func(c *agentConfig) { c.workspace = w }
}

// WithPolicy sets the effect-permission policy.
func WithPolicy(p admission.Policy) Option {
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

// WithInputResolver supplies the human-in-the-loop strategy.
func WithInputResolver(r hitl.InputResolver) Option {
	return func(c *agentConfig) { c.inputResolver = r }
}

// WithConversation sets the conversation policy the agent hands out from
// NewConversation. The agent passes its own model to the factory, because
// the policy takes what it needs from the model — the budget from its
// ContextWindow, the summarizer from the model itself — and the caller
// should never have to reach into the agent for it. A policy that needs
// nothing from the model ignores the argument.
//
// WithConversation 设置 agent 从 NewConversation 给出的会话策略。agent 把自己的模型
// 交给工厂，因为策略从模型取它需要的东西——预算取自 ContextWindow，摘要器取自模型
// 自身——调用方永远不必伸手进 agent 去拿它。不需要模型任何东西的策略忽略该参数。
func WithConversation(new func(model.ChatModel) conversation.Conversation) Option {
	return func(c *agentConfig) { c.conversation = new }
}

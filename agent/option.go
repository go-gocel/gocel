package agent

import (
	"github.com/go-gocel/gocel/admission"
	"github.com/go-gocel/gocel/conversation"
	"github.com/go-gocel/gocel/extension"
	"github.com/go-gocel/gocel/hitl"
	"github.com/go-gocel/gocel/model"
	"github.com/go-gocel/gocel/workspace"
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

// WithEnvironment supplies what the host knows about the run's surroundings
// that the framework cannot derive: a working directory outside the
// workspace, a deployment name, anything the model should reason from. It is
// rendered into the model context on every call. What the framework knows on
// its own — the policy in force, the tokens spent — is rendered by the engine
// and must not be repeated here.
//
// WithEnvironment 提供宿主所知而框架无法推导的运行环境：工作区之外的工作目录、
// 部署名、任何模型应据以推理的东西。它在每次调用时渲染进模型上下文。框架自身
// 知道的——生效的策略、已花的 token——由引擎渲染，不得在此重复。
func WithEnvironment(f func() map[string]any) Option {
	return func(c *agentConfig) { c.environment = f }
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

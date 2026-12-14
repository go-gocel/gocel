package agent

import (
	"github.com/go-gocel/gocel/admission"
	extcontract "github.com/go-gocel/gocel/extension/contract"
	"github.com/go-gocel/gocel/loop/runctx"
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
func WithExtension(exts ...extcontract.Extension) Option {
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
func WithInputResolver(r runctx.InputResolver) Option {
	return func(c *agentConfig) { c.inputResolver = r }
}

// Package gocel is the facade index of the project: every name a user needs,
// re-exported from the module that owns it.
//
// # 它是什么
//
// 门面索引：用户需要的每个名字，从拥有它的模块重新导出。这里没有实现。
//
// # 在项目中的位置
//
// 模块路径根（import "github.com/go-gocel/gocel"）。Go 要求库的公开入口位于模块
// 根上，故根包只做两件事：别名，以及把装配委托给 agent 模块。
//
// 真实归属：
//
//	agent    Agent、Option、With*、RunTurn、访问器、agent 作为工具的适配
//	bundle   随附件：默认工具箱、随附宿主
//	extension  扩展作者 DSL（Ext/Define/Use/Hook）
//	其余功能模块（model/channel/tools/admission/input/session/window/workspace/
//	loop）由使用者按需直接 import，不在此转手。
//
// # 开放的 API
//
//	Agent / Option / New / With*        ← 装配（归属 agent）
//	DefaultTools / BundledHosts         ← 随附件（归属 bundle）
//	Ext / Define / Use / Hook / Desc    ← 写扩展（归属 extension）
//
// # 怎么用
//
//	a, err := gocel.New(gocel.WithModel(m), gocel.WithPolicy(p))
//	res, err := a.RunTurn(ctx, a.NewConversation(), input)
//
// 订阅事件用 a.Channel()。除本文件导出的名字外，不要经根包拿内核类型——它们不在
// 公开面上。
package gocel

import (
	"github.com/go-gocel/gocel/agent"
	"github.com/go-gocel/gocel/bundle"
	"github.com/go-gocel/gocel/extension/dsl"
	"github.com/go-gocel/gocel/turn"
)

// ── 装配（归属 agent） ──────────────────────────────────────────────────

// Agent is a fully assembled, runnable agent.
// Agent 是装配完成、可运行的 agent。
type Agent = agent.Agent

// Option configures an Agent at assembly time.
// Option 在装配时配置 Agent。
type Option = agent.Option

// New assembles an Agent. Only WithModel is required.
// New 装配一个 Agent。只有 WithModel 是必需的。
func New(opts ...Option) (*Agent, error) { return agent.New(opts...) }

var (
	// WithName sets the agent's identity.
	WithName = agent.WithName
	// WithModel sets the chat model.
	WithModel = agent.WithModel
	// With installs extensions.
	With = agent.With
	// WithWorkspace sets the filesystem sandbox.
	WithWorkspace = agent.WithWorkspace
	// WithPolicy sets the effect-permission policy.
	WithPolicy = agent.WithPolicy
	// WithSystemPrompt sets the charter prepended to every model context.
	WithSystemPrompt = agent.WithSystemPrompt
	// WithMaxSteps caps steps per turn.
	WithMaxSteps = agent.WithMaxSteps
	// WithEnvironment supplies what the host knows about the surroundings.
	WithEnvironment = agent.WithEnvironment
	// WithInputResolver supplies the human-in-the-loop strategy.
	WithInputResolver = agent.WithInputResolver
)

// ── 随附件（归属 bundle） ─────────────────────────────────────────────

// DefaultTools returns the default general-purpose toolbox.
// DefaultTools 返回默认通用工具箱。
var DefaultTools = bundle.DefaultTools

// BundledHosts returns a host registry holding every shipped host.
// BundledHosts 返回持有全部随附宿主的宿主注册表。
var BundledHosts = bundle.BundledHosts

// DefaultShellTimeout bounds a shell command without its own timeout.
// DefaultShellTimeout 为未声明超时的 shell 命令设定上限。
const DefaultShellTimeout = bundle.DefaultShellTimeout

// ── 写扩展（归属 extension） ──────────────────────────────────────────

type (
	// ExtOption configures an extension being assembled.
	ExtOption = dsl.ExtOption
	// DefineOption configures one tool definition.
	DefineOption = dsl.DefineOption
	// HookFunc is the intercept hook shape.
	HookFunc = dsl.HookFunc
	// CallView is the read-only view a hook sees.
	CallView = dsl.CallView
)

var (
	// Ext assembles an extension from options.
	Ext = dsl.Ext
	// Define declares one tool from a Go function.
	Define = dsl.Define
	// Use adds an existing callable to the extension.
	Use = dsl.Use
	// Hook installs an intercept hook.
	Hook = dsl.Hook
)

// Desc sets the model-facing description of a defined tool.
// Desc 设置被定义工具的模型可见描述。
func Desc(desc string) DefineOption { return dsl.Desc(desc) }

// agent 满足 turn.Run 所需的驱动形状；断言放在这里，因为只有门面同时看见二者。
var _ turn.Driver = (*Agent)(nil)

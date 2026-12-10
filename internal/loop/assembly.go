package loop

import (
	"github.com/go-gocel/gocel/internal/loop/conversation"
	"github.com/go-gocel/gocel/internal/loop/exec"
	"github.com/go-gocel/gocel/internal/loop/hooks"
	"github.com/go-gocel/gocel/internal/loop/react"
	"github.com/go-gocel/gocel/internal/loop/registry"
	"github.com/go-gocel/gocel/internal/loop/runctx"
	"github.com/go-gocel/gocel/internal/loop/state"
	contract "github.com/go-gocel/gocel/contract"
	"github.com/go-gocel/gocel/channel"
)

// Assemble materializes the session mechanisms and the per-run objects over
// them. It is the upward-facing seam the public assembly layer calls; keeping
// it here means the concrete types never leave internal/, while a
// consumer outside the module can still wire a live session through assembly.
//
// Each method mirrors the public contract.Wiring port it backs.
//
// Assemble 在其上物化会话机制与 per-run 对象。它是公开 assembly 层调用的上行缝隙；
// 置于此处使具体类型不离开 internal/，而模块外的消费者仍可经 assembly
// 接线一个活会话。
//
// 各方法与它所支撑的公开 contract.Wiring 端口一一对应。
type Assemble struct{}

var _ contract.Wiring = Assemble{}

// NewChannel builds an in-memory channel.
// NewChannel 构建内存通道。
func (Assemble) NewChannel() channel.Channel { return channel.New() }

// NewRegistry builds an in-memory registry.
// NewRegistry 构建内存注册表。
func (Assemble) NewRegistry() contract.Registry { return registry.NewRegistry(nil) }

// NewStateManager builds an in-memory state manager.
// NewStateManager 构建内存状态管理器。
func (Assemble) NewStateManager() contract.StateManager { return state.NewStateManager() }

// NewHooks builds the in-memory interceptor collection over the session
// channel ch. The returned registrar also implements contract.FrameSource over
// ch, so a module registered on it observes the session's lifecycle frames.
// ch may be nil: the registrar is then isolated and modules receive no frames.
//
// NewHooks 构建基于会话通道 ch 的内存拦截器集合。返回的注册器同时在 ch 之上实现
// contract.FrameSource，使在其上注册的模块能观测会话的生命周期帧。ch 可为 nil：
// 注册器此时是隔离的，模块收不到帧。
func (Assemble) NewHooks(ch channel.Channel) contract.Registrar { return hooks.NewHooks(ch) }

// NewPorts builds the per-run Ports. Hooks must be the collection this
// assembler's NewHooks produced; a foreign Registrar cannot supply the ordered
// snapshot the Executor needs, and silently falling back to an empty chain
// would drop a registered interceptor without a diagnostic. That is an
// internal invariant violation, so it fails loudly.
//
// NewPorts 构建 per-run Ports。Hooks 必须是本组装器的 NewHooks 产出的集合；外来
// Registrar 无法提供 Executor 所需的有序快照，静默回退到空链会无声丢弃已注册
// 拦截器。此属内部不变量违例，故显式失败。
func (a Assemble) NewPorts(spec contract.PortsSpec) contract.Ports {
	h, ok := spec.Hooks.(hooks.HookRegistry)
	if !ok {
		panic("runtime: Assemble.NewPorts: Hooks must be the collection returned by hooks.New()")
	}
	return exec.NewExecutor(spec.Model, spec.Registry,
		exec.WithHooks(h),
		exec.WithAgentName(spec.AgentName),
		exec.WithStateManager(spec.State),
	)
}

// NewConversation builds the in-memory conversation the agent loop drives.
// NewConversation 构建 Agent 循环驱动的内存会话历史。
func (Assemble) NewConversation() contract.Conversation { return conversation.NewConversation() }

// NewKernel builds the built-in ReAct loop. It takes no options: the loop's
// step budget is the per-run kernel input's, so the assembler has nothing to
// configure here.
//
// NewKernel 构建内置 ReAct 循环。它不接收选项：循环的步数预算来自 per-run 的
// 内核输入，故组装方在此无可配置项。
func (Assemble) NewKernel() contract.Kernel { return react.NewReact() }

// NewRunContext builds the per-run explicit environment, attaching the
// sampler, policy and input-resolver capabilities when wired.
//
// NewRunContext 构建 per-run 显式环境，在提供时附加 sampler、policy 与
// input-resolver 能力。
func (Assemble) NewRunContext(spec contract.RunContextSpec) contract.RunContext {
	var opts []runctx.RunContextOption
	if spec.Sampler != nil {
		opts = append(opts, runctx.WithSampler(spec.Sampler))
	}
	if spec.Policy != nil {
		opts = append(opts, runctx.WithPolicy(spec.Policy))
	}
	if spec.InputResolver != nil {
		opts = append(opts, runctx.WithInputResolver(spec.InputResolver))
	}
	return runctx.NewRunContext(
		spec.SessionID, spec.Invocation, spec.RunPath,
		spec.Workspace, spec.State, spec.Channel, spec.Environment, opts...,
	)
}

package loop

import (
	"github.com/go-gocel/gocel/channel"
	extcontract "github.com/go-gocel/gocel/extension/contract"
	"github.com/go-gocel/gocel/loop/conversation"
	"github.com/go-gocel/gocel/loop/exec"
	"github.com/go-gocel/gocel/loop/hooks"
	"github.com/go-gocel/gocel/loop/ports"
	"github.com/go-gocel/gocel/loop/react"
	"github.com/go-gocel/gocel/loop/registry"
	"github.com/go-gocel/gocel/loop/runctx"
	"github.com/go-gocel/gocel/loop/state"
	"github.com/go-gocel/gocel/model"
	"github.com/go-gocel/gocel/tools"
)

// Assemble materializes the session mechanisms and the per-run objects over
// them. It is the upward-facing seam the public assembly layer calls; keeping
// it here means the concrete types never leave internal/, while a
// consumer outside the module can still wire a live session through assembly.
//
// Each method builds one session mechanism the agent assembles.
//
// Assemble 在其上物化会话机制与 per-run 对象。它是公开 assembly 层调用的上行缝隙；
// 置于此处使具体类型不离开 internal/，而模块外的消费者仍可经 assembly
// 接线一个活会话。
//
// 各方法与装配所需的会话机制一一对应。
type Assemble struct{}

// NewChannel builds an in-memory channel.
// NewChannel 构建内存通道。
func (Assemble) NewChannel() channel.Channel { return channel.New() }

// NewRegistry builds an in-memory registry.
// NewRegistry 构建内存注册表。
func (Assemble) NewRegistry() tools.Registry { return registry.NewRegistry(nil) }

// NewStateManager builds an in-memory state manager.
// NewStateManager 构建内存状态管理器。
func (Assemble) NewStateManager() state.StateManager { return state.NewStateManager() }

// NewHooks builds the in-memory interceptor collection over the session
// channel ch. The returned registrar also implements extcontract.FrameSource over
// ch, so a module registered on it observes the session's lifecycle frames.
// ch may be nil: the registrar is then isolated and modules receive no frames.
//
// NewHooks 构建基于会话通道 ch 的内存拦截器集合。返回的注册器同时在 ch 之上实现
// extcontract.FrameSource，使在其上注册的模块能观测会话的生命周期帧。ch 可为 nil：
// 注册器此时是隔离的，模块收不到帧。
func (Assemble) NewHooks(ch channel.Channel) extcontract.Registrar { return hooks.NewHooks(ch) }

// NewPorts builds the per-run Ports. Hooks must be the collection this
// assembler's NewHooks produced; a foreign Registrar cannot supply the ordered
// snapshot the Executor needs, and silently falling back to an empty chain
// would drop a registered interceptor without a diagnostic. That is an
// internal invariant violation, so it fails loudly.
//
// NewPorts 构建 per-run Ports。Hooks 必须是本组装器的 NewHooks 产出的集合；外来
// Registrar 无法提供 Executor 所需的有序快照，静默回退到空链会无声丢弃已注册
// 拦截器。此属内部不变量违例，故显式失败。
func (a Assemble) NewPorts(spec PortsSpec) ports.Ports {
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
func (Assemble) NewConversation() conversation.Conversation { return conversation.NewConversation() }

// NewKernel builds the built-in ReAct loop. It takes no options: the loop's
// step budget is the per-run kernel input's, so the assembler has nothing to
// configure here.
//
// NewKernel 构建内置 ReAct 循环。它不接收选项：循环的步数预算来自 per-run 的
// 内核输入，故组装方在此无可配置项。
func (Assemble) NewKernel() react.Kernel { return react.NewReact() }

// NewRunContext builds the per-run explicit environment, attaching the
// sampler, policy and input-resolver capabilities when wired.
//
// NewRunContext 构建 per-run 显式环境，在提供时附加 sampler、policy 与
// input-resolver 能力。
func (Assemble) NewRunContext(spec RunContextSpec) runctx.RunContext {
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

// NewSampler builds the Sampler a run hands to its in-run collaborators (an
// external host answering a sampling request): the agent's one model, called
// through the same interceptor chain as every other model call. The registrar
// must be the collection this assembler's NewHooks produced; a foreign one
// cannot supply the ordered snapshot the executor reads, so this fails loudly
// rather than silently skipping interceptors.
//
// NewSampler 构建运行交给运行内协作者（应答 sampling 请求的外部宿主）的 Sampler：
// agent 唯一的模型，经与其他模型调用相同的拦截器链调用。注册器必须是本组装器的
// NewHooks 产出的集合；外来注册器无法提供执行器读取的有序快照，故此处显式失败，
// 而不静默跳过拦截器。
func (Assemble) NewSampler(m model.ChatModel, r extcontract.Registrar) tools.Sampler {
	h, ok := r.(hooks.HookRegistry)
	if !ok {
		panic("loop: Assemble.NewSampler: registrar must be the collection returned by NewHooks")
	}
	return exec.NewSampler(m, h)
}

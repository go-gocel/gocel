package runctx

import (
	"context"
	"github.com/go-gocel/gocel/internal/admission"
	"github.com/go-gocel/gocel/internal/channel"
	"github.com/go-gocel/gocel/internal/event"
	"github.com/go-gocel/gocel/internal/loop/state"
	"github.com/go-gocel/gocel/internal/tools"
	"github.com/go-gocel/gocel/internal/workspace"
)

// Phase is the lifecycle state of a run. A run is normally running; it enters
// awaiting-input when it needs a human-in-the-loop reply, and is done/failed/
// canceled once the kernel has ended. It is the explicit home of the HITL
// state — a run does not merely block, it is *in* awaiting-input.
//
// Phase 是运行的生命周期状态。运行通常为 running；需要人工介入应答时进入
// awaiting-input；内核结束后为 done/failed/canceled。它是 HITL 状态的显式归属——
// 运行不只是阻塞，而是*处于* awaiting-input。
type Phase string

const (
	// PhaseRunning is the normal progressing state.
	// PhaseRunning 是正常推进状态。
	PhaseRunning Phase = "running"
	// PhaseAwaitingInput means the run is suspended pending an external input.
	// PhaseAwaitingInput 表示运行暂停、等待外部输入。
	PhaseAwaitingInput Phase = "awaiting-input"
	// PhaseDone means the run finished normally.
	// PhaseDone 表示运行正常结束。
	PhaseDone Phase = "done"
	// PhaseFailed means the run ended with a run-level error.
	// PhaseFailed 表示运行以运行级错误结束。
	PhaseFailed Phase = "failed"
	// PhaseCanceled means the run was canceled or timed out.
	// PhaseCanceled 表示运行被取消或超时。
	PhaseCanceled Phase = "canceled"
)

// RunContext is the explicit execution environment of one turn, and the single
// entry point through which tools and modules read their environment.
// context.Context is thereby reduced to cancellation/timeout/tracing.
//
// RunContext 是单次 turn 的显式执行环境，是工具与模块读取环境的唯一入口。
// 由此 context.Context 只负责取消/超时/追踪。
type RunContext interface {
	// Invocation returns this turn's unique invocation identifier.
	// Invocation 返回本 turn 的唯一调用标识。
	Invocation() string

	// SessionID returns the owning session's identifier.
	// SessionID 返回所属会话的标识。
	SessionID() string

	// RunPath returns this turn's path. The framework does not nest runs, so
	// a run path equals its agent name; a host that composes its own
	// paths still has them carried here verbatim.
	// RunPath 返回本 turn 的路径。框架不嵌套运行，故会话的 run path 等于其 agent
	// 名；自行组合 path 的宿主，其值仍原样携带于此。
	RunPath() string

	// Workspace returns the workspace snapshot captured at turn start.
	// Workspace 返回 turn 开始时捕获的工作区快照。
	Workspace() workspace.Workspace

	// State returns the session's shared state manager.
	// State 返回会话的共享状态管理器。
	State() state.StateManager

	// Channel returns the session's message channel.
	// Channel 返回会话的消息通道。
	Channel() channel.Channel

	// Environment returns what the host knows about the run's surroundings
	// that the framework cannot derive — a working directory outside the
	// workspace, a deployment name, anything the model should reason from.
	// The framework's own state (what is permitted, how many tokens are
	// left) is rendered by the engine and does not belong here. Each call
	// reads the current value.
	//
	// Environment 返回宿主所知而框架无法推导的运行环境——工作区之外的工作目录、
	// 部署名、任何模型应据以推理的东西。框架自身状态（允许什么、还剩多少 token）
	// 由引擎渲染，不属于此处。每次调用读取当前值。
	Environment() map[string]any

	// Policy returns the permission source this run is governed by. It is
	// always non-nil: the assembly boundary supplies a concrete policy (the
	// permissive AllowAll when a session declares none).
	//
	// Policy 返回治理本运行的权限来源。它始终非 nil：组装边界会提供具体策略
	// （会话未声明时为宽松的 AllowAll）。
	Policy() admission.Policy

	// Sampler exposes the run's model-call capability to in-run collaborators
	// (an external host answering an MCP sampling request). It rides the
	// RunContext — the single explicit per-run carrier — so no capability is
	// smuggled through context.Context. nil when the run has no model wired.
	//
	// Sampler 向运行内协作者（应答 MCP sampling 请求的外部宿主）暴露本运行的
	// 模型调用能力。它随 RunContext（唯一显式的 per-run 载体）传递，故不经
	// context.Context 走私任何能力。运行未接模型时为 nil。
	Sampler() tools.Sampler

	// Emit publishes one frame on this run's channel, stamping the identity
	// fields a producer cannot know (invocation, run path, executing call id)
	// before handing it to Channel.Publish. It is the single event exit: there
	// is no separate Emitter port.
	//
	// Emit 在本运行的通道上发布一帧，先盖上生产者无法知道的身份字段
	// （invocation、run path、正在执行的调用 id），再交给 Channel.Publish。
	// 它是唯一的事件出口：不存在独立的 Emitter 端口。
	Emit(ctx context.Context, ev *event.Frame) bool

	// Phase returns the run's current lifecycle state (running, awaiting-input,
	// ...). A nil run context reports PhaseRunning.
	//
	// Phase 返回运行当前的生命周期状态（running、awaiting-input……）。nil 运行
	// 上下文报告 PhaseRunning。
	Phase() Phase

	// SetPhase records the run's lifecycle state. The run lifecycle is its only
	// writer: RequestInput flips to awaiting-input and back to running while it
	// waits, and the terminal phase (done/failed/canceled) is written once the
	// run has ended. It exists because the session — which owns completion —
	// holds the RunContext through this interface, not a concrete type.
	//
	// SetPhase 记录运行的生命周期状态。运行生命周期是它唯一的写入者：RequestInput
	// 在等待期间翻到 awaiting-input 再回到 running；运行结束后写入终态相位
	// （done/failed/canceled）。它存在是因为写入完成逻辑的一方只经此接口持有
	// RunContext，而非具体类型。
	SetPhase(p Phase)

	// RequestInput suspends the run awaiting a named external input — the
	// single human-in-the-loop entry. It records the request authoritatively
	// (State) and flips the run to awaiting-input while it waits, then restores
	// running and clears the record. It delegates the actual waiting to the
	// run's InputResolver strategy; a run with no channel/strategy fails closed
	// with ErrInputUnavailable.
	//
	// RequestInput 暂停运行、等待一个具名外部输入——唯一的人工介入入口。它权威
	// 记录请求（State）并在等待期间把运行翻到 awaiting-input，随后恢复 running 并
	// 清除记录。实际等待委托给运行的 InputResolver 策略；无通道/策略的运行以
	// ErrInputUnavailable fail-closed。
	RequestInput(ctx context.Context, req event.PendingInput) (event.Inbound, error)

	// Pending returns the request the run is currently parked on, if any. It is
	// the in-process handle of the authoritative State record, so a caller
	// holding the run (the session's Run) can answer it — the read side of
	// Resume. A nil context reports none.
	//
	// Pending 返回运行当前停驻于其上的请求（若有）。它是权威 State 记录的进程内
	// 句柄，使持有运行（会话的 Run）的调用方能作答——即 Resume 的读侧。nil 上下文
	// 报告无。
	Pending() (event.PendingInput, bool)
}

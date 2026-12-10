package runctx

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/go-gocel/gocel/channel"
	"github.com/go-gocel/gocel/contract"
	"github.com/go-gocel/gocel/protocol"
)

// RunContext is the concrete per-turn environment. It is built once per turn and
// borrowed by the thin Executor.
//
// RunContext 是具体的 per-turn 环境。每轮构建一次，被薄 Executor 借用。
type RunContext struct {
	invocation string
	sessionID  string
	runPath    string

	ws          contract.Workspace
	state       contract.StateManager
	channel     channel.Channel
	environment func() map[string]any
	policy      contract.Policy
	sampler     contract.Sampler
	// resolver is the human-in-the-loop execution strategy behind
	// RequestInput; nil means the in-process strategy.
	// resolver 是 RequestInput 背后的人工介入执行策略；nil 表示进程内策略。
	resolver contract.InputResolver
	// phase is shared across WithCall copies so a call-scoped view and the base
	// view agree on the run's lifecycle state.
	// phase 在 WithCall 拷贝间共享，使 call-scoped 视图与基础视图对运行生命周期
	// 状态保持一致。
	phase *phaseCell
	// pending is shared across WithCall copies and holds the request the run is
	// parked on. The State port is the durable authority; this cell is the
	// in-process handle a caller holding the run reads to answer it.
	// pending 在 WithCall 拷贝间共享，保存运行停驻于其上的请求。State 端口是耐久
	// 权威；本 cell 是持有运行的调用方读取以作答的进程内句柄。
	pending *pendingCell

	// callID/callName scope a derived view to one executing tool call so its
	// emitted frames carry the call's identity. Zero on a base (non-call) view.
	callID   string
	callName string
}

// RunContextOption configures a RunContext at construction.
// RunContextOption 在构建时配置 RunContext。
type RunContextOption func(*RunContext)

// WithPolicy installs the run's permission source. Absent one, the run is
// governed by AllowAll — the explicit assembly default, supplied here
// once rather than left as a kernel fallback.
//
// WithPolicy 安装本运行的权限来源。未提供时，运行由 AllowAll 治理——显式
// 的组装默认值，在此提供一次，而非留作内核兜底。
func WithPolicy(p contract.Policy) RunContextOption {
	return func(e *RunContext) {
		if p != nil {
			e.policy = p
		}
	}
}

// WithSampler installs the run's narrow model-call capability, handed to
// in-run collaborators that must ask the model outside the kernel loop (an
// external host answering MCP sampling). Absent one, Sampler() is nil and such
// requests fail closed.
//
// WithSampler 安装本运行的窄模型调用能力，交给必须在核循环之外询问模型的运行内
// 协作者（应答 MCP sampling 的外部宿主）。未提供时 Sampler() 为 nil，此类请求
// fail-closed。
func WithSampler(s contract.Sampler) RunContextOption {
	return func(e *RunContext) {
		if s != nil {
			e.sampler = s
		}
	}
}

// WithInputResolver installs the run's human-in-the-loop execution strategy.
// Absent one, RequestInput uses the in-process strategy (publish the request,
// block on the channel for the reply).
//
// WithInputResolver 安装本运行的人工介入执行策略。未提供时，RequestInput 使用
// 进程内策略（发布请求、在通道上阻塞等待应答）。
func WithInputResolver(r contract.InputResolver) RunContextOption {
	return func(e *RunContext) {
		if r != nil {
			e.resolver = r
		}
	}
}

// phaseCell is the shared, concurrency-safe holder of a run's phase. It is a
// pointer so the WithCall copy and the base view observe the same state.
//
// phaseCell 是运行相位的共享、并发安全持有者。它是指针，使 WithCall 拷贝与基础
// 视图观察到同一状态。
type phaseCell struct {
	mu sync.RWMutex
	p  contract.Phase
}

func (c *phaseCell) get() contract.Phase {
	if c == nil {
		return contract.PhaseRunning
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.p == "" {
		return contract.PhaseRunning
	}
	return c.p
}

func (c *phaseCell) set(p contract.Phase) {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.p = p
	c.mu.Unlock()
}

// pendingCell is the shared, concurrency-safe holder of a run's outstanding
// input request, mirroring phaseCell. It is a pointer so the base view and a
// call-scoped copy see the same request.
//
// pendingCell 是运行未决输入请求的共享、并发安全持有者，与 phaseCell 同理。它
// 是指针，使基础视图与 call-scoped 拷贝看到同一请求。
type pendingCell struct {
	mu  sync.RWMutex
	req protocol.PendingInput
	set bool
}

func (c *pendingCell) put(req protocol.PendingInput) {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.req = req
	c.set = true
	c.mu.Unlock()
}

func (c *pendingCell) clear() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.req = protocol.PendingInput{}
	c.set = false
	c.mu.Unlock()
}

func (c *pendingCell) get() (protocol.PendingInput, bool) {
	if c == nil {
		return protocol.PendingInput{}, false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.req, c.set
}

// New builds a per-turn environment. facts is a snapshot provider so each
// Environment() call reads the host's current value.
//
// New 构建 per-turn 环境。environment 是读取器，使每次 Environment() 调用都取宿主
// 当前值。
func NewRunContext(sessionID, invocation, runPath string, ws contract.Workspace, state contract.StateManager, channel channel.Channel, environment func() map[string]any, opts ...RunContextOption) *RunContext {
	if environment == nil {
		environment = func() map[string]any { return nil }
	}
	e := &RunContext{
		invocation:  invocation,
		sessionID:   sessionID,
		runPath:     runPath,
		ws:          ws,
		state:       state,
		channel:     channel,
		environment: environment,
		policy:      contract.AllowAll{},
		phase:       &phaseCell{p: contract.PhaseRunning},
		pending:     &pendingCell{},
	}
	for _, opt := range opts {
		opt(e)
	}
	return e
}

var _ contract.RunContext = (*RunContext)(nil)

// WithCall returns a copy of this run context scoped to one tool call: Emit
// stamps the call's id and name. It is passed explicitly to the call's tool and
// its around hooks — the base run context is unchanged, so concurrent calls
// stay independent without any context smuggling.
//
// WithCall 返回本运行上下文针对一次工具调用的拷贝：Emit 盖上该调用的 id 与名称。
// 它被显式传给该调用的工具与拦截器——基础运行上下文不变，故并发调用彼此
// 独立，且无需任何 context 走私。
func (e *RunContext) WithCall(id, name string) *RunContext {
	if e == nil {
		return nil
	}
	c := *e
	c.callID = id
	c.callName = name
	return &c
}

// WithCall scopes runCtx to a tool call when it is a concrete *RunContext,
// otherwise returns it unchanged (test fakes keep the base view).
//
// WithCall 在 runCtx 为具体 *RunContext 时把它限定到一次工具调用；否则原样返回
// （测试替身保留基础视图）。
func WithCall(runCtx contract.RunContext, id, name string) contract.RunContext {
	if rc, ok := runCtx.(*RunContext); ok {
		return rc.WithCall(id, name)
	}
	return runCtx
}

func (e *RunContext) Invocation() string            { return e.invocation }
func (e *RunContext) SessionID() string             { return e.sessionID }
func (e *RunContext) RunPath() string               { return e.runPath }
func (e *RunContext) Workspace() contract.Workspace { return e.ws }
func (e *RunContext) State() contract.StateManager  { return e.state }
func (e *RunContext) Channel() channel.Channel       { return e.channel }
func (e *RunContext) Policy() contract.Policy {
	if e == nil || e.policy == nil {
		return contract.AllowAll{}
	}
	return e.policy
}

func (e *RunContext) Sampler() contract.Sampler { return e.sampler }

// Phase returns the run's lifecycle state; a nil context reports running.
// Phase 返回运行的生命周期状态；nil 上下文报告 running。
func (e *RunContext) Phase() contract.Phase {
	if e == nil {
		return contract.PhaseRunning
	}
	return e.phase.get()
}

// SetPhase records the run's lifecycle state; a nil context is a no-op.
// SetPhase 记录运行的生命周期状态；nil 上下文为空操作。
func (e *RunContext) SetPhase(p contract.Phase) {
	if e == nil || e.phase == nil {
		return
	}
	e.phase.set(p)
}

// Pending returns the request the run is parked on, if any; a nil context
// reports none.
// Pending 返回运行停驻于其上的请求（若有）；nil 上下文报告无。
func (e *RunContext) Pending() (protocol.PendingInput, bool) {
	if e == nil {
		return protocol.PendingInput{}, false
	}
	return e.pending.get()
}

// RequestInput is the single human-in-the-loop entry: it records the pending
// request authoritatively, flips the run to awaiting-input, delegates the wait
// to the run's strategy, then restores running and clears the record.
//
// RequestInput 是唯一的人工介入入口：权威记录待决请求、把运行翻到
// awaiting-input、把等待委托给运行的策略，随后恢复 running 并清除记录。
func (e *RunContext) RequestInput(ctx context.Context, req protocol.PendingInput) (protocol.Inbound, error) {
	if e == nil {
		return protocol.Inbound{}, contract.ErrInputUnavailable
	}
	if req.RequestID == "" {
		req.RequestID = protocol.NewInvocationID()
	}
	req.RunPath = e.runPath
	if req.CreatedAt.IsZero() {
		req.CreatedAt = time.Now()
	}
	e.recordPending(req)
	e.phase.set(contract.PhaseAwaitingInput)
	in, err := e.inputResolver().ResolveInput(ctx, e, req)
	if errors.Is(err, contract.ErrInputSuspended) {
		// A suspending strategy keeps the run parked: the pending record stays
		// authoritative and the phase stays awaiting-input, so a later resume
		// (possibly in another process) can read what the run waits on.
		//
		// 挂起策略使运行保持停驻：待决记录保持权威、相位保持 awaiting-input，
		// 使日后的恢复（可能在另一进程）能读到运行在等什么。
		return protocol.Inbound{}, err
	}
	e.clearPending(req.RequestID)
	e.phase.set(contract.PhaseRunning)
	return in, err
}

// recordPending writes the authoritative pending-request record; a run with
// no State port still proceeds (the frame remains the only record).
//
// recordPending 写入权威待决请求记录；无 State 端口的运行仍可继续（帧是唯一记录）。
func (e *RunContext) recordPending(req protocol.PendingInput) {
	if e.state != nil {
		e.state.Set(protocol.PendingInputStateKey(req.RequestID), req)
	}
	e.pending.put(req)
}

func (e *RunContext) clearPending(requestID string) {
	if e.state != nil {
		e.state.Delete(protocol.PendingInputStateKey(requestID))
	}
	e.pending.clear()
}

// inputResolver returns the run's HITL strategy, defaulting to the in-process
// one.
//
// inputResolver 返回本运行的 HITL 策略，默认进程内策略。
func (e *RunContext) inputResolver() contract.InputResolver {
	if e.resolver != nil {
		return e.resolver
	}
	return InProcessResolver()
}
func (e *RunContext) Environment() map[string]any {
	if e == nil || e.environment == nil {
		return nil
	}
	return e.environment()
}

// Emit publishes one frame on the turn's channel, stamping identity fields
// the producer cannot know: invocation, run path, and — on a call-scoped view
// (see WithCall) — the executing tool call's id and name.
//
// Emit 在本 turn 的通道上发布帧，盖生产者无法知道的身份字段：invocation、
// run path，以及在 call-scoped 视图（见 WithCall）上正在执行的工具调用 id 与
// 名称。
func (e *RunContext) Emit(ctx context.Context, ev *protocol.Frame) bool {
	if e == nil || ev == nil || e.channel == nil {
		return false
	}
	if ev.Invocation == "" {
		ev.Invocation = e.invocation
	}
	if ev.RunPath == "" {
		ev.RunPath = e.runPath
	}
	if ev.ToolCallID == "" && e.callID != "" {
		ev.ToolCallID = e.callID
		if ev.ToolName == "" {
			ev.ToolName = e.callName
		}
	}
	return e.channel.Publish(&channel.Event{
		// Droppability is the publisher's declaration now: only renderable
		// output may be evicted for a slow subscriber; every marker is a
		// semantic boundary it must still observe.
		Droppable: ev.Kind == protocol.FrameOutput,
		Payload:   ev,
	})
}

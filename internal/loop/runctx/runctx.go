package runctx

import (
	"context"
	"errors"
	"github.com/go-gocel/gocel/admission"
	"github.com/go-gocel/gocel/event"
	"github.com/go-gocel/gocel/extension"
	"github.com/go-gocel/gocel/hitl"
	"github.com/go-gocel/gocel/internal/loop/state"
	"github.com/go-gocel/gocel/internal/obs"
	"github.com/go-gocel/gocel/internal/session"
	"github.com/go-gocel/gocel/workspace"
	"log/slog"
	"sync"
	"time"

	"github.com/go-gocel/gocel/channel"
)

// ErrInputSuspended is returned by RunContext.RequestInput when the run's
// strategy hands control back instead of blocking — the persistent-suspension
// strategy. It is a control signal, not a failure: the pending request stays
// authoritative and the run parks at awaiting-input, to be continued by a
// resume once an answer arrives (possibly after a restart). The in-process
// strategy never returns it.
//
// ErrInputSuspended 在运行策略交还控制而非阻塞时（持久挂起策略）由
// RunContext.RequestInput 返回。它是控制信号而非失败：待决请求保持权威，运行
// 停驻于 awaiting-input，待应答到达后由恢复继续（可能跨重启）。进程内策略
// 从不返回它。
var ErrInputSuspended = errors.New("runctx: input suspended")

// runContext is the concrete per-turn environment behind the RunContext
// contract. It is built once per turn and borrowed by the Executor.
// runContext 是 RunContext 契约背后的具体 per-run 环境。每轮构建一次，被 Executor 借用。
// RunContext 是具体的 per-turn 环境。每轮构建一次，被薄 Executor 借用。
type runContext struct {
	invocation string
	sessionID  string
	runPath    string

	ws      workspace.Workspace
	state   state.StateManager
	channel channel.Channel
	policy  admission.Policy
	sampler extension.Sampler
	logger  *slog.Logger
	// resolver is the human-in-the-loop execution strategy behind
	// RequestInput; nil means the in-process strategy.
	// resolver 是 RequestInput 背后的人工介入执行策略；nil 时 RequestInput 按 fail-closed 处理。
	resolver hitl.InputResolver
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
type RunContextOption func(*runContext)

// WithPolicy installs the run's permission source. Absent one, the run is
// governed by AllowAll — the explicit assembly default, supplied here
// once rather than left as a kernel fallback.
//
// WithPolicy 安装本运行的权限来源。未提供时，运行由 AllowAll 治理——显式
// 的组装默认值，在此提供一次，而非留作内核兜底。
func WithPolicy(p admission.Policy) RunContextOption {
	return func(e *runContext) {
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
func WithSampler(s extension.Sampler) RunContextOption {
	return func(e *runContext) {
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
func WithInputResolver(r hitl.InputResolver) RunContextOption {
	return func(e *runContext) {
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
	p  Phase
}

func (c *phaseCell) get() Phase {
	if c == nil {
		return PhaseRunning
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.p == "" {
		return PhaseRunning
	}
	return c.p
}

func (c *phaseCell) set(p Phase) {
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
	req event.PendingInput
	set bool
}

func (c *pendingCell) put(req event.PendingInput) {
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
	c.req = event.PendingInput{}
	c.set = false
	c.mu.Unlock()
}

func (c *pendingCell) get() (event.PendingInput, bool) {
	if c == nil {
		return event.PendingInput{}, false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.req, c.set
}

// Params is what a run is built from: its identity and the resources it
// borrows. Every field lands on the accessor of the same name; nils are
// meaningful (no workspace, no state, no channel) and the accessors return
// them as such.
//
// Params 是构建一次运行所需的东西：身份与借用的资源。每个字段落在同名的访问器上；
// nil 是有含义的（无工作区、无状态、无通道），访问器原样返回。
type Params struct {
	SessionID  string
	Invocation string
	RunPath    string
	Workspace  workspace.Workspace
	State      state.StateManager
	Channel    channel.Channel
	Logger     *slog.Logger
}

// New builds a per-turn run context from p.
//
// New 由 p 构建 per-turn 运行环境。
func NewRunContext(p Params, opts ...RunContextOption) RunContext {
	e := &runContext{
		invocation: p.Invocation,
		sessionID:  p.SessionID,
		runPath:    p.RunPath,
		ws:         p.Workspace,
		state:      p.State,
		channel:    p.Channel,
		policy:     admission.AllowAll{},
		phase:      &phaseCell{p: PhaseRunning},
		pending:    &pendingCell{},
		logger:     obs.Or(p.Logger),
	}
	for _, opt := range opts {
		opt(e)
	}
	e.logger = e.logger.With(
		slog.String(obs.KeySessionID, e.sessionID),
		slog.String(obs.KeyInvocation, e.invocation),
		slog.String(obs.KeyRunPath, e.runPath),
	)
	obs.Log(e.logger, context.Background(), slog.LevelDebug, "run context created",
		slog.Any("has_workspace", e.ws != nil))
	return e
}

var (
	_ RunContext    = (*runContext)(nil)
	_ extension.Run = RunContext(nil)
	_ hitl.Run      = RunContext(nil)
)

// WithCall returns a copy of this run context scoped to one tool call: Emit
// stamps the call's id and name. It is passed explicitly to the call's tool and
// its around hooks — the base run context is unchanged, so concurrent calls
// stay independent without any context smuggling.
//
// WithCall 返回本运行上下文针对一次工具调用的拷贝：Emit 盖上该调用的 id 与名称。
// 它被显式传给该调用的工具与拦截器——基础运行上下文不变，故并发调用彼此
// 独立，且无需任何 context 走私。
func (e *runContext) WithCall(id, name string) *runContext {
	if e == nil {
		return nil
	}
	c := *e
	c.callID = id
	c.callName = name
	return &c
}

// WithCall scopes runCtx to a tool call when it is a concrete *runContext,
// otherwise returns it unchanged (test fakes keep the base view).
//
// WithCall 在 runCtx 为具体 *runContext 时把它限定到一次工具调用；否则原样返回
// （测试替身保留基础视图）。
func WithCall(runCtx RunContext, id, name string) RunContext {
	if rc, ok := runCtx.(*runContext); ok {
		return rc.WithCall(id, name)
	}
	return runCtx
}

func (e *runContext) Invocation() string             { return e.invocation }
func (e *runContext) SessionID() string              { return e.sessionID }
func (e *runContext) RunPath() string                { return e.runPath }
func (e *runContext) Workspace() workspace.Workspace { return e.ws }
func (e *runContext) State() state.StateManager      { return e.state }
func (e *runContext) Channel() channel.Channel       { return e.channel }
func (e *runContext) Policy() admission.Policy {
	if e == nil || e.policy == nil {
		return admission.AllowAll{}
	}
	return e.policy
}

func (e *runContext) Sampler() extension.Sampler { return e.sampler }

// Logger returns the run's diagnostic logger, or Discard for a nil context.
func (e *runContext) Logger() *slog.Logger {
	if e == nil {
		return obs.Or(nil)
	}
	return obs.Or(e.logger)
}

// Phase returns the run's lifecycle state; a nil context reports running.
// Phase 返回运行的生命周期状态；nil 上下文报告 running。
func (e *runContext) Phase() Phase {
	if e == nil {
		return PhaseRunning
	}
	return e.phase.get()
}

// SetPhase records the run's lifecycle state; a nil context is a no-op.
// SetPhase 记录运行的生命周期状态；nil 上下文为空操作。
func (e *runContext) SetPhase(p Phase) {
	if e == nil || e.phase == nil {
		return
	}
	e.phase.set(p)
}

// Pending returns the request the run is parked on, if any; a nil context
// reports none.
// Pending 返回运行停驻于其上的请求（若有）；nil 上下文报告无。
func (e *runContext) Pending() (event.PendingInput, bool) {
	if e == nil {
		return event.PendingInput{}, false
	}
	return e.pending.get()
}

// RequestInput is the single human-in-the-loop entry: it records the pending
// request authoritatively, flips the run to awaiting-input, delegates the wait
// to the run's strategy, then restores running and clears the record.
//
// RequestInput 是唯一的人工介入入口：权威记录待决请求、把运行翻到
// awaiting-input、把等待委托给运行的策略，随后恢复 running 并清除记录。
func (e *runContext) RequestInput(ctx context.Context, req event.PendingInput) (event.Inbound, error) {
	if e == nil {
		return event.Inbound{}, hitl.ErrInputUnavailable
	}
	if req.RequestID == "" {
		req.RequestID = session.NewInvocationID()
	}
	req.RunPath = e.runPath
	if req.CreatedAt.IsZero() {
		req.CreatedAt = time.Now()
	}
	start := time.Now()
	obs.LogRun(e, ctx, slog.LevelInfo, "input requested",
		slog.Any(obs.KeyRequestID, req.RequestID),
		slog.Any(obs.KeyKind, string(req.Kind)),
		slog.Any(obs.KeyTool, req.Tool),
		slog.Any(obs.KeyArgs, req.Args),
		slog.Any("prompt", req.Prompt),
		slog.Any("timeout", req.Timeout.String()))
	e.recordPending(req)
	e.phase.set(PhaseAwaitingInput)
	resolver := e.inputResolver()
	if resolver == nil {
		e.clearPending(req.RequestID)
		e.phase.set(PhaseRunning)
		obs.LogRun(e, ctx, slog.LevelWarn, "input unavailable: no resolver",
			append([]slog.Attr{slog.Any(obs.KeyRequestID, req.RequestID), obs.Duration(start)}, obs.Err(hitl.ErrInputUnavailable)...)...)
		return event.Inbound{}, hitl.ErrInputUnavailable
	}
	in, err := resolver.ResolveInput(ctx, e, req)
	if errors.Is(err, ErrInputSuspended) {
		// A suspending strategy keeps the run parked: the pending record stays
		// authoritative and the phase stays awaiting-input, so a later resume
		// (possibly in another process) can read what the run waits on.
		//
		// 挂起策略使运行保持停驻：待决记录保持权威、相位保持 awaiting-input，
		// 使日后的恢复（可能在另一进程）能读到运行在等什么。
		obs.LogRun(e, ctx, slog.LevelInfo, "input suspended",
			slog.Any(obs.KeyRequestID, req.RequestID), obs.Duration(start))
		return event.Inbound{}, err
	}
	e.clearPending(req.RequestID)
	e.phase.set(PhaseRunning)
	attrs := []slog.Attr{
		slog.Any(obs.KeyRequestID, req.RequestID),
		slog.Any(obs.KeyKind, string(in.Kind)),
		slog.Any("reply_content", in.Content),
		slog.Any("reply_length", len(in.Content)),
		obs.Duration(start),
	}
	attrs = append(attrs, obs.Err(err)...)
	if err != nil {
		obs.LogRun(e, ctx, slog.LevelWarn, "input request failed", attrs...)
	} else {
		obs.LogRun(e, ctx, slog.LevelInfo, "input resolved", attrs...)
	}
	return in, err
}

// recordPending writes the authoritative pending-request record; a run with
// no State port still proceeds (the frame remains the only record).
//
// recordPending 写入权威待决请求记录；无 State 端口的运行仍可继续（帧是唯一记录）。
func (e *runContext) recordPending(req event.PendingInput) {
	if e.state != nil {
		e.state.Set(event.PendingInputStateKey(req.RequestID), req)
	}
	e.pending.put(req)
}

func (e *runContext) clearPending(requestID string) {
	if e.state != nil {
		e.state.Delete(event.PendingInputStateKey(requestID))
	}
	e.pending.clear()
}

// inputResolver returns the run's HITL strategy. The kernel installs no
// default: a run without a strategy cannot answer a request and fails
// closed. The assembly (agent) supplies the in-process strategy.
//
// inputResolver 返回本运行的 HITL 策略。内核不安装默认值：无策略的运行无法应答
// 请求，按 fail-closed 处理。进程内策略由组装方（agent）提供。
func (e *runContext) inputResolver() hitl.InputResolver {
	return e.resolver
}

// Emit publishes one frame on the turn's channel, stamping identity fields
// the producer cannot know: invocation, run path, and — on a call-scoped view
// (see WithCall) — the executing tool call's id and name.
//
// Emit 在本 turn 的通道上发布帧，盖生产者无法知道的身份字段：invocation、
// run path，以及在 call-scoped 视图（见 WithCall）上正在执行的工具调用 id 与
// 名称。
func (e *runContext) Emit(ctx context.Context, ev *event.Frame) bool {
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
	env := &channel.Event{
		// Droppability is the publisher's declaration now: only renderable
		// output may be evicted for a slow subscriber; every marker is a
		// semantic boundary it must still observe.
		Droppable: ev.Kind == event.FrameOutput,
		// The frame carries its own copy of the sequence: it implements
		// channel.SequenceCarrier, so Publish stamps it inside the channel
		// lock, before fanout — consumers unwrapping the payload never race
		// the write. Emit does not write Seq itself; a post-publish write
		// would race every subscriber the fanout already woke.
		//
		// 帧自带序号副本：它实现 channel.SequenceCarrier，故 Publish 在通道锁内、
		// 扇出前盖章——解包载荷的消费者不会与写入竞争。Emit 不自行写 Seq；发布
		// 之后再写会与扇出已唤醒的全部订阅者竞争。
		Payload: ev,
	}
	ok := e.channel.Publish(env)
	obs.LogRun(e, ctx, slog.LevelDebug, "event published",
		slog.Any("frame_kind", int(ev.Kind)),
		slog.Any("frame_mark", string(ev.Mark)),
		slog.Any("frame_style", string(ev.Style)),
		slog.Any(obs.KeyContentBytes, len(ev.Content)),
		slog.Any(obs.KeyTool, ev.ToolName),
		slog.Any(obs.KeyToolCallID, ev.ToolCallID),
		slog.Any("seq", ev.Seq),
		slog.Any("published", ok))
	return ok
}

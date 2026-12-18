package hooks

import (
	"context"
	"iter"
	"sync"

	"github.com/go-gocel/gocel/channel"
	"github.com/go-gocel/gocel/extension"
	extcontract "github.com/go-gocel/gocel/internal/extension/contract"
	"github.com/go-gocel/gocel/internal/session"
	"github.com/go-gocel/gocel/tools"
)

// ── Interceptor set storage ─────────────────────────────────────────────

type hookEntry[T any] struct {
	id uint64
	fn T
}

// hookSet is a concurrency-safe, snapshot-firing callback list. Registration
// order is onion order: first registered fires first / sits outermost.
//
// hookSet 是并发安全、快照触发的回调列表。注册顺序即洋葱顺序：先注册先触发/
// 居外层。
type hookSet[T any] struct {
	mu      sync.RWMutex
	entries []hookEntry[T]
	nextID  uint64
}

func (s *hookSet[T]) add(fn T) func() {
	s.mu.Lock()
	s.nextID++
	id := s.nextID
	s.entries = append(s.entries, hookEntry[T]{id: id, fn: fn})
	s.mu.Unlock()
	return func() { s.remove(id) }
}

func (s *hookSet[T]) remove(id uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.entries {
		if s.entries[i].id == id {
			s.entries = append(s.entries[:i], s.entries[i+1:]...)
			return
		}
	}
}

func (s *hookSet[T]) snapshot() []T {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]T, 0, len(s.entries))
	for _, e := range s.entries {
		out = append(out, e.fn)
	}
	return out
}

// Hooks is the concrete interceptor collection used by the Executor. It
// implements extension.Registrar, so the mechanism lives entirely inside this
// package and the rest of the tree sees it only as extension.Registrar.
//
// Hooks 是 Executor 使用的具体拦截器集合。它实现 extension.Registrar，使机制完全留在
// 本包，树中其余部分只以 extension.Registrar 看见它。它也实现 extcontract.FrameSource：
// 构造时传入的会话通道，就是模块 on_event 观测生命周期帧所用的通道。
type Hooks struct {
	interceptors hookSet[tools.Interceptor]
	channel      channel.Channel
}

var (
	_ extension.Registrar     = (*Hooks)(nil)
	_ extcontract.FrameSource = (*Hooks)(nil)
)

// NewHooks New creates an empty interceptor collection over the session channel ch.
// ch may be nil: the collection is then isolated and a module registered on
// it receives no lifecycle frame observations.
//
// New 创建基于会话通道 ch 的空拦截器集合。ch 可为 nil：集合此时是隔离的，在其上
// 注册的模块收不到生命周期帧观测。
func NewHooks(ch channel.Channel) *Hooks { return &Hooks{channel: ch} }

// Events Channel returns the session channel lifecycle frames are observed on, or
// nil for an isolated collection.
//
// Channel 返回观测生命周期帧所用的会话通道；隔离集合返回 nil。
// Events streams the session channel: replay, then live. Satisfies extension/contract.FrameSource.
// Events 流式投递会话通道：先回放再实时。满足 extension/contract.FrameSource。
func (h *Hooks) Events(ctx context.Context) iter.Seq[*channel.Event] {
	if h == nil || h.channel == nil {
		return func(func(*channel.Event) bool) {}
	}
	return h.channel.Events(ctx)
}

// Seq is the session channel's watermark. Satisfies extension/contract.FrameSource.
// Seq 是会话通道的水位。满足 extension/contract.FrameSource。
func (h *Hooks) Seq() uint64 {
	if h == nil || h.channel == nil {
		return 0
	}
	return h.channel.Seq()
}

func (h *Hooks) Channel() channel.Channel {
	if h == nil {
		return nil
	}
	return h.channel
}

// is the hook-collection capability an Executor consumes:
// registration (Registrar) plus the ordered snapshot the model/tool dispatch
// reads. It is declared at the consumer — the executor — as an unexported
// need; *Hooks is the in-tree implementation.
//
// interceptorRegistry 是 Executor 消费的钩子集合能力：注册（Registrar）加上
// 模型/工具派发读取的有序快照。它声明在消费侧（executor）以非导出需求的形式
// 表达；*Hooks 是树内实现。
type HookRegistry interface {
	extension.Registrar
	Interceptors() []tools.Interceptor
}

// correlation reads run/step identity from the explicit runCtx and the step
// cursor in ctx (-1 outside a step loop). The agent name is the last segment
// of the run path (a root run's path equals its agent name).
//
// correlation 从显式 runCtx 读取运行/步身份，步骤序号取自 ctx 的步骤游标
// （step 循环外为 -1）。agent 名是 run path 的末段（根运行的 path 等于其
// agent 名）。
func correlation(ctx context.Context, runCtx tools.Run) (invocationID, agentName string, stepIndex int) {
	stepIndex = -1
	if runCtx != nil {
		invocationID = runCtx.Invocation()
		agentName = session.AgentNameFromRunPath(runCtx.RunPath())
	}
	if n, ok := StepFromContext(ctx); ok {
		stepIndex = n
	}
	return invocationID, agentName, stepIndex
}

// ── Registration (extension.Registrar) ───────────────────────────────────────

func (h *Hooks) OnInterceptor(fn tools.Interceptor) func() {
	return h.interceptors.add(fn)
}

// Interceptors returns the current interceptor snapshot, in onion order: the
// first registered is outermost.
//
// Interceptors 返回当前拦截器快照，按洋葱顺序：先注册者居最外层。
func (h *Hooks) Interceptors() []tools.Interceptor {
	if h == nil {
		return nil
	}
	return h.interceptors.snapshot()
}

// StampCall stamps a Call envelope with the run/step identity before the
// interceptor chain fires, so an interceptor reads identity instead of
// reconstructing it.
//
// StampCall 在拦截器链触发前把运行/步身份盖上 Call 信封，使拦截器读取身份而非
// 重建。
func StampCall(ctx context.Context, runCtx tools.Run, call *tools.Call) {
	if call == nil {
		return
	}
	call.InvocationID, call.AgentName, call.StepIndex = correlation(ctx, runCtx)
}

// Package hitl names the human-in-the-loop contract: how a run that waits
// for a person asks for an answer, and what it may touch while it waits.
//
// 它是人工介入的契约：等待人的运行如何索取应答，等待期间它能接触什么。
//
// # 它是什么
//
// 一个接口（InputResolver）、它能看到的最小运行面（Run），以及进程内的默认
// 策略。词汇——待决请求与人的答复——在 event 包；这里只定义「谁来取答复」。
//
// # 在项目中的位置
//
// 词汇层之上、行为层之下：只依赖 event 与 channel。agent 用它装配
// （WithInputResolver），内核的运行环境实现它。两边都向下依赖这里，互不
// 相识。
package hitl

import (
	"context"
	"errors"

	"github.com/go-gocel/gocel/channel"
	"github.com/go-gocel/gocel/event"
)

// Run is what a resolver may ask of the run that is waiting: publish one
// frame on its stream (so a UI can render the request) and reach its channel
// (so the reply can arrive). A resolver never sees the kernel's full run
// context, only these two things.
//
// Run 是解析器可以向等待中的运行索取的全部：在它的流上发一帧（供 UI 渲染请求）、
// 接触它的通道（接收应答）。解析器永远看不到内核完整的运行环境，只有这两件事。
type Run interface {
	Emit(ctx context.Context, ev *event.Frame) bool
	Channel() channel.Channel
}

// InputResolver is the human-in-the-loop execution strategy. The in-process
// strategy blocks the caller until a reply arrives; a persistent strategy
// records the request and returns control, to be resumed later. The concept
// — a run awaiting a named input — is one; only how long it stays suspended
// differs.
//
// InputResolver 是人工介入的执行策略。进程内策略阻塞调用方直至应答到达；持久
// 策略记录请求并交还控制、待日后恢复。「运行等待具名输入」这个概念只有一个；
// 区别仅在挂起多久。
type InputResolver interface {
	// ResolveInput obtains the input for one pending request. It returns the
	// human's inbound reply, or an error when none can be obtained (which
	// the caller treats as fail-closed).
	//
	// ResolveInput 为单个待决请求取得输入。返回人类的入站应答；无法取得时返回
	// 错误（调用方按 fail-closed 处理）。
	ResolveInput(ctx context.Context, run Run, req event.PendingInput) (event.Inbound, error)
}

// InputResolverFunc adapts a function to InputResolver.
//
// InputResolverFunc 把函数适配成 InputResolver。
type InputResolverFunc func(ctx context.Context, run Run, req event.PendingInput) (event.Inbound, error)

// ResolveInput calls f.
//
// ResolveInput 调用 f。
func (f InputResolverFunc) ResolveInput(ctx context.Context, run Run, req event.PendingInput) (event.Inbound, error) {
	return f(ctx, run, req)
}

// InProcessInputResolver is the default strategy: it publishes the pending
// request as a frame so a UI can render it, then blocks on the run's channel
// until the matching reply arrives (bounded by the request's Timeout). It
// fails closed when no channel is bound.
//
// InProcessInputResolver 是默认策略：把待决请求作为帧发布供 UI 渲染，然后在运行
// 通道上阻塞直至匹配应答到达（受请求 Timeout 约束）。无通道绑定时 fail-closed。
func InProcessInputResolver() InputResolver { return inProcessResolver{} }

// ErrInputUnavailable is returned by the in-process resolver when a run needs
// external input but has no way to obtain it (no channel). It is a
// fail-closed error: an unanswerable request must never be silently allowed.
//
// ErrInputUnavailable 在运行需要外部输入但无法取得时（无通道）由进程内解析器
// 返回。它是 fail-closed 错误：无法应答的请求绝不静默放行。
var ErrInputUnavailable = errors.New("hitl: input unavailable")

type inProcessResolver struct{}

// ResolveInput publishes, then waits. A reply that arrives before the wait
// begins is not lost: the channel replays its input ring to every new
// subscriber and clears it only when the last subscriber leaves.
//
// ResolveInput 先发布再等待。在等待开始前到达的应答不会丢失：通道把输入回放环
// 重放给每个新订阅者，只在最后一个订阅者离开时清空。
func (inProcessResolver) ResolveInput(ctx context.Context, run Run, req event.PendingInput) (event.Inbound, error) {
	if run == nil || run.Channel() == nil {
		return event.Inbound{}, ErrInputUnavailable
	}
	run.Emit(ctx, req.Frame())

	waitCtx := ctx
	if req.Timeout > 0 {
		var cancel context.CancelFunc
		waitCtx, cancel = context.WithTimeout(ctx, req.Timeout)
		defer cancel()
	}
	in, err := run.Channel().AwaitReply(waitCtx, req.RequestID)
	if err != nil {
		return event.Inbound{}, err
	}
	if v, ok := event.UnwrapInbound(in); ok {
		return v, nil
	}
	return event.Inbound{}, ErrInputUnavailable
}

// InputResolverFunc satisfies InputResolver.
//
// InputResolverFunc 满足 InputResolver。
var _ InputResolver = (InputResolverFunc)(nil)

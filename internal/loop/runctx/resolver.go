package runctx

import (
	"context"
	"errors"
	"github.com/go-gocel/gocel/internal/channel"
	"github.com/go-gocel/gocel/internal/event"
)

// ErrInputUnavailable is returned by RunContext.RequestInput when a run needs
// external input but has no way to obtain it (no channel / no strategy). It is
// a fail-closed error: an unanswerable request must never be silently allowed.
//
// ErrInputUnavailable 在运行需要外部输入但无法取得时（无通道/无策略）由
// RunContext.RequestInput 返回。它是 fail-closed 错误：无法应答的请求绝不静默放行。
var ErrInputUnavailable = errors.New("runctx: input unavailable")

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

// InputResolver is the pluggable human-in-the-loop execution strategy. It is
// the port behind RunContext.RequestInput: the in-process strategy blocks the
// caller until a reply arrives (the degenerate case), while a persistent
// strategy records the request and returns control, to be resumed later. The
// concept — a run awaiting a named input — is one; only how long it stays
// suspended differs.
//
// InputResolver 是可插拔的人工介入执行策略。它是 RunContext.RequestInput 背后的
// 端口：进程内策略阻塞调用方直至应答到达（退化情形），持久策略则记录请求并交还
// 控制、待日后恢复。「运行等待具名输入」这个概念只有一个；区别仅在挂起多久。
type InputResolver interface {
	// ResolveInput obtains the input for one pending request. It returns the
	// human's inbound reply, or an error when none can be obtained (which the
	// caller treats as fail-closed).
	//
	// ResolveInput 为单个待决请求取得输入。返回人类的入站应答；无法取得时返回
	// 错误（调用方按 fail-closed 处理）。
	ResolveInput(ctx context.Context, runCtx Run, req event.PendingInput) (event.Inbound, error)
}

// InputResolverFunc adapts a function to InputResolver.
//
// InputResolverFunc 把函数适配成 InputResolver。
type InputResolverFunc func(ctx context.Context, runCtx Run, req event.PendingInput) (event.Inbound, error)

// ResolveInput calls f.
// ResolveInput 调用 f。
func (f InputResolverFunc) ResolveInput(ctx context.Context, runCtx Run, req event.PendingInput) (event.Inbound, error) {
	return f(ctx, runCtx, req)
}

// Run is what a resolver may ask of the run that is waiting: publish one
// frame on its stream (so a UI can render the request) and reach its channel
// (so the reply can arrive). It is declared here, at the consumer: a resolver
// never sees the kernel's full run context, only these two things.
//
// Run 是解析器可以向等待中的运行索取的全部：在它的流上发一帧（供 UI 渲染请求）、
// 接触它的通道（接收应答）。它声明在消费侧：解析器永远看不到内核完整的运行环境，
// 只有这两件事。
type Run interface {
	Emit(ctx context.Context, ev *event.Frame) bool
	Channel() channel.Channel
}

// InProcessResolver is the default human-in-the-loop strategy of a run: it
// publishes the pending request as a frame so a UI can render it, then blocks
// on the run's channel until the matching reply arrives (bounded by the
// request's Timeout). It fails closed when no channel is bound.
//
// It lives beside the port it defaults because the channel's Inbound is the
// runtime's own payload convention, and the conversion from payload back to
// Inbound happens in exactly one place.
//
// InProcessResolver 是运行的默认人工介入策略：把待决请求作为帧发布供 UI 渲染，
// 然后在运行通道上阻塞直至匹配应答到达（受请求 Timeout 约束）。无通道绑定时
// fail-closed。
//
// 它位于其默认化的端口旁，因为通道的 Inbound 是运行时自己的载荷约定，载荷回到
// Inbound 的转换只在这一个地方发生。
func InProcessResolver() InputResolver { return inProcessResolver{} }

type inProcessResolver struct{}

func (inProcessResolver) ResolveInput(ctx context.Context, runCtx Run, req event.PendingInput) (event.Inbound, error) {
	if runCtx == nil || runCtx.Channel() == nil {
		return event.Inbound{}, ErrInputUnavailable
	}
	// Publish, then wait. A reply that arrives before the wait begins is not
	// lost: the channel replays its input ring to every new subscriber and
	// clears it only when the last subscriber leaves.
	//
	// 先发布再等待。在等待开始前到达的应答不会丢失：通道把输入回放环重放给每个
	// 新订阅者，只在最后一个订阅者离开时清空。
	runCtx.Emit(ctx, req.Frame())

	waitCtx := ctx
	if req.Timeout > 0 {
		var cancel context.CancelFunc
		waitCtx, cancel = context.WithTimeout(ctx, req.Timeout)
		defer cancel()
	}
	in, err := runCtx.Channel().AwaitReply(waitCtx, req.RequestID)
	if err != nil {
		return event.Inbound{}, err
	}
	if v, ok := event.UnwrapInbound(in); ok {
		return v, nil
	}
	return event.Inbound{}, ErrInputUnavailable
}

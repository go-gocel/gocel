package contract

import (
	"context"
	"errors"

	"github.com/go-gocel/gocel/protocol"
)

// ErrInputUnavailable is returned by RunContext.RequestInput when a run needs
// external input but has no way to obtain it (no channel / no strategy). It is
// a fail-closed error: an unanswerable request must never be silently allowed.
//
// ErrInputUnavailable 在运行需要外部输入但无法取得时（无通道/无策略）由
// RunContext.RequestInput 返回。它是 fail-closed 错误：无法应答的请求绝不静默放行。
var ErrInputUnavailable = errors.New("runtime: input unavailable")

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
var ErrInputSuspended = errors.New("runtime: input suspended")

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
	ResolveInput(ctx context.Context, runCtx RunContext, req protocol.PendingInput) (protocol.Inbound, error)
}

// InProcessResolver returns the degenerate blocking strategy: it publishes the
// pending request as a frame so a UI can render it, then blocks on the run's
// channel until the matching reply arrives (bounded by the request's Timeout,
// which the channel layer turns into an error). It fails closed when no channel
// is bound. It is the default strategy and the primary tier of an escalation
// chain.
//
// InProcessResolver 返回退化的阻塞策略：把待决请求作为帧发布供 UI 渲染，然后在运行
// 通道上阻塞直至匹配应答到达（受请求的 Timeout 约束，通道层把它变为错误）。无通道
// 绑定时 fail-closed。它是默认策略，也是升级链的首层。
func InProcessResolver() InputResolver { return inProcessResolver{} }

// InputResolverFunc adapts a function to InputResolver.
//
// InputResolverFunc 把函数适配为 InputResolver。
type InputResolverFunc func(ctx context.Context, runCtx RunContext, req protocol.PendingInput) (protocol.Inbound, error)

// ResolveInput calls f.
// ResolveInput 调用 f。
func (f InputResolverFunc) ResolveInput(ctx context.Context, runCtx RunContext, req protocol.PendingInput) (protocol.Inbound, error) {
	return f(ctx, runCtx, req)
}

type inProcessResolver struct{}

func (inProcessResolver) ResolveInput(ctx context.Context, runCtx RunContext, req protocol.PendingInput) (protocol.Inbound, error) {
	if runCtx == nil || runCtx.Channel() == nil {
		return protocol.Inbound{}, ErrInputUnavailable
	}
	runCtx.Emit(ctx, protocol.PendingInputFrame(req))

	waitCtx := ctx
	if req.Timeout > 0 {
		var cancel context.CancelFunc
		waitCtx, cancel = context.WithTimeout(ctx, req.Timeout)
		defer cancel()
	}
	return runCtx.Channel().AwaitReply(waitCtx, req.RequestID)
}

// Escalate composes resolvers into an escalation chain: it tries each in order
// and returns the first answer. A resolver that parks the run
// (ErrInputSuspended) short-circuits the chain — a parked run is a decision,
// not a failure — but any other error escalates to the next resolver. When
// every resolver fails, the last error is returned, so the caller stays
// fail-closed. nil entries are skipped; a chain of no resolvers is nil.
//
// Escalate 把若干解析器组合为升级链：按序尝试并返回首个答案。使运行停驻
// （ErrInputSuspended）的解析器短路整条链——停驻的运行为一种决定，而非失败——其余
// 任何错误则升级到下一个解析器。全部失败时返回最后一个错误，使调用方保持 fail-closed。
// nil 项被跳过；不含任何解析器的链为 nil。
func Escalate(resolvers ...InputResolver) InputResolver {
	chain := make([]InputResolver, 0, len(resolvers))
	for _, r := range resolvers {
		if r != nil {
			chain = append(chain, r)
		}
	}
	switch len(chain) {
	case 0:
		return nil
	case 1:
		return chain[0]
	}
	return escalatingResolver{chain: chain}
}

type escalatingResolver struct{ chain []InputResolver }

func (e escalatingResolver) ResolveInput(ctx context.Context, runCtx RunContext, req protocol.PendingInput) (protocol.Inbound, error) {
	var last error
	for _, r := range e.chain {
		in, err := r.ResolveInput(ctx, runCtx, req)
		if err == nil {
			return in, nil
		}
		if errors.Is(err, ErrInputSuspended) {
			return protocol.Inbound{}, err
		}
		last = err
	}
	return protocol.Inbound{}, last
}

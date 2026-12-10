package input

import (
	"context"

	"github.com/go-gocel/gocel/channel"
)

// InProcessResolver is the default human-in-the-loop strategy of a run: it
// publishes the pending request as a frame so a UI can render it, then blocks
// on the run's channel until the matching reply arrives (bounded by the
// request's Timeout). It fails closed when no channel is bound.
//
// It lives here because it is the input module's default strategy: the
// injector writes an Inbound into the channel's opaque payload, and this is
// the one place that unwraps it.
//
// InProcessResolver 是运行的默认人工介入策略：把待决请求作为帧发布供 UI 渲染，
// 然后在运行通道上阻塞直至匹配应答到达（受请求 Timeout 约束）。无通道绑定时
// fail-closed。
//
// 它属于此处而非 contract：channel 的 Inbound 是循环自己的载荷约定，载荷回到
// Inbound 的转换只在这一个地方发生。
func InProcessResolver() InputResolver { return inProcessResolver{} }

type inProcessResolver struct{}

func (inProcessResolver) ResolveInput(ctx context.Context, runCtx Run, req PendingInput) (Inbound, error) {
	if runCtx == nil || runCtx.Channel() == nil {
		return Inbound{}, ErrInputUnavailable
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
		return Inbound{}, err
	}
	return inboundPayload(in)
}

// inboundPayload unwraps the channel item back into the run's own input
// vocabulary. The channel never inspects Payload; this is the one place that
// knows the injector wrote an Inbound into it. An item carrying anything else
// cannot answer a pending request, so it fails closed.
//
// inboundPayload 把通道 item 解回运行自己的输入词汇。通道从不解释 Payload；这里是
// 唯一知道注入方写入的是 Inbound 的地方。携带其他值无法回答待决请求，故 fail-closed。
func inboundPayload(in channel.Inbound) (Inbound, error) {
	v, ok := in.Payload.(Inbound)
	if !ok {
		return Inbound{}, ErrInputUnavailable
	}
	return v, nil
}

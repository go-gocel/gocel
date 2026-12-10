package runctx

import (
	"context"

	"github.com/go-gocel/gocel/channel"
	"github.com/go-gocel/gocel/contract"
	"github.com/go-gocel/gocel/protocol"
)

// InProcessResolver is the default human-in-the-loop strategy of a run: it
// publishes the pending request as a frame so a UI can render it, then blocks
// on the run's channel until the matching reply arrives (bounded by the
// request's Timeout). It fails closed when no channel is bound.
//
// It lives here, not in contract: the channel's Inbound is the loop's own
// payload convention, and the payload is translated back to protocol.Inbound at
// exactly this one place.
//
// InProcessResolver 是运行的默认人工介入策略：把待决请求作为帧发布供 UI 渲染，
// 然后在运行通道上阻塞直至匹配应答到达（受请求 Timeout 约束）。无通道绑定时
// fail-closed。
//
// 它属于此处而非 contract：channel 的 Inbound 是循环自己的载荷约定，载荷回到
// protocol.Inbound 的转换只在这一个地方发生。
func InProcessResolver() contract.InputResolver { return inProcessResolver{} }

type inProcessResolver struct{}

func (inProcessResolver) ResolveInput(ctx context.Context, runCtx contract.RunContext, req protocol.PendingInput) (protocol.Inbound, error) {
	if runCtx == nil || runCtx.Channel() == nil {
		return protocol.Inbound{}, contract.ErrInputUnavailable
	}
	runCtx.Emit(ctx, protocol.PendingInputFrame(req))

	waitCtx := ctx
	if req.Timeout > 0 {
		var cancel context.CancelFunc
		waitCtx, cancel = context.WithTimeout(ctx, req.Timeout)
		defer cancel()
	}
	in, err := runCtx.Channel().AwaitReply(waitCtx, req.RequestID)
	if err != nil {
		return protocol.Inbound{}, err
	}
	return inboundPayload(in)
}

// inboundPayload unwraps the channel item back into the run's own input
// vocabulary. The channel never inspects Payload; this is the one place that
// knows the injector wrote a protocol.Inbound into it. An item carrying
// anything else cannot answer a pending request, so it fails closed.
//
// inboundPayload 把通道 item 解回运行自己的输入词汇。通道从不解释 Payload；这里
// 是唯一知道注入方写入的是 protocol.Inbound 的地方。携带其他值无法回答待决请求，
// 故 fail-closed。
func inboundPayload(in channel.Inbound) (protocol.Inbound, error) {
	v, ok := in.Payload.(protocol.Inbound)
	if !ok {
		return protocol.Inbound{}, contract.ErrInputUnavailable
	}
	return v, nil
}
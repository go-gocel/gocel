package event

import (
	"time"

	"github.com/go-gocel/gocel/internal/channel"
	"github.com/go-gocel/gocel/internal/model"
)

// InboundKind classifies a message injected into a run's channel.
//
// InboundKind 分类注入运行通道的消息种类。
type InboundKind string

const (
	// InboundMessage is conversation/steering content. Idle it opens a turn;
	// mid-run it is consumed at the next step boundary (steering).
	// InboundMessage 是对话/转向内容。空闲时开启一轮；运行中在下一 step 边界被消费。
	InboundMessage InboundKind = "message"
	// InboundApproval replies to an approval request; Content carries the
	// decision (approve / reject / modified).
	// InboundApproval 回答审批请求；Content 携带裁决（approve/reject/modified）。
	InboundApproval InboundKind = "approval"
	// InboundAbort requests termination of the current run at the next safe
	// point. Content may carry a reason.
	// InboundAbort 请求在下一个安全点终止当前运行；Content 可携带原因。
	InboundAbort InboundKind = "abort"
)

// Inbound is one lossless input message on a channel. A non-empty ReplyTo
// associates the input with a specific raised request (a control input, e.g.
// an approval verdict); it is a correlation field, not a routing key — every
// non-message input fans out to all Inbound subscribers, which match on
// ReplyTo themselves.
//
// Inbound 是通道上的无损输入消息。非空 ReplyTo 将输入关联到某个具体请求（控制
// 输入，如审批裁决）；它是关联字段而非路由键——每条非 message 输入扇出给全部
// Inbound 订阅者，由订阅者自行按 ReplyTo 匹配。
type Inbound struct {
	ReplyTo string      `json:"reply_to,omitempty"`
	Kind    InboundKind `json:"kind"`
	Content string      `json:"content,omitempty"`
	// Parts carries multimodal input (images/files) alongside the text.
	// Parts 携带与文本并列的多模态输入。
	Parts []model.ContentPart `json:"parts,omitempty"`
	Meta  map[string]any      `json:"meta,omitempty"`
	At    time.Time           `json:"at"`
}

// WrapInbound puts an Inbound into the envelope the channel carries and sets
// the routing fields the channel reads: the channel routes on its own ReplyTo
// (a reply fans out to waiting subscribers) and stamps At. It is the only way
// an injector should build an envelope, so the two levels of ReplyTo can never
// disagree.
//
// WrapInbound 把一个 Inbound 放进通道承载的信封，并填好通道读取的路由字段：通道按
// 它自己的 ReplyTo 路由（应答扇出给等待者）、盖 At。注入方只应用它构造信封，使两级
// ReplyTo 永远不会不一致。
func WrapInbound(in Inbound) channel.Inbound {
	return channel.Inbound{ReplyTo: in.ReplyTo, Broadcast: in.Kind != InboundMessage, Payload: in}
}

// UnwrapInbound takes the Inbound back out of an envelope. False means the
// injector did not use WrapInbound: a programming error the caller must
// surface, never skip.
//
// UnwrapInbound 从信封里取回 Inbound。false 表示注入方没有用 WrapInbound：这是
// 调用方必须显式处理的编程错误，绝不能跳过。
func UnwrapInbound(ev channel.Inbound) (Inbound, bool) {
	in, ok := ev.Payload.(Inbound)
	return in, ok
}

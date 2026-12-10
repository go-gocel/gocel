package input

import (
	"time"

	"github.com/go-gocel/gocel/model"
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

// Inbound is one lossless input message on a runtime.Channel. A non-empty
// ReplyTo associates the input with a specific raised request (a control
// input, e.g. an approval verdict); it is a correlation field, not a routing
// key — every non-message input fans out to all Inbound subscribers, which
// match on ReplyTo themselves.
//
// Inbound 是 runtime.Channel 上的无损输入消息。非空 ReplyTo 将输入关联到某
// 个具体请求（控制输入，如审批裁决）；它是关联字段而非路由键——每条非 message
// 输入扇出给全部 Inbound 订阅者，由订阅者自行按 ReplyTo 匹配。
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

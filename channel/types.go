package channel

import (
	"context"
	"errors"
	"iter"
	"time"
)

// ErrChannelClosed is returned after Close.
//
// ErrChannelClosed 在通道关闭后返回。
var ErrChannelClosed = errors.New("channel: closed")

// Event is one item on the output stream, expressed in the only terms the
// channel itself understands: its sequence number, whether a slow consumer may
// drop it, and an opaque payload the transport never inspects.
//
// The payload is opaque by design. The channel routes, replays, numbers and
// evicts; it does not know what a token, a notice or an approval verdict is, and
// it must not need to. Whoever publishes decides whether the event is droppable
// (advisory renderable output) or must be observed (a semantic boundary);
// whoever subscribes interprets the payload.
//
// Event 是输出流上的一个 item，只用通道自己理解的词汇表达：序号、慢消费者可否
// 丢弃、以及传输层永不解释的不透明载荷。
//
// 载荷不透明是设计决定：通道只负责路由、回放、编号与淘汰；它不知道 token、
// notice 或审批裁决是什么，也不需要知道。可丢弃性（建议性产出）由发布方声明，
// 载荷含义由订阅方解释。
type Event struct {
	// Seq is the monotonic sequence assigned by Publish. Consumers use it to
	// detect gaps: a large jump means the stream dropped under pressure.
	//
	// Seq 是 Publish 分配的单调序号。消费方据此检测缺口：跳跃即为压力下的丢弃。
	Seq uint64

	// Droppable marks advisory output that may be evicted from a slow
	// subscriber's buffer. Events that are not droppable are never evicted:
	// they are semantic boundaries a slow consumer must still observe.
	//
	// Droppable 标记建议性产出，可在慢消费者缓冲中被淘汰；非可丢弃事件永不
	// 被淘汰——它们是慢消费者仍须观察到的语义边界。
	Droppable bool

	// Payload is the publisher's own event value. The channel never reads it.
	// Payload 是发布方自己的事件值，通道从不读取它。
	Payload any
}

// SequenceCarrier is what Publish offers a payload that carries its own copy
// of the event's sequence number — for example a frame the consumer unwraps
// from the envelope. The channel stamps it in Publish, before the event
// enters the ring or any subscriber sees it: a post-publish write would race
// every reader the fanout already woke. Payloads without the interface are
// stamped on the envelope alone; the channel stays payload-opaque.
//
// SequenceCarrier 是 Publish 提供给「自带序号副本的载荷」的约定——例如消费方
// 从信封中解包的帧。通道在 Publish 内、事件进入回放环与任何订阅者看到它之前
// 盖章：发布之后再写会与扇出已唤醒的全部读者竞争。未实现该接口的载荷只在
// 信封上有序号；通道对载荷保持不透明。
type SequenceCarrier interface {
	// SetSeq receives the sequence number Publish assigned to the envelope.
	// SetSeq 接收 Publish 分配给信封的序号。
	SetSeq(uint64)
}

// Inbound is one lossless input item, expressed in the only terms the channel
// understands: the correlation field, the arrival time, whether it is a control
// input, and an opaque payload.
//
// Inbound 是无损输入的一个 item，只用通道理解的词汇表达：关联字段、到达时间、
// 是否为控制输入，以及不透明载荷。
type Inbound struct {
	// ReplyTo correlates a verdict with the request it answers. It is a
	// correlation field, not a routing key: the channel fans a control input
	// out to every input subscriber and each one matches on ReplyTo itself.
	//
	// ReplyTo 把裁决关联到它所回答的请求。它是关联字段而非路由键：通道把控制
	// 输入扇出给全部输入订阅者，各自按 ReplyTo 匹配。
	ReplyTo string

	// At is the arrival time, stamped by Send when zero.
	// At 是到达时间，为零时由 Send 盖章。
	At time.Time

	// Broadcast selects the delivery route. True means a control input (abort,
	// approval): it fans out immediately to Inbound subscribers. A non-empty
	// ReplyTo forces the fanout route as well, regardless of Broadcast. False
	// with an empty ReplyTo means a steering message: it enters the lossless
	// queue drained at step boundaries.
	//
	// Broadcast 选择投递路径。为真表示控制输入（abort、approval）：即刻扇出
	// 到 Inbound 订阅者。非空 ReplyTo 同样触发扇出路径，与 Broadcast 无关。
	// 为假且 ReplyTo 为空表示转向消息：进入无损队列，于 step 边界排空。
	Broadcast bool

	// Payload is the injector's own input value. The channel never reads it.
	// Payload 是注入方自己的输入值，通道从不读取它。
	Payload any
}

// Channel is the bidirectional endpoint contract of this package: the output
// stream an agent publishes to, and the lossless input stream a user or
// supervisor injects into. Both directions are served by ONE address-free
// endpoint — holding the handle IS subscribing or injecting; no method takes a
// subject or name.
//
// # 通道契约
//
// 通道是本包自己的双向端点契约：agent 发布的输出流，以及用户/监督者注入的
// 无损输入流。两个方向由同一个无寻址端点承担——持有把手即订阅/注入，没有任何
// 方法以主题或名称为参数。
//
//   - Advisory output, authoritative state. Publish never blocks and may evict
//     droppable events for slow subscribers; the stream is advisory.
//   - Lossless input. Send blocks (honoring ctx) rather than drop.
//   - 输出建议、输入无损。
type Channel interface {
	// Publish delivers one event (output send endpoint). It assigns Event.Seq,
	// never blocks, and reports whether the event was accepted (false after
	// Close).
	//
	// Publish 投递事件（输出发送端点）。分配 Seq、永不阻塞，返回是否被接受
	// （Close 后为 false）。
	Publish(ev *Event) bool

	// Events returns the output receive endpoint: a replay of what the buffer
	// still holds, then live events. Iteration ends only when ctx is canceled
	// or the channel is closed.
	//
	// Events 返回输出接收端点：先回放缓冲存量，再接实时。迭代仅因 ctx 取消
	// 或通道关闭而终止。
	Events(ctx context.Context) iter.Seq[*Event]

	// Send injects one input (input receive endpoint). Lossless: it blocks
	// while the steering queue is full and honors ctx. Returns
	// ErrChannelClosed after Close.
	//
	// Send 注入一条输入（输入接收端点）。无损：转向队列满时阻塞并尊重 ctx。
	// Close 后返回 ErrChannelClosed。
	Send(ctx context.Context, in Inbound) error

	// Drain pulls every queued steering input without blocking — the
	// consumer's step-boundary consumption point.
	//
	// Drain 非阻塞拉取全部排队转向输入——消费方的 step 边界消耗点。
	Drain() []Inbound

	// Inbound returns the control-input receive endpoint: a live subscription
	// receiving every control input as it is sent, without waiting for a step
	// boundary. Steering inputs stay on the queue and are not delivered here.
	//
	// Inbound 返回控制输入的接收端点：实时接收每条控制输入，无需等待 step
	// 边界。转向输入留在队列、不经此处投递。
	Inbound(ctx context.Context) iter.Seq[Inbound]

	// AwaitReply subscribes to control inputs and returns the first one whose
	// ReplyTo matches requestID, or an error when ctx ends or the channel
	// closes. Stateless: no pending registry, matching is purely on ReplyTo.
	//
	// AwaitReply 订阅控制输入，返回第一条 ReplyTo 匹配 requestID 的输入，或
	// ctx 结束/通道关闭时返回错误。无状态：不持有挂起登记表。
	AwaitReply(ctx context.Context, requestID string) (Inbound, error)

	// Seq returns the last published sequence number (replay watermark).
	// Seq 返回最近已发布序号（回放水位）。
	Seq() uint64

	// Close ends the channel: iterators drain and terminate, waiters wake with
	// ErrChannelClosed. Idempotent.
	// Close 关闭通道：迭代器排空后终止，等待者以 ErrChannelClosed 醒来。幂等。
	Close() error
}

// ChannelOption configures a channel.
// ChannelOption 配置通道。
type ChannelOption func(*pipe)

// WithRingSize bounds the replay ring and each subscriber buffer.
// WithRingSize 限定回放环与各订阅者缓冲的上界。
func WithRingSize(n int) ChannelOption { return func(c *pipe) { c.ringSize = n } }

// WithInputQueue bounds the lossless steering-input queue.
// WithInputQueue 限定无损转向输入队列的容量。
func WithInputQueue(n int) ChannelOption {
	return func(c *pipe) { c.steer = make(chan Inbound, n) }
}

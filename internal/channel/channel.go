package channel

import (
	"context"
	contract "github.com/go-gocel/gocel/contract"
	"iter"
	"sync"
	"time"

	"github.com/go-gocel/gocel/protocol"
)

const (
	defaultRingSize   = 1024 // replay ring + per-subscriber buffer bound
	defaultInputQueue = 64   // lossless steering queue
)

// ChannelOption configures a Channel.
// ChannelOption 配置通道。
type ChannelOption func(*Channel)

// WithRingSize bounds the replay ring and each subscriber buffer.
// WithRingSize 限定回放环与各订阅者缓冲的上界。
func WithRingSize(n int) ChannelOption { return func(c *Channel) { c.ringSize = n } }

// WithInputQueue bounds the lossless steering-input queue.
// WithInputQueue 限定无损转向输入队列的容量。
func WithInputQueue(n int) ChannelOption {
	return func(c *Channel) { c.steer = make(chan protocol.Inbound, n) }
}

// subscriber is one output consumer of the channel.
type subscriber struct {
	mu      sync.Mutex
	buf     []*protocol.Frame
	wake    chan struct{}
	dropped uint64
}

// inputSub is one control-input consumer of the channel.
type inputSub struct {
	mu   sync.Mutex
	buf  []protocol.Inbound
	wake chan struct{}
}

// Channel implements Channel.
// Channel 实现 Channel。
type Channel struct {
	mu       sync.Mutex
	closed   bool
	seq      uint64
	ring     []*protocol.Frame
	ringSize int
	subs     map[*subscriber]struct{}

	steer chan protocol.Inbound

	inMu   sync.Mutex
	inSub  map[*inputSub]struct{}
	inRing []protocol.Inbound

	closeCh   chan struct{}
	closeOnce sync.Once
}

var _ contract.Channel = (*Channel)(nil)

// NewMemory builds an empty channel.
// NewMemory 构建空通道。
func New(opts ...ChannelOption) *Channel {
	c := &Channel{
		ringSize: defaultRingSize,
		subs:     make(map[*subscriber]struct{}),
		inSub:    make(map[*inputSub]struct{}),
		closeCh:  make(chan struct{}),
	}
	c.steer = make(chan protocol.Inbound, defaultInputQueue)
	for _, opt := range opts {
		opt(c)
	}
	return c
}

// ── Output side ────────────────────────────────────────────────────────

// Publish stamps the next Seq, appends to the replay ring, and fans out to
// every subscriber without blocking. Returns false once the channel is
// closed.
//
// Publish 盖 Seq、写入回放环、向全部订阅者非阻塞扇出。关闭后返回 false。
func (c *Channel) Publish(ev *protocol.Frame) bool {
	if ev == nil {
		return false
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return false
	}
	c.seq++
	ev.Seq = c.seq
	c.ring = append(c.ring, ev)
	if len(c.ring) > c.ringSize {
		c.ring = c.ring[len(c.ring)-c.ringSize:]
	}
	for sub := range c.subs {
		deliver(sub, ev, c.ringSize)
	}
	c.mu.Unlock()
	return true
}

// deliver appends one event to a subscriber, evicting under pressure
// (droppable classes first, then oldest).
func deliver(sub *subscriber, ev *protocol.Frame, bound int) {
	sub.mu.Lock()
	defer sub.mu.Unlock()
	if len(sub.buf) >= bound {
		if !evictDroppable(sub) {
			sub.buf = sub.buf[1:]
		}
		sub.dropped++
	}
	sub.buf = append(sub.buf, ev)
	select {
	case sub.wake <- struct{}{}:
	default:
	}
}

// evictDroppable removes the oldest renderable output frame from the
// subscriber buffer, reporting whether anything was removed. Marker frames
// are never dropped: they are semantic boundaries a slow consumer must still
// observe to keep its UI structurally coherent. This predicate is the single
// source of truth for "stream vs terminal" — no type enumeration, just
// FrameKind.
//
// evictDroppable 从订阅者缓冲区移除最旧的可渲染产出帧，返回是否移除。标记帧
// 永不丢弃：它们是语义边界，慢消费者仍须观察到以保持 UI 结构一致。此谓词是
// 「流 vs 终态」的单一来源——不枚举类型，只判 FrameKind。
func evictDroppable(sub *subscriber) bool {
	for i, e := range sub.buf {
		if e.Kind == protocol.FrameOutput {
			sub.buf = append(sub.buf[:i], sub.buf[i+1:]...)
			return true
		}
	}
	return false
}

// Seq returns the last published sequence number.
// Seq 返回最近已发布序号。
func (c *Channel) Seq() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.seq
}

// Events returns the receive endpoint: replay of the ring, then live.
// Iteration ends on ctx cancellation or Close (after draining).
//
// Events 返回接收端点：先回放环内存量，再接实时；ctx 取消或 Close 后
// （排空存量）终止。
func (c *Channel) Events(ctx context.Context) iter.Seq[*protocol.Frame] {
	return func(yield func(*protocol.Frame) bool) {
		sub := c.addSubscriber()
		defer c.removeSubscriber(sub)
		for {
			sub.mu.Lock()
			if len(sub.buf) > 0 {
				ev := sub.buf[0]
				sub.buf = sub.buf[1:]
				sub.mu.Unlock()
				if !yield(ev) {
					return
				}
				continue
			}
			sub.mu.Unlock()

			select {
			case <-ctx.Done():
				drainRemaining(sub, yield)
				return
			case <-c.closeCh:
				sub.mu.Lock()
				rest := len(sub.buf)
				sub.mu.Unlock()
				if rest == 0 {
					return
				}
			case <-sub.wake:
				drainSignal(sub.wake)
			}
		}
	}
}

// drainRemaining yields any buffered events before the iterator ends so a
// canceled or closed context still delivers the terminal tail it raced with.
func drainRemaining(sub *subscriber, yield func(*protocol.Frame) bool) {
	sub.mu.Lock()
	buf := sub.buf
	sub.buf = nil
	sub.mu.Unlock()
	for _, ev := range buf {
		if !yield(ev) {
			return
		}
	}
}

// addSubscriber registers a consumer and seeds it with the ring replay.
func (c *Channel) addSubscriber() *subscriber {
	sub := &subscriber{wake: make(chan struct{}, 1)}
	c.mu.Lock()
	if !c.closed {
		sub.buf = append(sub.buf, c.ring...)
		c.subs[sub] = struct{}{}
	}
	c.mu.Unlock()
	return sub
}

func (c *Channel) removeSubscriber(sub *subscriber) {
	c.mu.Lock()
	delete(c.subs, sub)
	c.mu.Unlock()
}

func drainSignal(ch chan struct{}) {
	for {
		select {
		case <-ch:
		default:
			return
		}
	}
}

// ── Input side ─────────────────────────────────────────────────────────

// Send injects one message (lossless). Control inputs (non-message kinds)
// fan out immediately to Inbound subscribers; message inputs go to the
// steering queue and block while it is full. ReplyTo is a correlation field
// carried through unchanged — it does not route; subscribers match on it.
//
// Send 注入消息（无损）。控制输入（非 message 类）即刻扇出到 Inbound 订阅者；
// message 输入进转向队列、满时阻塞。ReplyTo 是透传的关联字段——不参与路由，
// 由订阅者自行匹配。
func (c *Channel) Send(ctx context.Context, in protocol.Inbound) error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return contract.ErrChannelClosed
	}
	c.mu.Unlock()

	if in.Kind == "" {
		in.Kind = protocol.InboundMessage
	}
	if in.At.IsZero() {
		in.At = time.Now()
	}
	// A non-empty ReplyTo marks a verdict answering a specific raised request,
	// so it is a control input even when Kind is left blank: it fans out
	// immediately to Inbound subscribers (the waiter matches on ReplyTo).
	// Other control kinds (abort, approval) fan out too; message inputs stay
	// on the lossless steering queue for step-boundary consumption.
	if in.ReplyTo != "" || in.Kind != protocol.InboundMessage {
		c.fanOutInbound(in)
		return nil
	}
	select {
	case c.steer <- in:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-c.closeCh:
		return contract.ErrChannelClosed
	}
}

// Drain pulls every queued steering input without blocking.
// Drain 非阻塞拉取全部排队转向输入。
func (c *Channel) Drain() []protocol.Inbound {
	var out []protocol.Inbound
	for {
		select {
		case in := <-c.steer:
			out = append(out, in)
		default:
			return out
		}
	}
}

// Inbound returns the control-input receive endpoint: a live subscription
// receiving every non-message input as it is sent.
//
// Inbound 返回控制输入接收端点：实时接收每条非 message 输入的订阅。
func (c *Channel) Inbound(ctx context.Context) iter.Seq[protocol.Inbound] {
	return func(yield func(protocol.Inbound) bool) {
		sub := c.addInputSub()
		defer c.removeInputSub(sub)
		for {
			sub.mu.Lock()
			if len(sub.buf) > 0 {
				in := sub.buf[0]
				sub.buf = sub.buf[1:]
				sub.mu.Unlock()
				if !yield(in) {
					return
				}
				continue
			}
			sub.mu.Unlock()

			select {
			case <-ctx.Done():
				// Drain buffered control inputs before ending so a delivered
				// abort is never lost to a concurrent cancellation (the same
				// guarantee Events gives its terminal tail).
				sub.mu.Lock()
				rest := sub.buf
				sub.buf = nil
				sub.mu.Unlock()
				for _, in := range rest {
					if !yield(in) {
						return
					}
				}
				return
			case <-c.closeCh:
				sub.mu.Lock()
				rest := len(sub.buf)
				sub.mu.Unlock()
				if rest == 0 {
					return
				}
			case <-sub.wake:
				drainSignal(sub.wake)
			}
		}
	}
}

// fanOutInbound delivers one control input to every input subscriber, and
// appends it to the control-input replay ring so a subscriber that arrives
// later still observes it. This closes the registration race: an abort sent
// immediately after a run starts must not be lost because the run's watcher
// had not yet subscribed. The ring is kept for the whole subscriber
// generation (see addInputSub/removeInputSub), so a HITL AwaitReply and the
// abort watcher can both see a pending verdict. Non-blocking per subscriber:
// the authoritative record of an abort is its effect on the run result.
//
// fanOutInbound 把一条控制输入投递给每个输入订阅者，并写入控制输入回放环，
// 使后到的订阅者仍能观察到它。这堵住了注册竞态：运行刚开始就发出的 abort
// 不会因运行的监听者尚未订阅而丢失。回放环在整个订阅者代内保留（见
// addInputSub/removeInputSub），使 HITL AwaitReply 与 abort watcher 都能看到
// 待决裁决。对各订阅者非阻塞：abort 的权威记录是其对运行结果的影响。
func (c *Channel) fanOutInbound(in protocol.Inbound) {
	c.inMu.Lock()
	if c.closed {
		c.inMu.Unlock()
		return
	}
	c.inRing = append(c.inRing, in)
	if len(c.inRing) > defaultRingSize {
		c.inRing = c.inRing[len(c.inRing)-defaultRingSize:]
	}
	subs := make([]*inputSub, 0, len(c.inSub))
	for s := range c.inSub {
		subs = append(subs, s)
	}
	c.inMu.Unlock()
	for _, s := range subs {
		s.mu.Lock()
		s.buf = append(s.buf, in)
		s.mu.Unlock()
		select {
		case s.wake <- struct{}{}:
		default:
		}
	}
}

func (c *Channel) addInputSub() *inputSub {
	sub := &inputSub{wake: make(chan struct{}, 1)}
	c.inMu.Lock()
	if !c.closed {
		// Seed with the control-input replay so a late subscriber (a HITL
		// AwaitReply, or a run watcher registered just after the run started)
		// still sees an input already sent. The ring is NOT cleared here:
		// several subscribers share one generation (the run watcher plus an
		// AwaitReply), and clearing on the first arrival would let it steal a
		// pending verdict from the others — the very race this ring exists to
		// close. Clearing happens when the generation ends (see removeInputSub).
		//
		// 用控制输入回放播种，使晚到的订阅者（HITL AwaitReply，或运行刚开始才
		// 注册的 watcher）仍能看到已发出的输入。此处不清空回放环：多个订阅者
		// 同属一代（运行 watcher 与 AwaitReply），首个到达者若清空便会把待决
		// 裁决从其他订阅者那里抢走——正是本回放环要堵住的竞态。清空发生在一代
		// 结束时（见 removeInputSub）。
		sub.buf = append(sub.buf, c.inRing...)
		c.inSub[sub] = struct{}{}
	}
	c.inMu.Unlock()
	return sub
}

func (c *Channel) removeInputSub(sub *inputSub) {
	c.inMu.Lock()
	delete(c.inSub, sub)
	// A control-input generation ends when its last subscriber leaves: only
	// then is the replay ring cleared, so pending inputs cannot leak into a
	// later run on the same long-lived channel while still being visible to
	// every subscriber of the current generation.
	//
	// 控制输入的一代在最后一个订阅者离开时结束：此时才清空回放环，使待决输入
	// 不会泄漏进同一常驻通道的后续运行，同时对本代每个订阅者都可见。
	if len(c.inSub) == 0 {
		c.inRing = nil
	}
	c.inMu.Unlock()
}

// AwaitReply subscribes to control inputs and returns the first whose
// ReplyTo matches requestID. It is stateless: no pending registry is held,
// matching is purely on the ReplyTo correlation field. Returns an error when
// ctx ends or the channel closes.
//
// AwaitReply 订阅控制输入，返回第一条 ReplyTo 匹配 requestID 的输入。无状态：
// 不持有挂起登记表，匹配纯粹基于 ReplyTo 关联字段。ctx 结束或通道关闭时返回错误。
func (c *Channel) AwaitReply(ctx context.Context, requestID string) (protocol.Inbound, error) {
	for in := range c.Inbound(ctx) {
		if in.ReplyTo == requestID {
			return in, nil
		}
	}
	// Iteration ended: distinguish cancellation from closure for the caller.
	select {
	case <-c.closeCh:
		return protocol.Inbound{}, contract.ErrChannelClosed
	case <-ctx.Done():
		return protocol.Inbound{}, ctx.Err()
	}
}

// Close terminates the channel: iterators drain and end, waiters wake with
// ErrChannelClosed. Idempotent.
//
// Close 终止通道：迭代器排空后结束，等待者以 ErrChannelClosed 醒来。幂等。
func (c *Channel) Close() error {
	c.mu.Lock()
	c.closed = true
	c.mu.Unlock()
	c.closeOnce.Do(func() { close(c.closeCh) })
	return nil
}

// ── Endpoint composition ───────────────────────────────────────────────

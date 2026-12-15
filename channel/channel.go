package channel

import (
	"context"
	"iter"
	"sync"
)

const (
	defaultRingSize   = 1024 // replay ring + per-subscriber buffer bound
	defaultInputQueue = 64   // lossless steering queue
)

// subscriber is one output consumer of the channel.
type subscriber struct {
	mu      sync.Mutex
	buf     []*Event
	wake    chan struct{}
	dropped uint64
}

// inputSub is one control-input consumer of the channel.
type inputSub struct {
	mu   sync.Mutex
	buf  []Inbound
	wake chan struct{}
}

// pipe is the Channel implementation: one pipe carrying both directions, an
// output stream that fans out and may drop, an input stream that never does.
//
// pipe 是 Channel 的实现：一根承载两个方向的管道——可扇出、可丢弃的输出流，
// 与永不丢弃的输入流。
type pipe struct {
	mu       sync.Mutex
	closed   bool
	seq      uint64
	ring     []*Event
	ringSize int
	subs     map[*subscriber]struct{}

	steer chan Inbound

	inMu   sync.Mutex
	inSub  map[*inputSub]struct{}
	inRing []Inbound

	closeCh   chan struct{}
	closeOnce sync.Once
}

var _ Channel = (*pipe)(nil)

// New builds an empty channel.
// New 构建空通道。
func New(opts ...ChannelOption) Channel {
	c := &pipe{
		ringSize: defaultRingSize,
		subs:     make(map[*subscriber]struct{}),
		inSub:    make(map[*inputSub]struct{}),
		closeCh:  make(chan struct{}),
	}
	c.steer = make(chan Inbound, defaultInputQueue)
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
func (c *pipe) Publish(ev *Event) bool {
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
	if carrier, ok := ev.Payload.(SequenceCarrier); ok {
		carrier.SetSeq(ev.Seq)
	}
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
// (droppable events first, then oldest).
func deliver(sub *subscriber, ev *Event, bound int) {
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

// evictDroppable removes the oldest droppable event from the subscriber
// buffer, reporting whether anything was removed. Non-droppable events are
// never evicted: they are semantic boundaries a slow consumer must still
// observe to keep its UI structurally coherent. Droppability is declared by
// the publisher on Event.Droppable — the channel holds no vocabulary for
// "stream vs terminal" and does not enumerate event types.
//
// evictDroppable 从订阅者缓冲区移除最旧的可丢弃事件，返回是否移除。非可丢弃事件
// 永不淘汰：它们是语义边界，慢消费者仍须观察到以保持 UI 结构一致。可丢弃性由
// 发布方在 Event.Droppable 上声明——通道不持有「流 vs 终态」词汇，也不枚举事件类型。
func evictDroppable(sub *subscriber) bool {
	for i, e := range sub.buf {
		if e.Droppable {
			sub.buf = append(sub.buf[:i], sub.buf[i+1:]...)
			return true
		}
	}
	return false
}

// Seq returns the last published sequence number.
// Seq 返回最近已发布序号。
func (c *pipe) Seq() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.seq
}

// Events returns the receive endpoint: replay of the ring, then live.
// Iteration ends on ctx cancellation or Close (after draining).
//
// Events 返回接收端点：先回放环内存量，再接实时；ctx 取消或 Close 后
// （排空存量）终止。
func (c *pipe) Events(ctx context.Context) iter.Seq[*Event] {
	return func(yield func(*Event) bool) {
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
func drainRemaining(sub *subscriber, yield func(*Event) bool) {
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
func (c *pipe) addSubscriber() *subscriber {
	sub := &subscriber{wake: make(chan struct{}, 1)}
	c.mu.Lock()
	if !c.closed {
		sub.buf = append(sub.buf, c.ring...)
		c.subs[sub] = struct{}{}
	}
	c.mu.Unlock()
	return sub
}

func (c *pipe) removeSubscriber(sub *subscriber) {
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

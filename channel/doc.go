// Package channel owns the address-free bidirectional message channel: the one
// exit an agent's output leaves through, and the one entry user or supervisor
// input arrives through.
//
// # 包 channel 拥有无寻址的双向消息通道：agent 输出唯一的出口，用户/监督者输入唯一的入口。
//
// # What it is in the project / 在项目中的位置
//
// A run produces a single stream of events; a session receives a single stream
// of inputs. This package is the transport for both, and the only place either
// direction is buffered, numbered, replayed, dropped or correlated. Everything
// above it only decides WHICH event to publish or WHICH input to inject; it
// never owns the plumbing.
//
// Two directions, two guarantees:
//
//   - Output is advisory. Publish never blocks and may evict events marked
//     Droppable for a slow subscriber; every event carries a monotonic Seq so a
//     consumer can detect the gap and resync from authoritative state.
//   - Input is lossless. Send blocks (honoring ctx) rather than drop. Steering
//     inputs queue for step-boundary consumption; control inputs fan out at once
//     so a watcher can act without waiting for a boundary.
//
// 一次运行产生一条事件流，一个会话接收一条输入流。本包是这两个方向的传输层，
// 也是唯一缓存、编号、回放、丢弃与关联它们的地方。上层只决定「发布哪个事件」或
// 「注入哪条输入」，不拥有管道。
//
// 两个方向、两条保证：
//
//   - 输出是建议性的：Publish 永不阻塞，可对慢消费者淘汰标记为 Droppable 的事件；
//     每个事件带单调 Seq，消费方据此检测缺口并从权威状态对账。
//   - 输入是无损的：Send 宁阻塞不丢弃（尊重 ctx）。转向输入排队等 step 边界消费；
//     控制输入即刻扇出，使监听者无需等待边界即可行动。
//
// # Who uses it / 谁在用
//
//   - runtime emit (Ports.Emit) → Publish: the single event exit.
//
//   - stream consumers (turn loop, hook dispatch, host clients) → Events:
//     replay of the ring, then live.
//
//   - agent/host input → Send: steering messages, abort, approval verdicts.
//
//   - the run loop → Drain: step-boundary steering consumption.
//
//   - human-in-the-loop gates and host callbacks → AwaitReply; any watcher that
//     must react to an abort immediately → Inbound.
//
//   - 运行期发射（Ports.Emit）→ Publish：唯一事件出口。
//
//   - 流消费方（turn 循环、钩子派发、宿主客户端）→ Events：先回放、再接实时。
//
//   - agent/宿主输入 → Send：转向消息、abort、审批裁决。
//
//   - 运行循环 → Drain：step 边界消费转向输入。
//
//   - 人工介入闸门与宿主回调 → AwaitReply；需即时响应 abort 的监听者 → Inbound。
//
// # Open surface / 开放能力
//
//   - Channel: the endpoint contract — Publish, Events, Send, Drain, Inbound,
//     AwaitReply, Seq, Close.
//
//   - New(opts ...ChannelOption): builds a channel; WithRingSize bounds the
//     replay ring and each subscriber buffer, WithInputQueue bounds the steering
//     queue.
//
//   - Event{Seq, Droppable, Payload}, Inbound{ReplyTo, At, Broadcast, Payload}:
//     the vocabulary the transport understands. Payload is opaque `any` — the
//     channel never inspects it, so no event or input type is owned here.
//
//   - ErrChannelClosed: the sentinel every post-Close call reports, so callers
//     match it without importing an implementation package.
//
//   - Channel：端点契约——Publish、Events、Send、Drain、Inbound、AwaitReply、
//     Seq、Close。
//
//   - New(opts ...ChannelOption)：构建通道；WithRingSize 限定回放环与各订阅者
//     缓冲上界，WithInputQueue 限定转向队列容量。
//
//   - Event{Seq, Droppable, Payload}、Inbound{ReplyTo, At, Broadcast, Payload}：
//     传输层理解的词汇。Payload 是不透明 any——通道从不解释它，因此本包不拥有
//     任何事件/输入类型。
//
//   - ErrChannelClosed：Close 之后所有调用的哨兵错误，调用方无需导入实现包即可
//     判定。
//
// # How to use it / 怎么用
//
// Build once, hand the Channel handle to both sides — holding the handle IS
// subscribing or injecting; there is no addressing.
//
// 构建一次，把 Channel 把手交给两侧——持有把手即订阅/注入，没有寻址。
//
//	ch := channel.New(channel.WithRingSize(256))
//	defer ch.Close()
//
// Publish: stamp and fan out. The publisher declares droppability because it,
// not the channel, knows whether losing the event is acceptable.
//
// 发布：编号并扇出。可丢弃性由发布方声明——它才知道丢失该事件是否可接受。
//
//	ch.Publish(&channel.Event{Droppable: true, Payload: tokenFrame})
//	ch.Publish(&channel.Event{Payload: boundaryFrame}) // never evicted
//
// Subscribe: replay then live; a gap in Seq means the stream dropped under
// pressure, so resync from authoritative state instead of waiting for it.
//
// 订阅：先回放、再接实时；Seq 出现跳跃说明流在压力下丢弃过，应从权威状态对账，
// 而不是等它补发。
//
//	for ev := range ch.Events(ctx) {
//		frame, _ := ev.Payload.(*protocol.Frame) // payload is the publisher's own value
//		render(frame)
//	}
//
// Inject steering input: lossless, consumed at the next step boundary, where
// the run calls Drain.
//
// 注入转向输入：无损，于下个 step 边界被消费，运行时调用 Drain 取走。
//
//	ch.Send(ctx, channel.Inbound{Payload: message}) // steering
//	atBoundary := ch.Drain()
//
// Raise a request and wait for its verdict: the reply is matched on ReplyTo, so
// publish an event carrying the same id, then block.
//
// 发起请求并等待裁决：回复按 ReplyTo 匹配——先发布携带同一 id 的事件，再阻塞。
//
//	ch.Publish(&channel.Event{Payload: interruptFrameWith(requestID)})
//	in, err := ch.AwaitReply(ctx, requestID) // in.Payload carries the verdict
//
// Answer it from the other side (Broadcast is implied by a non-empty ReplyTo):
//
// 从另一侧回答（非空 ReplyTo 即隐含控制输入）：
//
//	ch.Send(ctx, channel.Inbound{ReplyTo: requestID, Payload: verdict})
//
// React to aborts as they happen, without waiting for a step boundary:
//
// 即时响应 abort，无需等待 step 边界：
//
//	for in := range ch.Inbound(ctx) {
//		if isAbort(in.Payload) { stop() }
//	}
//
// Both iterators end when ctx is canceled or the channel is closed, and they
// drain what they still hold first, so a terminal event is never lost to a
// concurrent shutdown.
//
// 两个迭代器都在 ctx 取消或通道关闭时结束，且先排空存量，故终态事件不会因并发
// 关闭而丢失。
//
// # Boundaries / 边界
//
// Layer: L0 (foundation). Module: transport — it carries events and inputs, it
// does not interpret them.
//
// May depend on: the standard library only.
//
// Must not: import any gocel package (this package sits below all of them);
// inspect or type-assert a payload; own an event/input vocabulary; register
// itself anywhere.
//
// 层：L0（基础设施）。模块：传输——它搬运事件与输入，不解释它们。
//
// 允许依赖：仅标准库。
//
// 禁止：import 任何 gocel 包（本包位于其下）；解释或断言载荷；拥有事件/输入
// 词汇；自行注册到任何地方。
//
// Status: implemented. Wire format and semantics verified by the package tests.
//
// 状态：已实现。语义由本包测试验证。
package channel

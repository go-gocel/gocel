package contract

import (
	"context"
	"errors"
	"iter"

	"github.com/go-gocel/gocel/protocol"
)

// Channel sentinel errors — defined beside the contract so consumers can
// match them without importing the mechanism package.
//
// 通道哨兵错误——与契约同处，消费方无需导入机制包即可判定。
var (
	// ErrChannelClosed is returned after Close.
	ErrChannelClosed = errors.New("channel: closed")
)

// Channel is the standardized bidirectional message channel carried by the
// harness: every event an agent produces leaves through Publish, and every
// message a user (or supervisor) injects arrives through Send. Both directions
// are served by ONE address-free endpoint contract:
//
//   - No addressing. There is no method that takes a subject/name — holding
//     the handle IS subscribing or injecting. Consumers that do not hold the
//     channel structurally cannot see its traffic.
//   - Advisory output, authoritative state. Publish never blocks and may
//     drop for slow subscribers (events carry a monotonic Seq so consumers
//     detect gaps); the truth to resync against is the run's returned
//     Result/RunInfo and the session log.
//   - Lossless input. Send blocks (honor ctx) rather than drop. Message
//     inputs go to the steering queue consumed at step boundaries; control
//     inputs (abort, approval) fan out immediately to Inbound subscribers.
//
// 通道是标准化的双向消息通道：agent 产生的每条事件经 Publish 离开，用户/
// 监督者注入的每条消息经 Send 进入。两个方向由同一个「无寻址」端点契约承担：
//
//   - 无寻址：没有任何方法以主题/名称为参数——持有把手即订阅/注入。
//   - 输出建议、状态权威：Publish 永不阻塞、可对慢消费者丢弃（事件带单调
//     Seq 供检测缺口）；对账权威 = 运行返回值 + session log。
//   - 输入无损：Send 宁阻塞不丢弃。message 输入进转向队列、于 step 边界消费；
//     控制输入（abort/approval）即刻扇出到 Inbound 订阅者。
type Channel interface {
	// Publish delivers one event to the channel (output send endpoint). It
	// assigns Event.Seq, never blocks, and reports whether the event was
	// accepted (false after Close).
	//
	// Publish 投递事件（输出发送端点）。分配 Seq、永不阻塞，返回是否被
	// 接受（Close 后为 false）。
	Publish(ev *protocol.Frame) bool

	// Events returns the output receive endpoint: a replay of what the
	// buffer still holds, then live events. The iteration ends only when ctx
	// is canceled or the channel is Closed — a run's completion is signalled
	// by stream closure (see runner), not by a data frame.
	//
	// Events 返回输出接收端点：先回放缓冲存量，再接实时。迭代仅因 ctx
	// 取消或 Close 终止——一次运行的完成由流关闭（见 runner）表达，而非数据帧。
	Events(ctx context.Context) iter.Seq[*protocol.Frame]

	// Send injects one input message (input receive endpoint). Lossless:
	// it blocks while the steering queue is full and honors ctx. Returns
	// ErrChannelClosed after Close.
	//
	// Delivery is routed by kind: a message (the default) goes to the
	// steering queue drained at step boundaries; control kinds (abort,
	// approval) and ReplyTo-bearing verdicts fan out immediately to Inbound
	// subscribers so a watcher can act without waiting for a boundary.
	//
	// Send 注入一条输入消息（输入接收端点）。无损：转向队列满时阻塞并
	// 尊重 ctx。Close 后返回 ErrChannelClosed。
	//
	// 投递按种类路由：message（默认）进转向队列、于 step 边界排空；控制类
	// （abort/approval）及带 ReplyTo 的裁决即刻扇出到 Inbound 订阅者，令监听
	// 者无需等待边界即可行动。
	Send(ctx context.Context, in protocol.Inbound) error

	// Drain pulls every queued steering input without blocking — the
	// engine's step-boundary consumption point.
	//
	// Drain 非阻塞拉取全部排队转向输入——引擎的 step 边界消耗点。
	Drain() []protocol.Inbound

	// Inbound returns the input receive endpoint for control inputs: a live
	// subscription that receives every non-message input (abort, approval,
	// and ReplyTo-bearing verdicts) as it is sent, without waiting for a step
	// boundary. It is the input-side mirror of Events and exists so a run
	// lifecycle (a runner watcher) can react to an abort immediately. Message
	// inputs stay on the steering queue and are not delivered here. The
	// iteration ends only when ctx is canceled or the channel is Closed.
	//
	// Inbound 返回控制输入的接收端点：一个实时订阅，每当非 message 输入
	// （abort/approval/带 ReplyTo 的裁决）被 Send 时即刻收到，无需等待 step
	// 边界。它是 Events 的输入侧镜像，令运行生命周期（runner 监听者）能立即
	// 响应 abort。message 输入仍留在转向队列、不经此处投递。迭代仅因 ctx 取消
	// 或 Close 终止。
	Inbound(ctx context.Context) iter.Seq[protocol.Inbound]

	// AwaitReply subscribes to control inputs and returns the first one whose
	// ReplyTo matches requestID, or an error when ctx ends or the channel
	// closes. It is the input-side waiting primitive for a human-in-the-loop
	// request: the caller publishes an interrupt event carrying requestID,
	// then blocks here until a verdict arrives via Send with ReplyTo set.
	// Stateless — it holds no pending registry; matching is purely on the
	// ReplyTo correlation field.
	//
	// AwaitReply 订阅控制输入，返回第一条 ReplyTo 匹配 requestID 的输入，
	// 或 ctx 结束/通道关闭时返回错误。它是人工介入请求的输入侧等待原语：
	// 调用方发布携带 requestID 的中断事件后在此阻塞，直至 Send 以 ReplyTo
	// 回送的裁决到达。无状态——不持有挂起登记表，匹配纯粹基于 ReplyTo 关联字段。
	AwaitReply(ctx context.Context, requestID string) (protocol.Inbound, error)

	// Seq returns the last published sequence number (replay watermark).
	// Seq 返回最近已发布序号（回放水位）。
	Seq() uint64

	// Close ends the channel: iterators terminate, waiters wake with
	// ErrChannelClosed. Idempotent.
	// Close 关闭通道：迭代终止、等待者以 ErrChannelClosed 醒来。幂等。
	Close() error
}

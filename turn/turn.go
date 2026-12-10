package turn

import (
	"context"
	"github.com/go-gocel/gocel/event"
	"github.com/go-gocel/gocel/loop/conversation"
	"github.com/go-gocel/gocel/loop/react"
	"github.com/go-gocel/gocel/model"
	"github.com/go-gocel/gocel/session"
	"iter"
)

// Driver is the assembled agent this turn drives, narrowed to what a turn
// needs. A face hands in its real agent; a test hands in a fake.
//
// Driver 是本轮驱动的已装配 agent，收窄到一轮所需。协议面传入真实 agent，测试传入
// fake。
type Driver interface {
	// Events streams the run's frames. The sequence replays the channel's whole
	// buffer, so the caller passes a watermark to skip earlier turns.
	//
	// Events 流式投递本轮运行的帧。序列会回放通道整个缓冲，故调用方传入水位以跳过
	// 往轮。
	Events(ctx context.Context) iter.Seq[*event.Frame]
	// Seq is the current frame sequence number, read before the run starts.
	// Seq 是当前帧序号，在运行开始前读取。
	Seq() uint64
	// TurnInput builds the agent input for a user message.
	// TurnInput 为用户消息构建 agent 输入。
	TurnInput(text string) react.AgentInput
}

// Runner runs one turn over a conversation. The assembled agent exposes this
// on its root, so a face passes that root rather than the agent wrapper.
//
// Runner 在会话上运行一轮。已装配 agent 在其根上暴露它，故协议面传入该根而非
// agent 包装器。
type Runner interface {
	RunTurn(ctx context.Context, conv conversation.Conversation, input react.AgentInput) (*session.Result, error)
}

// Outcome is how a turn ended, as data. It carries no protocol vocabulary, so
// each face renders it its own way.
//
// Outcome 是一轮如何结束，以数据表达。它不含协议词汇，故各协议面按自身方式渲染。
type Outcome struct {
	// Reason is the kernel's stop reason ("finished", "max_steps", ...).
	// Reason 是内核的停止原因（"end_turn"、"max_steps" 等）。
	Reason string
	// Content is the run's final assistant text.
	// Content 是本轮最终的 assistant 文本。
	Content string
	// Err is the failure, empty on success.
	// Err 是失败原因，成功时为空。
	Err string
	// Usage is the provider's measured token report for the whole run, or nil
	// when no provider reported one. It is carried because it is the only
	// measurement of what a turn cost, and the number is in hand here and
	// nowhere later: dropping it would force every reader to re-derive cost
	// from the transcript, which is a guess where a measurement exists.
	//
	// Usage 是提供方为整轮实测的 token 报告，无提供方上报时为 nil。它被携带，因为它是
	// 一轮耗费几何的唯一测量，而这个数字在此处到手、此后再无别处：丢弃它等于迫使每个
	// 读取者从轨迹重新推导耗费，那是有了实测却去做猜测。
	Usage *model.TokenUsage
}

// Sink receives one frame of the run, in order. It runs on this package's
// goroutine, so it must not block indefinitely; a face that fans out to slow
// clients queues behind it rather than stalling the run.
//
// Sink 按序接收本轮的一帧。它在本包的 goroutine 上运行，故不得无限阻塞；向慢客户端
// 分发的协议面应在它之后排队，而不是拖住运行。
type Sink func(event.Frame)

// Run drives one turn: it forwards every frame produced after start to sink and
// returns the outcome. The conversation belongs to the caller and is passed
// straight through, so consecutive turns may reuse it.
//
// Run 驱动一轮：把 start 之后产生的每一帧转发给 sink 并返回结果。会话归调用方所有
// 并被直接转交，故相邻轮次可复用同一会话。
func Run(ctx context.Context, d Driver, r Runner, conv conversation.Conversation, text string, start uint64, sink Sink) Outcome {
	// The frame stream ends only when its context is canceled or the agent's
	// channel closes, so this turn derives its own context: waiting for the
	// caller to cancel would deadlock, because the caller is blocked here.
	//
	// 帧流只在其上下文被取消或 agent 通道关闭时结束，故本轮派生自己的上下文：等调用方
	// 取消会死锁，因为调用方正阻塞在这里。
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	done := make(chan struct{})
	go func() {
		defer close(done)
		for f := range d.Events(runCtx) {
			// The channel replays its whole buffer to a new subscriber, so the
			// first frames are earlier turns' history. Only frames past the
			// watermark belong to this turn.
			//
			// 通道会向新订阅者回放整个缓冲，故最先的帧是往轮历史。只有越过水位的帧
			// 属于本轮。
			if f == nil || f.Seq <= start {
				continue
			}
			sink(*f)
		}
	}()

	res, err := r.RunTurn(runCtx, conv, d.TurnInput(text))
	// The run is over, so no more frames will arrive: end the iteration instead
	// of waiting for a producer that has already stopped.
	//
	// 运行已结束，不会再有帧抵达：结束迭代，而不是等待一个已停下的生产者。
	cancel()
	<-done

	return outcomeOf(res, err)
}

// outcomeOf folds the run's result and error into one value, preferring the
// explicit error when both are present: a run that returned an error did not
// end normally, whatever its result claims.
//
// outcomeOf 把运行结果与错误折叠为一个值；两者都在时以显式错误为准：返回错误的运行
// 没有正常结束，无论其结果声称什么。
func outcomeOf(res *session.Result, err error) Outcome {
	var out Outcome
	if res != nil {
		out.Reason = res.Reason.String()
		out.Content = res.Content
		out.Usage = res.TokenUsage
		if res.Err != nil {
			out.Err = res.Err.Error()
		}
	}
	if err != nil {
		out.Err = err.Error()
	}
	return out
}

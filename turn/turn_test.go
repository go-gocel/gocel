package turn_test

import (
	"context"
	"github.com/go-gocel/gocel/event"
	"github.com/go-gocel/gocel/loop/conversation"
	"github.com/go-gocel/gocel/loop/react"
	"github.com/go-gocel/gocel/model"
	"github.com/go-gocel/gocel/session"
	"iter"
	"testing"

	"github.com/go-gocel/gocel/turn"
)

// fakeDriver is a Driver whose frames are fixed, so the test can assert exactly
// which of them reach the sink. It holds no agent and starts no run.
//
// fakeDriver 是帧固定的 Driver，使测试能断言哪些帧抵达 sink。它不持有 agent，也不
// 启动运行。
type fakeDriver struct {
	frames []event.Frame
	result *session.Result
	err    error
}

func (d *fakeDriver) Events(context.Context) iter.Seq[*event.Frame] {
	return func(yield func(*event.Frame) bool) {
		for i := range d.frames {
			if !yield(&d.frames[i]) {
				return
			}
		}
	}
}

func (d *fakeDriver) Seq() uint64 { return 0 }

func (d *fakeDriver) TurnInput(text string) react.AgentInput {
	return react.AgentInput{Messages: []*model.Message{model.NewUserMessage(text)}}
}

func (d *fakeDriver) RunTurn(context.Context, conversation.Conversation, react.AgentInput) (*session.Result, error) {
	return d.result, d.err
}

// TestRunSkipsFramesAtOrBelowWatermark is the reason this package exists: the
// channel replays its whole buffer to a new subscriber, so a turn must forward
// only frames past the watermark it took before starting. Forwarding the replay
// would make a client re-render earlier turns as if they were happening now.
//
// TestRunSkipsFramesAtOrBelowWatermark 是本包存在的理由：通道会向新订阅者回放整个
// 缓冲，故一轮只应转发它在启动前所取水位之后的帧。转发回放会让客户端把往轮重新渲染
// 成正在发生。
func TestRunSkipsFramesAtOrBelowWatermark(t *testing.T) {
	frames := []event.Frame{{Seq: 1}, {Seq: 2}, {Seq: 3}, {Seq: 4}}
	d := &fakeDriver{frames: frames, result: &session.Result{Reason: session.TerminateFinished}}

	var got []uint64
	turn.Run(context.Background(), d, d, nil, "hi", 2, func(f event.Frame) {
		got = append(got, f.Seq)
	})

	if len(got) != 2 || got[0] != 3 || got[1] != 4 {
		t.Fatalf("frames after watermark 2: want [3 4], got %v", got)
	}
}

// TestRunReportsOutcomeFromResult pins the fold from result to Outcome: reason
// and content come from the result, and a result-level error is surfaced.
//
// TestRunReportsOutcomeFromResult 固定从 result 到 Outcome 的折叠：原因与内容来自
// result，result 上的错误被暴露。
func TestRunReportsOutcomeFromResult(t *testing.T) {
	d := &fakeDriver{result: &session.Result{Reason: session.TerminateFinished, Content: "done"}}

	out := turn.Run(context.Background(), d, d, nil, "hi", 0, func(event.Frame) {})

	if out.Reason != session.TerminateFinished.String() {
		t.Fatalf("reason: want %q, got %q", session.TerminateFinished.String(), out.Reason)
	}
	if out.Content != "done" {
		t.Fatalf("content: want %q, got %q", "done", out.Content)
	}
	if out.Err != "" {
		t.Fatalf("err: want empty, got %q", out.Err)
	}
}

// TestRunPrefersExplicitErrorOverResult checks the fold's precedence: a run that
// returned an error did not end normally, so its error must win over whatever
// result it also produced. Silently dropping one of the two would hide the
// failure that actually stopped the turn.
//
// TestRunPrefersExplicitErrorOverResult 检查折叠的优先级：返回错误的运行没有正常结束，
// 故其错误必须胜过它同时产生的结果。静默丢弃两者之一会掩盖真正中止本轮的那个失败。
func TestRunPrefersExplicitErrorOverResult(t *testing.T) {
	d := &fakeDriver{result: &session.Result{Reason: session.TerminateFinished}, err: errStub{}}

	out := turn.Run(context.Background(), d, d, nil, "hi", 0, func(event.Frame) {})

	if out.Err != "boom" {
		t.Fatalf("err: want %q, got %q", "boom", out.Err)
	}
}

// errStub is a fixed error, so the test need not import errors for one value.
// errStub 是固定错误，使测试不必为一个值引入 errors 包。
type errStub struct{}

func (errStub) Error() string { return "boom" }

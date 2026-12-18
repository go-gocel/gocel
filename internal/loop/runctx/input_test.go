package runctx

import (
	"context"
	"errors"
	"github.com/go-gocel/gocel/event"
	"github.com/go-gocel/gocel/hitl"
	"github.com/go-gocel/gocel/internal/loop/state"
	"testing"

	"github.com/go-gocel/gocel/channel"
)

// observed captures what the "human" saw while the run awaited input.
type observed struct {
	phase     Phase
	pending   bool
	requestID string
}

// TestRequestInputRecordsPendingAndFlipsPhase pins HITL as a run STATE: while
// the run waits for a human, Phase() is awaiting-input and the pending request
// is recorded authoritatively in the State port (not only on a droppable
// frame); once the reply arrives the run is running again and the record is
// gone.
//
// TestRequestInputRecordsPendingAndFlipsPhase 把 HITL 钉为运行状态：运行时等待
// 人类期间 Phase() 为 awaiting-input，待决请求权威记录在 State 端口（而非仅在可丢
// 帧上）；应答到达后运行回到 running，记录已清。
func TestRequestInputRecordsPendingAndFlipsPhase(t *testing.T) {
	st := state.NewStateManager()
	ch := channel.New()
	env := NewRunContext(Params{SessionID: "s", Invocation: "inv", RunPath: "agent", State: st, Channel: ch},
		WithInputResolver(hitl.InProcessInputResolver()))

	if got := env.Phase(); got != PhaseRunning {
		t.Fatalf("initial phase = %q, want running", got)
	}

	seen := make(chan observed, 1)
	go func() {
		for ev := range ch.Events(context.Background()) {
			fr, ok := ev.Payload.(*event.Frame)
			if !ok {
				continue
			}
			if fr.Kind != event.FrameMark || fr.Mark != event.MarkInterrupt {
				continue
			}
			_, pending := st.Get(event.PendingInputStateKey(fr.RequestID))
			seen <- observed{phase: env.Phase(), pending: pending, requestID: fr.RequestID}
			_ = ch.Send(context.Background(), event.WrapInbound(event.Inbound{
				ReplyTo: fr.RequestID,
				Kind:    event.InboundApproval,
				Content: "approve",
			}))
			return
		}
	}()

	in, err := env.RequestInput(context.Background(), event.PendingInput{
		Kind:   "approval",
		Prompt: "approve tool call",
	})
	if err != nil {
		t.Fatalf("RequestInput: %v", err)
	}
	if in.Content != "approve" {
		t.Fatalf("input content = %q, want approve", in.Content)
	}

	obs := <-seen
	if obs.phase != PhaseAwaitingInput {
		t.Fatalf("phase while waiting = %q, want awaiting-input", obs.phase)
	}
	if !obs.pending {
		t.Fatal("pending request was not recorded authoritatively during the wait")
	}
	if got := env.Phase(); got != PhaseRunning {
		t.Fatalf("phase after reply = %q, want running", got)
	}
	if _, ok := st.Get(event.PendingInputStateKey(obs.requestID)); ok {
		t.Fatal("pending record must be cleared once the reply arrives")
	}
}

// TestRequestInputExposesPendingOnContext pins that a caller holding the run
// context — the session's Run handle — can read the request the run is parked
// on, so it can answer it. It is the in-process handle of the authoritative
// State record.
//
// TestRequestInputExposesPendingOnContext 钉住：持有运行上下文的调用方——会话的
// Run 句柄——能读到运行停驻于其上的请求，从而作答。它是权威 State 记录的进程内
// 句柄。
func TestRequestInputExposesPendingOnContext(t *testing.T) {
	st := state.NewStateManager()
	ch := channel.New()
	env := NewRunContext(Params{SessionID: "s", Invocation: "inv", RunPath: "agent", State: st, Channel: ch},
		WithInputResolver(hitl.InProcessInputResolver()))

	if _, ok := env.Pending(); ok {
		t.Fatal("no pending request before RequestInput")
	}

	released := make(chan struct{})
	go func() {
		for ev := range ch.Events(context.Background()) {
			fr, ok := ev.Payload.(*event.Frame)
			if !ok {
				continue
			}
			if fr.Kind != event.FrameMark || fr.Mark != event.MarkInterrupt {
				continue
			}
			if _, ok := env.Pending(); !ok {
				t.Errorf("Pending() must report the request while the run awaits input")
			}
			close(released)
			_ = ch.Send(context.Background(), event.WrapInbound(event.Inbound{ReplyTo: fr.RequestID, Kind: event.InboundApproval, Content: "approve"}))
			return
		}
	}()

	if _, err := env.RequestInput(context.Background(), event.PendingInput{Kind: "approval", Tool: "shell"}); err != nil {
		t.Fatalf("RequestInput: %v", err)
	}
	<-released
	if got, ok := env.Pending(); ok {
		t.Fatalf("Pending() after reply = %+v, want none", got)
	}
}

// TestRequestInputWithoutChannelFailsClosed pins that an approval with no
// channel to reach a human is unavailable, not silently allowed.
//
// TestRequestInputWithoutChannelFailsClosed 钉住：无法抵达人类的审批是「不可用」，
// 而非静默放行。
func TestRequestInputWithoutChannelFailsClosed(t *testing.T) {
	env := NewRunContext(Params{SessionID: "s", Invocation: "inv", RunPath: "agent"})
	_, err := env.RequestInput(context.Background(), event.PendingInput{Kind: "approval"})
	if !errors.Is(err, hitl.ErrInputUnavailable) {
		t.Fatalf("err = %v, want hitl.ErrInputUnavailable", err)
	}
}

// recordingResolver is a fake InputResolver pinning that the port is the
// strategy seam RequestInput delegates to.
type recordingResolver struct {
	got event.PendingInput
	in  event.Inbound
	err error
}

func (r *recordingResolver) ResolveInput(_ context.Context, _ hitl.Run, req event.PendingInput) (event.Inbound, error) {
	r.got = req
	return r.in, r.err
}

// TestRequestInputDelegatesToResolver pins the pluggable strategy port: the
// in-process resolver is only the default; a host strategy is used instead.
//
// TestRequestInputDelegatesToResolver 钉住可插拔策略端口：进程内求解器只是默认；
// 宿主策略会被改用。
func TestRequestInputDelegatesToResolver(t *testing.T) {
	res := &recordingResolver{in: event.Inbound{Content: "allow"}}
	env := NewRunContext(Params{SessionID: "s", Invocation: "inv", RunPath: "agent", State: state.NewStateManager(), Channel: channel.New()},
		WithInputResolver(res))

	in, err := env.RequestInput(context.Background(), event.PendingInput{Kind: "approval", Prompt: "p"})
	if err != nil {
		t.Fatalf("RequestInput: %v", err)
	}
	if in.Content != "allow" {
		t.Fatalf("input = %q, want allow", in.Content)
	}
	if res.got.Prompt != "p" || res.got.RunPath != "agent" {
		t.Fatalf("resolver got %+v, want the request with run path stamped", res.got)
	}
	if res.got.RequestID == "" {
		t.Fatal("RequestInput must mint a request id before delegating")
	}
}

// TestRequestInputFailsClosedWithoutResolver: the kernel installs no HITL
// strategy. A run without one cannot answer a request and must refuse rather
// than silently proceed.
//
// 无解析器时 RequestInput fail-closed：内核不安装默认策略，无策略的运行不能应答
// 请求，必须拒绝而非静默放行。
func TestRequestInputFailsClosedWithoutResolver(t *testing.T) {
	env := NewRunContext(Params{SessionID: "s", Invocation: "inv", RunPath: "agent", Channel: channel.New()})

	_, err := env.RequestInput(context.Background(), event.PendingInput{Kind: "approval", Prompt: "approve?"})
	if !errors.Is(err, hitl.ErrInputUnavailable) {
		t.Fatalf("RequestInput error = %v, want ErrInputUnavailable", err)
	}
	if env.Phase() != PhaseRunning {
		t.Fatalf("phase after refused request = %v, want running", env.Phase())
	}
}

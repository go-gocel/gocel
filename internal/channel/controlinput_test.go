package channel_test

import (
	"context"
	"testing"
	"time"

	"github.com/go-gocel/gocel/internal/channel"
	"github.com/go-gocel/gocel/protocol"
)

// One control-input generation has several subscribers — the run's abort
// watcher and a HITL AwaitReply. A pending verdict must reach every subscriber
// of the generation regardless of which arrived first; clearing the replay on
// the first arrival let the watcher steal the verdict from the waiter, so a
// silent gate hung until its 5-minute approval timeout.
//
// 一代控制输入有多个订阅者——运行的 abort watcher 与 HITL AwaitReply。待决裁决
// 必须抵达该代的每个订阅者，不论谁先到；先在首个到达者处清空回放，会让 watcher
// 把裁决从等待者那里抢走，使沉默的 gate 挂到 5 分钟审批超时。
func TestControlInput_ReplaysToEverySubscriberOfGeneration(t *testing.T) {
	for i := 0; i < 3000; i++ {
		ch := channel.New()
		wctx, wcancel := context.WithCancel(context.Background())
		go func() {
			for range ch.Inbound(wctx) {
			}
		}() // long-lived watcher

		got := make(chan bool, 1)
		go func() {
			in, err := ch.AwaitReply(context.Background(), "r1")
			got <- err == nil && in.Content == "yes"
		}()
		if err := ch.Send(context.Background(), protocol.Inbound{ReplyTo: "r1", Content: "yes"}); err != nil {
			t.Fatalf("iter %d: send: %v", i, err)
		}

		select {
		case ok := <-got:
			if !ok {
				t.Fatalf("iter %d: wrong verdict", i)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("iter %d: AwaitReply never received the pending verdict", i)
		}
		wcancel()
	}
}

// A generation's control-input replay must not spill into the next generation:
// once every subscriber of a run has left, a later run must not observe an
// earlier abort.
//
// 一代的控制输入回放不得泄漏进下一代：一次运行的订阅者全部离开后，后续运行不得
// 观察到更早的 abort。
func TestControlInput_DoesNotLeakAcrossGenerations(t *testing.T) {
	ch := channel.New()

	ctx1, cancel1 := context.WithCancel(context.Background())
	seen := make(chan protocol.Inbound, 4)
	done1 := make(chan struct{})
	go func() {
		defer close(done1)
		for in := range ch.Inbound(ctx1) {
			seen <- in
		}
	}()
	if err := ch.Send(context.Background(), protocol.Inbound{
		Kind: protocol.InboundAbort, Content: "old abort",
	}); err != nil {
		t.Fatalf("send: %v", err)
	}
	select {
	case <-seen:
	case <-time.After(time.Second):
		t.Fatal("first generation did not observe its abort")
	}
	cancel1()
	<-done1 // generation ends → replay ring cleared

	ctx2, cancel2 := context.WithCancel(context.Background())
	defer cancel2()
	next := make(chan protocol.Inbound, 1)
	go func() {
		for in := range ch.Inbound(ctx2) {
			next <- in
		}
	}()
	select {
	case in := <-next:
		t.Fatalf("old control input leaked into the next generation: %+v", in)
	case <-time.After(100 * time.Millisecond):
	}
}

package channel

import (
	"context"
	"errors"
	contract "github.com/go-gocel/gocel/contract"
	"sync"
	"testing"
	"time"

	"github.com/go-gocel/gocel/protocol"
)

func tokenFrm(text string) *protocol.Frame { return protocol.TokenFrame(text) }

// collect gathers frames from a fresh iterator until ctx ends or n seen.
func collect(t *testing.T, ch contract.Channel, n int) []*protocol.Frame {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var out []*protocol.Frame
	for fr := range ch.Events(ctx) {
		out = append(out, fr)
		if len(out) >= n {
			break
		}
	}
	return out
}

func TestPublishAssignsMonotonicSeq(t *testing.T) {
	ch := New()
	defer ch.Close()
	for i := 0; i < 5; i++ {
		if !ch.Publish(tokenFrm("x")) {
			t.Fatal("publish rejected")
		}
	}
	if ch.Seq() != 5 {
		t.Fatalf("Seq = %d, want 5", ch.Seq())
	}
	evs := collect(t, ch, 5)
	for i, ev := range evs {
		if ev.Seq != uint64(i+1) {
			t.Fatalf("replay event %d has Seq %d", i, ev.Seq)
		}
	}
}

// Late subscribers must replay what the ring still holds, then go live.
func TestLateSubscriberReplayThenLive(t *testing.T) {
	ch := New(WithRingSize(8))
	defer ch.Close()
	ch.Publish(protocol.ToolCallFrame("a", "{}", "id1"))
	ch.Publish(tokenFrm("hi"))

	// 10 more events push the ring to its bound (8): replay is a suffix.
	for i := 0; i < 10; i++ {
		ch.Publish(tokenFrm("t"))
	}
	go func() {
		time.Sleep(20 * time.Millisecond)
		ch.Publish(protocol.StateFrame())
	}()

	evs := collect(t, ch, 9) // 8 replayed + 1 live
	if len(evs) != 9 {
		t.Fatalf("got %d events", len(evs))
	}
	if evs[8].Kind != protocol.FrameMark || evs[8].Mark != protocol.MarkState {
		t.Fatal("live tail missing")
	}
	for i := 1; i < 9; i++ {
		if evs[i].Seq <= evs[i-1].Seq {
			t.Fatal("replay not ordered")
		}
	}
}

// Under pressure the channel evicts droppable classes first; marker frames
// survive, and the gap is detectable via Seq.
func TestEvictionPrefersDroppables(t *testing.T) {
	ch := New(WithRingSize(64))
	defer ch.Close()
	// Subscriber with a tiny bound via direct internal delivery simulation:
	// keep the consumer not reading, then flood.
	done := make(chan []*protocol.Frame, 1)
	go func() {
		// Consume a fixed batch after the flood so eviction happens in the
		// subscriber buffer.
		var out []*protocol.Frame
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		for fr := range ch.Events(ctx) {
			out = append(out, fr)
			if fr.Kind == protocol.FrameMark && fr.Mark == protocol.MarkNotice {
				break
			}
		}
		done <- out
	}()
	time.Sleep(30 * time.Millisecond) // let the subscriber register

	for i := 0; i < 2000; i++ {
		ch.Publish(tokenFrm("token"))
	}
	ch.Publish(protocol.NoticeFrame(&protocol.Notice{Kind: "k", ID: "j1", Status: "done"}))

	select {
	case evs := <-done:
		sawNotice := false
		for _, ev := range evs {
			if ev.Kind == protocol.FrameMark && ev.Mark == protocol.MarkNotice {
				sawNotice = true
			}
		}
		if !sawNotice {
			t.Fatal("non-droppable notice was lost")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("consumer stuck")
	}
}

func TestSendSteeringIsLossless(t *testing.T) {
	ch := New(WithInputQueue(2))
	defer ch.Close()
	ctx := context.Background()
	for i := 0; i < 2; i++ {
		if err := ch.Send(ctx, protocol.Inbound{Content: "s"}); err != nil {
			t.Fatal(err)
		}
	}
	// Queue full: a third send must block, not drop — bounded by ctx.
	tctx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	if err := ch.Send(tctx, protocol.Inbound{Content: "blocked"}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("want deadline, got %v", err)
	}
	got := ch.Drain()
	if len(got) != 2 {
		t.Fatalf("drained %d", len(got))
	}
}

func TestAwaitReplyMatchesReplyTo(t *testing.T) {
	ch := New()
	defer ch.Close()

	// A verdict with the matching ReplyTo resolves AwaitReply.
	go func() {
		time.Sleep(10 * time.Millisecond)
		_ = ch.Send(context.Background(), protocol.Inbound{
			ReplyTo: "r1", Kind: protocol.InboundApproval, Content: "approve",
		})
	}()
	in, err := ch.AwaitReply(context.Background(), "r1")
	if err != nil {
		t.Fatal(err)
	}
	if in.Content != "approve" || in.Kind != protocol.InboundApproval {
		t.Fatalf("bad reply %+v", in)
	}
}

func TestAwaitReplyIgnoresOtherReplies(t *testing.T) {
	ch := New()
	defer ch.Close()

	// A verdict for another request must not resolve this waiter.
	go func() {
		time.Sleep(10 * time.Millisecond)
		_ = ch.Send(context.Background(), protocol.Inbound{
			ReplyTo: "other", Kind: protocol.InboundApproval, Content: "reject",
		})
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := ch.AwaitReply(ctx, "r1"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("unmatched reply resolved waiter: %v", err)
	}
}

func TestAwaitReplyTimeout(t *testing.T) {
	ch := New()
	defer ch.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if _, err := ch.AwaitReply(ctx, "r1"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("await timeout: %v", err)
	}
}

func TestCloseTerminatesIteratorsAndWaiters(t *testing.T) {
	ch := New()
	ch.Publish(tokenFrm("last"))
	// Snapshot includes the buffered event for a not-yet-started iterator.
	go func() {
		time.Sleep(20 * time.Millisecond)
		_ = ch.Close()
	}()
	ctx := context.Background()
	var seen []*protocol.Frame
	for fr := range ch.Events(ctx) {
		seen = append(seen, fr)
	}
	if len(seen) != 1 {
		t.Fatalf("iterator should drain then end, saw %d", len(seen))
	}
	if _, err := ch.AwaitReply(context.Background(), "r3"); !errors.Is(err, contract.ErrChannelClosed) {
		t.Fatalf("await after close: %v", err)
	}
	if ch.Publish(tokenFrm("after")) {
		t.Fatal("publish after close must report false")
	}
	if err := ch.Send(context.Background(), protocol.Inbound{}); !errors.Is(err, contract.ErrChannelClosed) {
		t.Fatalf("send after close: %v", err)
	}
	if err := ch.Close(); err != nil {
		t.Fatal("close not idempotent")
	}
}

func TestConcurrentPublishers(t *testing.T) {
	ch := New()
	defer ch.Close()
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				ch.Publish(tokenFrm("c"))
			}
		}()
	}
	wg.Wait()
	if ch.Seq() != 1600 {
		t.Fatalf("lost publishes: seq=%d", ch.Seq())
	}
}

package channel

import (
	"context"
	"sync"
	"testing"
	"time"
)

// droppable builds an advisory event: a slow subscriber may lose it.
func droppable(payload string) *Event { return &Event{Droppable: true, Payload: payload} }

// marker builds a semantic-boundary event: it must never be evicted.
func marker(payload string) *Event { return &Event{Payload: payload} }

// collect gathers events from a fresh iterator until ctx ends or n seen.
func collect(t *testing.T, ch Channel, n int) []*Event {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var out []*Event
	for ev := range ch.Events(ctx) {
		out = append(out, ev)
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
		if !ch.Publish(droppable("x")) {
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

// A payload that carries its own copy of the sequence (SequenceCarrier) must
// be stamped inside Publish, before the event is fanned out — a subscriber
// unwrapping the payload races a post-publish write otherwise.
//
// 携带自身序号副本的载荷（SequenceCarrier）必须在 Publish 内、扇出之前盖章；
// 否则解包载荷的订阅者与发布后的回写构成竞争。
func TestPublishStampsSequenceCarrierBeforeFanout(t *testing.T) {
	ch := New()
	defer ch.Close()
	for i := 0; i < 2; i++ {
		if !ch.Publish(&Event{Payload: &stampFrame{}}) {
			t.Fatal("publish rejected")
		}
	}
	evs := collect(t, ch, 2)
	if len(evs) != 2 {
		t.Fatalf("collected %d events, want 2", len(evs))
	}
	for i, ev := range evs {
		want := uint64(i + 1)
		if ev.Seq != want {
			t.Fatalf("envelope Seq = %d, want %d", ev.Seq, want)
		}
		fr, ok := ev.Payload.(*stampFrame)
		if !ok {
			t.Fatalf("payload type %T, want *stampFrame", ev.Payload)
		}
		if fr.seq != want || fr.must != want {
			t.Fatalf("carrier seq = %d, want %d", fr.seq, want)
		}
	}
}

// stampFrame is the test's SequenceCarrier payload: the minimal shape the
// channel stamps, with no dependency on any concrete frame type.
//
// stampFrame 是测试用 SequenceCarrier 载荷：通道盖章所需的最小形状，不依赖
// 任何具体帧类型。
type stampFrame struct{ seq, must uint64 }

func (f *stampFrame) SetSeq(n uint64) { f.seq = n
	if f.must == 0 {
		f.must = n // pin the value the carrier received during publish
	}
}

// Late subscribers must replay what the ring still holds, then go live.
func TestLateSubscriberReplayThenLive(t *testing.T) {
	ch := New(WithRingSize(8))
	defer ch.Close()
	ch.Publish(marker("tool_call"))
	ch.Publish(droppable("hi"))

	// 10 more events push the ring to its bound (8): replay is a suffix.
	for i := 0; i < 10; i++ {
		ch.Publish(droppable("t"))
	}
	go func() {
		time.Sleep(20 * time.Millisecond)
		ch.Publish(marker("state"))
	}()

	evs := collect(t, ch, 9) // 8 replayed + 1 live
	if len(evs) != 9 {
		t.Fatalf("got %d events", len(evs))
	}
	if evs[8].Payload != "state" {
		t.Fatalf("live tail missing, got %v", evs[8].Payload)
	}
	for i := 1; i < 9; i++ {
		if evs[i].Seq <= evs[i-1].Seq {
			t.Fatal("replay not ordered")
		}
	}
}

// Under pressure the channel evicts droppable events first; non-droppable
// boundaries survive, and the gap is detectable via Seq.
func TestEvictionPrefersDroppables(t *testing.T) {
	ch := New(WithRingSize(64))
	defer ch.Close()
	done := make(chan []*Event, 1)
	go func() {
		// Consume a fixed batch after the flood so eviction happens in the
		// subscriber buffer.
		var out []*Event
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		for ev := range ch.Events(ctx) {
			out = append(out, ev)
			if ev.Payload == "notice" {
				break
			}
		}
		done <- out
	}()
	time.Sleep(30 * time.Millisecond) // let the subscriber register

	for i := 0; i < 2000; i++ {
		ch.Publish(droppable("token"))
	}
	ch.Publish(marker("notice"))

	select {
	case evs := <-done:
		sawNotice := false
		for _, ev := range evs {
			if ev.Payload == "notice" {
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
		if err := ch.Send(ctx, Inbound{Payload: "s"}); err != nil {
			t.Fatal(err)
		}
	}
	// Queue full: a third send must block, not drop — bounded by ctx.
	tctx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	if err := ch.Send(tctx, Inbound{Payload: "blocked"}); err != context.DeadlineExceeded {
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
		_ = ch.Send(context.Background(), Inbound{
			ReplyTo: "r1", Broadcast: true, Payload: "approve",
		})
	}()
	in, err := ch.AwaitReply(context.Background(), "r1")
	if err != nil {
		t.Fatal(err)
	}
	if in.Payload != "approve" {
		t.Fatalf("bad reply %+v", in)
	}
}

func TestAwaitReplyIgnoresOtherReplies(t *testing.T) {
	ch := New()
	defer ch.Close()

	// A verdict for another request must not resolve this waiter.
	go func() {
		time.Sleep(10 * time.Millisecond)
		_ = ch.Send(context.Background(), Inbound{
			ReplyTo: "other", Broadcast: true, Payload: "reject",
		})
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := ch.AwaitReply(ctx, "r1"); err != context.DeadlineExceeded {
		t.Fatalf("unmatched reply resolved waiter: %v", err)
	}
}

func TestAwaitReplyTimeout(t *testing.T) {
	ch := New()
	defer ch.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if _, err := ch.AwaitReply(ctx, "r1"); err != context.DeadlineExceeded {
		t.Fatalf("await timeout: %v", err)
	}
}

func TestCloseTerminatesIteratorsAndWaiters(t *testing.T) {
	ch := New()
	ch.Publish(droppable("last"))
	// Snapshot includes the buffered event for a not-yet-started iterator.
	go func() {
		time.Sleep(20 * time.Millisecond)
		_ = ch.Close()
	}()
	ctx := context.Background()
	var seen []*Event
	for ev := range ch.Events(ctx) {
		seen = append(seen, ev)
	}
	if len(seen) != 1 {
		t.Fatalf("iterator should drain then end, saw %d", len(seen))
	}
	if _, err := ch.AwaitReply(context.Background(), "r3"); err != ErrChannelClosed {
		t.Fatalf("await after close: %v", err)
	}
	if ch.Publish(droppable("after")) {
		t.Fatal("publish after close must report false")
	}
	if err := ch.Send(context.Background(), Inbound{}); err != ErrChannelClosed {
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
				ch.Publish(droppable("c"))
			}
		}()
	}
	wg.Wait()
	if ch.Seq() != 1600 {
		t.Fatalf("lost publishes: seq=%d", ch.Seq())
	}
}

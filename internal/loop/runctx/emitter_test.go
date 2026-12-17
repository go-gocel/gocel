package runctx

import (
	"context"
	"testing"
	"time"

	"github.com/go-gocel/gocel/internal/channel"
	"github.com/go-gocel/gocel/internal/event"
)

// TestRunContextEmit pins the run context's publish endpoint: a
// channel-bearing RunContext publishes; a channel-less one drops.
func TestRunContextEmit(t *testing.T) {
	t.Run("emit_with_bound_channel_publishes_frame", func(t *testing.T) {
		ch := channel.New()
		env := NewRunContext(Params{SessionID: "s", Invocation: "inv", RunPath: "agent", Channel: ch})

		if !env.Emit(context.Background(), event.OutputFrame("hello")) {
			t.Fatal("Emit returned false, want true with a bound channel")
		}
		if got := ch.Seq(); got != 1 {
			t.Fatalf("channel Seq = %d, want 1", got)
		}
	})

	t.Run("emit_stamps_frame_seq_from_envelope", func(t *testing.T) {
		ch := channel.New()
		env := NewRunContext(Params{SessionID: "s", Invocation: "inv", RunPath: "agent", Channel: ch})

		if !env.Emit(context.Background(), event.OutputFrame("hello")) {
			t.Fatal("Emit returned false, want true with a bound channel")
		}
		for ev := range env.Channel().Events(context.Background()) {
			fr, ok := ev.Payload.(*event.Frame)
			if !ok {
				continue
			}
			if fr.Seq != 1 {
				t.Fatalf("frame Seq = %d, want 1", fr.Seq)
			}
			return
		}
		t.Fatal("no frame observed on the channel")
	})

	t.Run("emit_without_channel_drops_frame", func(t *testing.T) {
		env := NewRunContext(Params{SessionID: "s", Invocation: "inv", RunPath: "agent"})

		if env.Emit(context.Background(), event.OutputFrame("dropped")) {
			t.Fatal("Emit returned true without a channel, want false")
		}
	})
}

// TestEmitSeqRaceFree pins the concurrency contract of frame sequencing: a
// subscriber unwrapping the payload reads Frame.Seq while the publisher
// keeps emitting, and the race detector must stay silent. It fails under
// -race if the sequence is written anywhere after the channel's fanout.
//
// TestEmitSeqRaceFree 钉住帧序号的并发契约：解包载荷的订阅者与持续发布的发布者
// 并发读写 Frame.Seq，竞争检测器必须保持沉默。若序号在通道扇出之后的任何位置
// 被写入，本测试在 -race 下失败。
func TestEmitSeqRaceFree(t *testing.T) {
	ch := channel.New()
	defer ch.Close()
	env := NewRunContext(Params{SessionID: "s", Invocation: "inv", RunPath: "agent", Channel: ch})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		time.Sleep(50 * time.Millisecond)
		cancel()
	}()

	done := make(chan struct{})
	go func() {
		defer close(done)
		for ev := range ch.Events(ctx) {
			if fr, ok := ev.Payload.(*event.Frame); ok {
				_ = fr.Seq // consumer read, concurrent with publisher writes
			}
		}
	}()
	for i := 0; i < 500; i++ {
		env.Emit(context.Background(), event.OutputFrame("x"))
	}
	<-done
}

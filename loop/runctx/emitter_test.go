package runctx

import (
	"context"
	"github.com/go-gocel/gocel/event"
	"testing"

	"github.com/go-gocel/gocel/channel"
)

// TestRunContextEmit pins the run context's publish endpoint: a
// channel-bearing RunContext publishes; a channel-less one drops.
func TestRunContextEmit(t *testing.T) {
	t.Run("emit_with_bound_channel_publishes_frame", func(t *testing.T) {
		ch := channel.New()
		env := NewRunContext("s", "inv", "agent", nil, nil, ch, nil)

		if !env.Emit(context.Background(), event.OutputFrame("hello")) {
			t.Fatal("Emit returned false, want true with a bound channel")
		}
		if got := ch.Seq(); got != 1 {
			t.Fatalf("channel Seq = %d, want 1", got)
		}
	})

	t.Run("emit_stamps_frame_seq_from_envelope", func(t *testing.T) {
		ch := channel.New()
		env := NewRunContext("s", "inv", "agent", nil, nil, ch, nil)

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
		env := NewRunContext("s", "inv", "agent", nil, nil, nil, nil)

		if env.Emit(context.Background(), event.OutputFrame("dropped")) {
			t.Fatal("Emit returned true without a channel, want false")
		}
	})
}

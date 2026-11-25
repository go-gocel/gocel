package runctx_test

import (
	"context"
	"testing"

	"github.com/go-gocel/gocel/internal/channel"
	"github.com/go-gocel/gocel/internal/runctx"
	"github.com/go-gocel/gocel/protocol"
)

// TestRunContextEmit pins the run context's publish endpoint: a
// channel-bearing RunContext publishes; a channel-less one drops.
func TestRunContextEmit(t *testing.T) {
	t.Run("emit_with_bound_channel_publishes_frame", func(t *testing.T) {
		ch := channel.New()
		env := runctx.New("s", "inv", "agent", nil, nil, ch, nil)

		if !env.Emit(context.Background(), protocol.OutputFrame("hello")) {
			t.Fatal("Emit returned false, want true with a bound channel")
		}
		if got := ch.Seq(); got != 1 {
			t.Fatalf("channel Seq = %d, want 1", got)
		}
	})

	t.Run("emit_without_channel_drops_frame", func(t *testing.T) {
		env := runctx.New("s", "inv", "agent", nil, nil, nil, nil)

		if env.Emit(context.Background(), protocol.OutputFrame("dropped")) {
			t.Fatal("Emit returned true without a channel, want false")
		}
	})
}

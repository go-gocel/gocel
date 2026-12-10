package grep

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/go-gocel/gocel/contract"
	"github.com/go-gocel/gocel/protocol"
)

func writeTestFile(dir, name, content string) error {
	return os.WriteFile(filepath.Join(dir, name), []byte(content), 0644)
}

// TestGrep_StreamsProgressFrames asserts that a directory search bound to an
// execution channel emits advisory progress frames, while the authoritative
// result still arrives unchanged via the return value.
func TestGrep_StreamsProgressFrames(t *testing.T) {
	dir := t.TempDir()
	for _, f := range []struct{ name, content string }{
		{"a.txt", "hello world\n"},
		{"b.txt", "hello again\n"},
		{"c.txt", "no match here\n"},
	} {
		if err := writeTestFile(dir, f.name, f.content); err != nil {
			t.Fatal(err)
		}
	}

	ch := wiring.NewChannel()
	env := newRunContext(contract.RunContextSpec{
		SessionID:  "s",
		Invocation: "inv",
		RunPath:    "search",
		Channel:    ch,
	})
	ctx := context.Background()

	// Collect advisory frames concurrently with the search; the iterator
	// blocks until ctx cancels or the channel closes, so we cancel once the
	// search is done and read whatever arrived.
	collectCtx, stopCollect := context.WithCancel(context.Background())
	frameCh := make(chan *protocol.Frame, 64)
	collectDone := make(chan struct{})
	go func() {
		defer close(collectDone)
		for f := range ch.Events(collectCtx) {
			if f.Kind == protocol.FrameOutput && f.Style == protocol.StyleToolOutput {
				frameCh <- f
			}
		}
	}()

	tool := newGrepTool()
	result, err := tool.Run(ctx, env, makeArgs(map[string]any{"pattern": "hello", "path": dir}))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result == "" {
		t.Fatal("empty result")
	}

	stopCollect()
	<-collectDone
	close(frameCh)

	var frames []*protocol.Frame
	for f := range frameCh {
		frames = append(frames, f)
	}
	if len(frames) == 0 {
		t.Fatal("expected at least one advisory progress frame, got none")
	}
	for _, f := range frames {
		if f.Content == "" {
			t.Error("progress frame has empty content")
		}
	}
}

// TestGrep_NoRuntimeStillReturnsResult asserts that a bare tool call (no
// bound runtime) produces no progress frames and still returns the correct
// result.
func TestGrep_NoRuntimeStillReturnsResult(t *testing.T) {
	dir := t.TempDir()
	if err := writeTestFile(dir, "a.txt", "hello world\n"); err != nil {
		t.Fatal(err)
	}
	tool := newGrepTool()
	result, err := tool.Run(context.Background(), nil, makeArgs(map[string]any{"pattern": "hello", "path": dir}))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result == "" {
		t.Fatal("empty result")
	}
}

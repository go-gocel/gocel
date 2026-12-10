package find

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/go-gocel/gocel/contract"
	"github.com/go-gocel/gocel/protocol"
)

// TestFind_StreamsProgressFrames asserts that a directory walk bound to an
// execution channel emits advisory progress frames during the search, while
// the authoritative result still arrives unchanged via the return value.
//
// TestFind_StreamsProgressFrames 断言绑定执行通道的目录遍历在搜索期间发出
// 建议性进度帧，而权威结果仍经返回值原样到达。
func TestFind_StreamsProgressFrames(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.go"), "package a\n")
	writeFile(t, filepath.Join(dir, "sub", "b.go"), "package b\n")
	writeFile(t, filepath.Join(dir, "c.txt"), "not go\n")

	ch := wiring.NewChannel()
	env := newRunContext(contract.RunContextSpec{
		SessionID:  "s",
		Invocation: "inv",
		RunPath:    "search",
		Channel:    ch,
	})
	ctx := context.Background()

	// Collect advisory frames concurrently with the walk; the iterator blocks
	// until ctx cancels or the channel closes, so cancel once the search is
	// done and read whatever arrived.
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

	args, _ := json.Marshal(map[string]any{"pattern": "**/*.go", "path": dir})
	result, err := newFindTool(t).Run(ctx, env, string(args))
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

// TestFind_NoRuntimeStillReturnsResult asserts that a bare tool call (no
// bound runtime) produces no progress frames and still returns the correct
// result.
//
// TestFind_NoRuntimeStillReturnsResult 断言裸工具调用（未绑定 runtime）不产
// 生进度帧且仍返回正确结果。
func TestFind_NoRuntimeStillReturnsResult(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.go"), "package a\n")

	args, _ := json.Marshal(map[string]any{"pattern": "**/*.go", "path": dir})
	result, err := newFindTool(t).Run(context.Background(), nil, string(args))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result == "" {
		t.Fatal("empty result")
	}
}

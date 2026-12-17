package agent

import (
	"context"
	"testing"

	"github.com/go-gocel/gocel/internal/model"
	"github.com/go-gocel/gocel/internal/window"
)

// TestNewConversationAppliesWindowPolicy pins that the default conversation is
// the window policy, not raw history: after enough rounds, Compact bounds what
// the model sees. Before this change the default was Memory, whose Compact is
// a no-op, so the context grew without bound and this test failed.
//
// TestNewConversationAppliesWindowPolicy 固定默认会话是窗口策略而非裸历史：轮数足够
// 多时，Compact 限定模型所见。改动前默认是 Memory，其 Compact 为空操作，上下文无界
// 增长，本测试失败。
func TestNewConversationAppliesWindowPolicy(t *testing.T) {
	a := mustAgent(t, &recordingModel{})
	conv := a.NewConversation()

	for i := 0; i < 30; i++ {
		conv.Append(model.NewUserMessage("round"), model.NewAssistantMessage("reply"))
	}
	conv.Compact(context.Background())

	if got := conv.Context(context.Background()); len(got) >= 60 {
		t.Fatalf("context carried every committed message (%d); the default conversation applies no window policy", len(got))
	}
}

// TestConversationSummaryComesFromTheModel pins that the default summarizer is
// model-backed: a compaction produces a checkpoint whose summary is the model's
// answer, so dropped rounds are replaced by understanding, not just a count.
//
// TestConversationSummaryComesFromTheModel 固定默认摘要器由模型驱动：压缩产出检查点，
// 其摘要是模型的回答，故被丢弃的轮次由「理解」替代，而不只是一个计数。
func TestConversationSummaryComesFromTheModel(t *testing.T) {
	a := mustAgent(t, &recordingModel{})
	conv := a.NewConversation()

	for i := 0; i < 30; i++ {
		conv.Append(model.NewUserMessage("round"), model.NewAssistantMessage("reply"))
	}
	conv.Compact(context.Background())

	w, ok := conv.(*window.Window)
	if !ok {
		t.Fatalf("NewConversation returned %T, want *window.Window", conv)
	}
	cp := w.Compaction()
	if cp == nil {
		t.Fatal("compaction produced no checkpoint; the default summarizer is not wired")
	}
	if cp.Summary != "done" {
		t.Fatalf("checkpoint summary = %q, want the model's answer", cp.Summary)
	}
}

package main

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/go-gocel/gocel/agent"
	"github.com/go-gocel/gocel/conversation"
	"github.com/go-gocel/gocel/event"
	"github.com/go-gocel/gocel/model"
	"github.com/go-gocel/gocel/window"
)

// quotaModel answers turns normally but fails every compaction request — a
// provider whose quota ran out mid-session. The summary request is told
// apart by its system prompt, which the window always sends first.
//
// quotaModel 正常应答各轮，但拒绝每个压缩请求——一个会话中途配额用尽的提供方。
// 摘要请求由其系统提示词识别，窗口总是把它放在第一条。
type quotaModel struct{}

func (quotaModel) CountTokens(context.Context, []*model.Message, ...model.GenOption) (int, error) {
	return 1, nil
}

func (quotaModel) Stream(context.Context, []*model.Message, ...model.GenOption) (model.StreamReader, error) {
	return nil, fmt.Errorf("quotaModel: no stream")
}

func (quotaModel) Generate(_ context.Context, msgs []*model.Message, _ ...model.GenOption) (*model.Message, *model.TokenUsage, error) {
	if len(msgs) > 0 && strings.HasPrefix(msgs[0].Content, "You are a context summarization assistant") {
		return nil, nil, fmt.Errorf("provider 429: quota exceeded")
	}
	return model.NewAssistantMessage("ok"), &model.TokenUsage{PromptTokens: 5000}, nil
}

// TestSummarizerFailureSurfacesOnTheEventStream: when the window cannot
// summarize what it drops, the run continues on the bounded context and a
// notice frame reports the loss. Before the fix the error was swallowed and
// the model silently lost the summarized rounds.
//
// 摘要器失败时运行在限定的上下文上继续，并由通知帧报告丢失。修复前错误被吞掉，
// 模型静默失去被摘要的轮次。
func TestSummarizerFailureSurfacesOnTheEventStream(t *testing.T) {
	m := quotaModel{}
	a, err := agent.New(
		agent.WithModel(m),
		agent.WithConversation(func() conversation.Conversation {
			return window.NewWindow(window.Settings{Model: m, TokenBudget: 1000})
		}),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()

	var notices []string
	done := make(chan struct{})
	go func() {
		defer close(done)
		for f := range a.Events(context.Background()) {
			if f.Notice != nil && f.Notice.Kind == event.NoticeCompaction {
				notices = append(notices, f.Notice.Err)
			}
		}
	}()

	conv := a.NewConversation()
	for i := 0; i < 3; i++ {
		if _, err := a.RunTurn(context.Background(), conv, a.TurnInput(fmt.Sprintf("round %d", i))); err != nil {
			t.Fatalf("turn %d: %v", i, err)
		}
	}
	a.Channel().Close()
	<-done

	if len(notices) == 0 {
		t.Fatal("no compaction notice: the summarizer's failure was swallowed")
	}
	for _, n := range notices {
		if !strings.Contains(n, "quota exceeded") {
			t.Errorf("notice = %q, want the summarizer's error", n)
		}
	}
}

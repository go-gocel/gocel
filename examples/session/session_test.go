package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/go-gocel/gocel/agent"
	"github.com/go-gocel/gocel/channel"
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
		agent.WithConversation(func(m model.ChatModel) conversation.Conversation {
			return window.NewWindow(window.Settings{Model: m, TokenBudget: 1000})
		}),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()

	// Frames are collected in the background, and the iterator is only
	// trusted once it has proved it is subscribed: a marker frame is
	// published and waited for. Events replays the ring to a subscriber that
	// exists when the frame is published, and there is no other way to know
	// the subscription is in place — so the marker coming back is the proof.
	// Without it the turns can finish before the goroutine registers, and
	// the notice the test is looking for is gone by the time it subscribes.
	//
	// 帧在后台收集，而迭代器只有证明它已订阅之后才被信任：发布一个标记帧并等待
	// 它。Events 只向发布帧时已存在的订阅者回放环形缓冲，没有别的办法知道订阅已
	// 就位——所以标记帧回来就是证明。缺了它，轮次可能在 goroutine 注册前就跑完，
	// 测试要找的通知帧届时已经消失。
	var notices []string
	seen := make(chan *event.Frame, 256)
	go func() {
		defer close(seen)
		for f := range a.Events(context.Background()) {
			seen <- f
		}
	}()

	marker := event.CompactionFailedFrame(errors.New("subscriber-ready"))
	a.Channel().Publish(&channel.Event{Payload: marker})
	for f := range seen {
		if f.Notice != nil && f.Notice.Err == "subscriber-ready" {
			break
		}
	}

	conv := a.NewConversation()
	for i := 0; i < 3; i++ {
		if _, err := a.RunTurn(context.Background(), conv, a.TurnInput(fmt.Sprintf("round %d", i))); err != nil {
			t.Fatalf("turn %d: %v", i, err)
		}
	}
	a.Channel().Close()
	for f := range seen {
		if f.Notice != nil && f.Notice.Kind == event.NoticeCompaction {
			notices = append(notices, f.Notice.Err)
		}
	}

	if len(notices) == 0 {
		t.Fatal("no compaction notice: the summarizer's failure was swallowed")
	}
	for _, n := range notices {
		if !strings.Contains(n, "quota exceeded") {
			t.Errorf("notice = %q, want the summarizer's error", n)
		}
	}
}

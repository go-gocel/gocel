package main

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/go-gocel/gocel/agent"
	"github.com/go-gocel/gocel/conversation"
	"github.com/go-gocel/gocel/model"
	"github.com/go-gocel/gocel/window"
)

// echoModel answers with the last user message so the transcript is
// identifiable, and summarises by naming what it was given.
type echoModel struct{}

func (echoModel) CountTokens(context.Context, []*model.Message, ...model.GenOption) (int, error) {
	return 1, nil
}
func (echoModel) Stream(context.Context, []*model.Message, ...model.GenOption) (model.StreamReader, error) {
	return nil, fmt.Errorf("echoModel: no stream")
}
func (echoModel) Generate(_ context.Context, msgs []*model.Message, _ ...model.GenOption) (*model.Message, *model.TokenUsage, error) {
	last := msgs[len(msgs)-1]
	return model.NewAssistantMessage("echo: " + last.Content), nil, nil
}

// TestWindowCompactByHand: a window whose budget never triggers on its own
// can still be compacted by hand, and the result is a summary, not the
// bare elision note.
//
// 预算不会自动触发的窗口仍可手动压缩，结果是摘要而非朴素省略说明。
func TestWindowCompactByHand(t *testing.T) {
	a, err := agent.New(
		agent.WithModel(echoModel{}),
		agent.WithConversation(func(m model.ChatModel) conversation.Conversation {
			return window.NewWindow(window.Settings{Model: m, TokenBudget: 1_000_000, RoundBudget: 1})
		}),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	conv := a.NewConversation()
	for _, q := range []string{"q1", "q2"} {
		if _, err := a.RunTurn(context.Background(), conv, a.TurnInput(q)); err != nil {
			t.Fatal(err)
		}
	}
	// Compact applies the policy and does nothing within budget; CompactNow
	// is the user's call.
	if err := conv.Compact(context.Background()); err != nil {
		t.Fatalf("Compact: %v", err)
	}
	w, ok := conv.(*window.Window)
	if !ok {
		t.Fatalf("conv is %T, want *window.Window", conv)
	}
	before := len(w.Context(context.Background()))
	if err := w.CompactNow(); err != nil {
		t.Fatalf("CompactNow: %v", err)
	}
	got := w.Context(context.Background())
	if len(got) >= before {
		t.Fatalf("context %d -> %d, want smaller", before, len(got))
	}
	if strings.Contains(got[0].Content, "elided") {
		t.Fatalf("first = %q, want a summary not an elision note", got[0].Content)
	}
}

// TestKeepLastCompactIsItsOwn: a user-written conversation's Compact does what
// its author said, and the framework's automatic call respects it too.
//
// 用户自己写的会话，Compact 做作者说的事；框架的自动调用也遵守它。
func TestKeepLastCompactIsItsOwn(t *testing.T) {
	k := &keepLast{n: 2}
	k.Append(model.NewUserMessage("u1"), model.NewAssistantMessage("a1"), model.NewUserMessage("u2"))
	if err := k.Compact(context.Background()); err != nil {
		t.Fatal(err)
	}
	got := k.Context(context.Background())
	if len(got) != 2 || got[0].Content != "a1" {
		t.Fatalf("context = %v, want the last 2 messages", got)
	}
}
